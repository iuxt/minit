package main

import (
	"context"
	"errors"
	"fmt"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/yankeguo/minit/internal/menv"
	"github.com/yankeguo/minit/internal/mexec"
	"github.com/yankeguo/minit/internal/mlog"
	"github.com/yankeguo/minit/internal/mrunners"
	"github.com/yankeguo/minit/internal/msetups"
	"github.com/yankeguo/minit/internal/munit"
)

// AppVersion is synchronized from VERSION by scripts/version.py.
var AppVersion = "1.2.0"

func main() {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	err := run(os.Args[1:], signals, 3*time.Second)
	signal.Stop(signals)
	if err != nil {
		mlog.Diagnosticf("exited with error: %v", err)
		os.Exit(1)
	}
}

func run(args []string, signals <-chan os.Signal, grace time.Duration) error {
	// Some setup operations (for example reading a mounted banner) may
	// block in the OS. Keep signal handling live until the supervisor is
	// ready to take over, without ever having two consumers of signals.
	ctx, stop := context.WithCancelCause(context.Background())
	defer stop(nil)
	ready := make(chan struct{})
	result := make(chan error, 1)
	go func() { result <- supervise(ctx, stop, ready, args, signals, grace) }()
	select {
	case sig := <-signals:
		return fmt.Errorf("initialization interrupted by %s", sig)
	case err := <-result:
		return err
	case <-ready:
		return <-result
	}
}

func supervise(ctx context.Context, stop context.CancelCauseFunc, ready chan<- struct{}, args []string, signals <-chan os.Signal, grace time.Duration) error {
	env := menv.Environ()
	quick := false
	if v, ok := env["MINIT_QUICK_EXIT"]; ok {
		parsed, err := strconv.ParseBool(strings.TrimSpace(v))
		if err != nil {
			return fmt.Errorf("MINIT_QUICK_EXIT: %w", err)
		}
		quick = parsed
	}
	logDir := strings.TrimSpace(env["MINIT_LOG_DIR"])
	log, err := mlog.CreateSimpleLogger(logDir, "minit", "minit: ")
	if err != nil {
		return err
	}
	defer log.Close()
	log.Print("starting (" + AppVersion + ")")
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err = msetups.Setup(log); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	dirs := strings.TrimSpace(env["MINIT_UNIT_DIR"])
	if dirs == "" {
		dirs = "/etc/minit.d"
		if _, err := os.Stat(dirs); os.IsNotExist(err) {
			dirs = ""
		}
	}
	units, skips, err := munit.Load(munit.LoadOptions{Args: args, Env: env, Dirs: munit.ParseUnitDirPattern(dirs)})
	if err != nil {
		return err
	}
	for _, skip := range skips {
		log.Print("unit skipped: " + skip.Name)
	}

	manager := mexec.NewManager()
	cancel := func(cause error) {
		manager.StopStarting()
		stop(cause)
	}
	var short, long []mrunners.Runner
	for _, unit := range units {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		logger, err := mlog.CreateSimpleLogger(logDir, unit.Name, "")
		if err != nil {
			return err
		}
		defer logger.Close()
		runner, err := mrunners.Create(mrunners.RunnerOptions{Unit: unit, Exec: manager, Logger: logger, OnCritical: cancel})
		if err != nil {
			return fmt.Errorf("%s/%s: %w", unit.Kind, unit.Name, err)
		}
		if runner.Long {
			long = append(long, runner)
		} else {
			short = append(short, runner)
		}
	}

	var wg sync.WaitGroup
	if err := msetups.StartServices(ctx, &wg, log, manager); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		wg.Wait()
		return ctx.Err()
	case ready <- struct{}{}:
	}

	initialized := make(chan struct{})
	interrupt := func(sig os.Signal) {
		select {
		case <-initialized:
			cancel(nil)
		default:
			cancel(fmt.Errorf("initialization interrupted by %s", sig))
		}
	}
	// A signal queued during setup must prevent even the first unit starting.
	var sig os.Signal
	select {
	case sig = <-signals:
		interrupt(sig)
	default:
		wg.Add(1)
		go func() {
			defer wg.Done()
			runUnits(ctx, cancel, short, long, quick, initialized)
		}()
		select {
		case sig = <-signals:
			interrupt(sig)
		case <-ctx.Done():
		}
	}
	cause := context.Cause(ctx)
	if cause == context.Canceled {
		cause = nil
	}
	forward := sig
	if forward == nil {
		forward = syscall.SIGTERM
	}
	manager.Signal(forward)
	deadline := time.After(grace)
	done := make(chan struct{})
	go func() {
		wg.Wait()
		manager.WaitGroups()
		close(done)
	}()
	if sig != nil {
		log.Printf("signal caught: %s", sig)
	} else if cause != nil {
		log.Errorf("critical error caught: %v", cause)
	}
	select {
	case <-done:
		return cause
	case <-deadline:
		manager.Signal(os.Kill)
		log.Error("shutdown timed out, killing remaining processes")
	}
	select {
	case <-done:
		return cause
	case <-time.After(3 * time.Second):
		return errors.Join(cause, errors.New("shutdown cleanup timed out"))
	}
}

// Background once jobs start in initialization order. They overlap subsequent
// work, but still participate in critical failure handling and quick exit.
func runUnits(ctx context.Context, cancel context.CancelCauseFunc, short, long []mrunners.Runner, quick bool, initialized chan<- struct{}) {
	var background, services sync.WaitGroup
	var pending bool
	runOne := func(r mrunners.Runner) {
		if ctx.Err() != nil {
			return
		}
		if err := r.Action.Do(ctx); err != nil {
			cancel(err)
		}
	}
	launch := func(jobs *sync.WaitGroup, r mrunners.Runner) {
		jobs.Add(1)
		go func() { defer jobs.Done(); runOne(r) }()
	}
	for _, r := range short {
		if ctx.Err() != nil {
			break
		}
		if r.Background {
			pending = true
			launch(&background, r)
		} else {
			runOne(r)
		}
	}
	// Background jobs may depend on a long runner being started.
	if !pending && ctx.Err() == nil {
		close(initialized)
	}
	for _, r := range long {
		if ctx.Err() != nil {
			break
		}
		launch(&services, r)
	}
	background.Wait()
	if pending && ctx.Err() == nil {
		close(initialized)
	}
	services.Wait()
	if quick && len(long) == 0 {
		cancel(nil)
	}
}
