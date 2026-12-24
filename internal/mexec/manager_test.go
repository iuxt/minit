package mexec

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yankeguo/minit/internal/mlog"
)

func TestNewManager(t *testing.T) {
	m := NewManager()

	dir := t.TempDir()
	logger, err := mlog.NewProcLogger(mlog.ProcLoggerOptions{
		FileOptions: &mlog.RotatingFileOptions{
			Dir:      dir,
			Filename: "test",
		},
	})
	require.NoError(t, err)

	defer logger.Close()
	err = m.Execute(ExecuteOptions{
		Dir: dir,
		Env: map[string]string{
			"AAA": "BBB",
		},
		Command: []string{
			"echo", "$AAA",
		},
		Logger: logger,
	})
	require.NoError(t, err)

	buf, err := os.ReadFile(filepath.Join(dir, "test.out.log"))
	require.Contains(t, string(buf), "BBB")
	require.NoError(t, err)

	go func() {
		time.Sleep(time.Second)
		m.Signal(syscall.SIGINT)
	}()

	t1 := time.Now()

	err = m.Execute(ExecuteOptions{
		Dir: dir,
		Env: map[string]string{
			"AAA": "10",
		},
		Command: []string{
			"sleep", "$AAA",
		},
		Logger:       logger,
		SuccessCodes: []int{0, 130, -1},
	})
	require.NoError(t, err)
	require.True(t, time.Since(t1) < time.Second*2)
}

type slowWriter struct {
	bytes.Buffer
	once sync.Once
}

func (w *slowWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { time.Sleep(100 * time.Millisecond) })
	return w.Buffer.Write(p)
}

func TestDrainBeforeReturning(t *testing.T) {
	var stdout, stderr slowWriter
	logger, err := mlog.NewProcLogger(mlog.ProcLoggerOptions{ConsoleOut: &stdout, ConsoleErr: &stderr})
	require.NoError(t, err)
	defer logger.Close()
	err = NewManager().Execute(ExecuteOptions{
		Logger: logger, Shell: "/bin/sh", SuccessCodes: []int{2},
		Command: []string{"echo start; echo start >&2", "printf '%06000d\\n' 1", "printf '%06000d\\n' 2 >&2", "exit 2"},
	})
	require.NoError(t, err)
	require.Equal(t, "start\n"+strings.Repeat("0", 5999)+"1\n", stdout.String())
	require.Equal(t, "start\n"+strings.Repeat("0", 5999)+"2\n", stderr.String())
}

func TestUnitPathAndCharset(t *testing.T) {
	var buf bytes.Buffer
	logger, err := mlog.NewProcLogger(mlog.ProcLoggerOptions{ConsoleOut: &buf, ConsoleErr: &buf})
	require.NoError(t, err)
	defer logger.Close()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "unitcmd"), []byte("#!/bin/sh\nprintf '\\326\\320\\316\\304'\n"), 0755))
	env := map[string]string{"PATH": dir}
	m := NewManager()
	require.NoError(t, m.Execute(ExecuteOptions{Command: []string{"unitcmd"}, Env: env, Charset: "gbk", Logger: logger}))
	require.Equal(t, "中文\n", buf.String())
	require.ErrorIs(t, m.Execute(ExecuteOptions{Command: []string{"echo"}, Env: env, Logger: logger}), exec.ErrNotFound)
	require.Error(t, m.Execute(ExecuteOptions{Logger: logger, Command: []string{"true"}, Shell: "  "}))
	require.Error(t, m.Execute(ExecuteOptions{Logger: logger}))
	m.StopStarting()
	require.ErrorIs(t, m.Execute(ExecuteOptions{Logger: logger, Command: []string{"true"}}), context.Canceled)
}

func TestShutdownRacingStart(t *testing.T) {
	m := NewManager()
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := exec.Command("/bin/sh", "-c", "exec sleep 10")
			done, err := m.StartCommand(cmd)
			if errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				t.Error(err)
				return
			}
			defer done()
			if err := cmd.Wait(); err == nil {
				t.Error("missed shutdown signal")
			}
		}()
	}
	m.StopStarting()
	m.Signal(os.Kill)
	wg.Wait()
}

type stalledWriter struct {
	entered, release, drained chan struct{}
	buf                       bytes.Buffer
}

func (w *stalledWriter) Write(p []byte) (int, error) {
	if w.buf.Len() == 0 {
		close(w.entered)
		<-w.release
	}
	n, err := w.buf.Write(p)
	if w.buf.Len() == 6007+len("controller exited\n") {
		close(w.drained)
	}
	return n, err
}

func TestBlockedConsoleDoesNotHideExitOrLoseBufferedTail(t *testing.T) {
	w := &stalledWriter{entered: make(chan struct{}), release: make(chan struct{}), drained: make(chan struct{})}
	release := sync.OnceFunc(func() { close(w.release) })
	defer release()
	var diag bytes.Buffer
	log, err := mlog.NewProcLogger(mlog.ProcLoggerOptions{ConsoleOut: w, ConsoleErr: &diag})
	require.NoError(t, err)
	done := make(chan error, 1)
	failed := make(chan error, 1)
	go func() {
		err := NewManager().Execute(ExecuteOptions{
			Logger: log, Shell: "/bin/sh",
			Command:   []string{"echo start", "printf '%06000d\\n' 1", "exit 7"},
			OnFailure: func(err error) { failed <- err },
		})
		log.Error("critical failure")
		log.Print("controller exited")
		_ = log.Close()
		done <- err
	}()
	select {
	case <-w.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("write never started")
	}
	select {
	case err := <-failed:
		require.ErrorContains(t, err, "exit code 7")
	case <-time.After(time.Second):
		t.Fatal("blocked sink delayed failure notification")
	}
	select {
	case err := <-done:
		require.ErrorContains(t, err, "exit code 7")
		require.Contains(t, diag.String(), "critical failure")
	case <-time.After(2500 * time.Millisecond):
		t.Fatal("blocked sink hid child exit")
	}
	release()
	select {
	case <-w.drained:
		require.Equal(t, "start\n"+strings.Repeat("0", 5999)+"1\ncontroller exited\n", w.buf.String())
	case <-time.After(2 * time.Second):
		t.Fatal("lost output after sink recovered")
	}
}
