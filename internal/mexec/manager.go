package mexec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yankeguo/minit/internal/menv"
	"github.com/yankeguo/minit/internal/mlog"
	"github.com/yankeguo/minit/pkg/shellquote"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
)

type ExecuteOptions struct {
	Name         string
	Dir          string
	Shell        string
	Env          map[string]string
	Command      []string
	Charset      string
	SuccessCodes []int
	Logger       mlog.ProcLogger
	OnFailure    func(error) // called synchronously after Wait, before draining logs
}

type Manager interface {
	Signal(sig os.Signal)
	Execute(opts ExecuteOptions) error
}

// ProcessManager serializes process registration, shutdown and orphan reaping.
// Only exec.Cmd.Wait may collect the status of a registered child.
type ProcessManager struct {
	mu       sync.Mutex
	groups   sync.WaitGroup
	children map[int]*os.Process
	stopping bool
	forced   chan struct{}
}

func NewManager() *ProcessManager {
	return &ProcessManager{children: make(map[int]*os.Process), forced: make(chan struct{})}
}

func (m *ProcessManager) StopStarting() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopping = true
}

func (m *ProcessManager) StartCommand(cmd *exec.Cmd) (func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopping {
		return nil, context.Canceled
	}
	setSysProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	child := cmd.Process
	m.children[child.Pid] = child
	// The leader's exit status belongs to Cmd.Wait, but its group may
	// outlive it. Keep the group addressable even before shutdown starts.
	m.groups.Add(1)
	return func() {
		finish := func() {
			m.mu.Lock()
			if m.children[child.Pid] == child {
				delete(m.children, child.Pid)
			}
			m.mu.Unlock()
			m.groups.Done()
		}
		if !groupAlive(child.Pid) {
			finish()
			return
		}
		go func() {
			waitGroupExit(child.Pid, m.forced)
			finish()
		}()
	}, nil
}

// WaitGroups is called after StopStarting, so no new groups can be added.
func (m *ProcessManager) WaitGroups() { m.groups.Wait() }

func (m *ProcessManager) Signal(sig os.Signal) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pids := make([]int, 0, len(m.children))
	for pid := range m.children {
		pids = append(pids, pid)
	}
	sort.Ints(pids)
	for _, pid := range pids {
		if err := signalChild(m.children[pid], sig); err != nil && !errors.Is(err, os.ErrProcessDone) {
			mlog.Diagnosticf("signal process %d: %v", pid, err)
		}
	}
	if sig == os.Kill && m.stopping {
		select {
		case <-m.forced:
		default:
			close(m.forced)
		}
	}
}

// ParseShell validates the interpreter separately from its stdin script.
func ParseShell(shell string) ([]string, error) {
	argv, err := shellquote.Split(shell)
	if err != nil {
		return nil, fmt.Errorf("invalid shell: %w", err)
	}
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return nil, errors.New("empty shell executable")
	}
	return argv, nil
}

// Use the merged PATH without changing the environment of other units.
func resolveExecutable(name, path string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", errors.New("empty executable")
	}
	if strings.ContainsRune(name, os.PathSeparator) {
		return name, nil
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		candidate := dir + string(os.PathSeparator) + name
		if _, err := exec.LookPath(candidate); err == nil {
			if !filepath.IsAbs(candidate) {
				return "", &exec.Error{Name: name, Err: exec.ErrDot}
			}
			return candidate, nil
		}
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}

func command(opts ExecuteOptions) (*exec.Cmd, error) {
	if len(opts.Command) == 0 {
		return nil, errors.New("empty command")
	}
	env, err := menv.Construct(menv.Environ(), opts.Env)
	if err != nil {
		return nil, fmt.Errorf("construct environment: %w", err)
	}
	var argv []string
	if opts.Shell != "" {
		argv, err = ParseShell(opts.Shell)
		if err != nil {
			return nil, err
		}
	} else {
		for _, arg := range opts.Command {
			argv = append(argv, os.Expand(arg, func(k string) string { return env[k] }))
		}
	}
	path, err := resolveExecutable(argv[0], env["PATH"])
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(path, argv[1:]...)
	cmd.Args[0] = argv[0]
	cmd.Dir = opts.Dir
	cmd.Env = make([]string, 0, len(env))
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	if opts.Shell != "" {
		cmd.Stdin = strings.NewReader(strings.Join(opts.Command, "\n"))
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd, nil
}

func (m *ProcessManager) Execute(opts ExecuteOptions) error {
	if opts.Logger == nil {
		return errors.New("missing process logger")
	}
	cmd, err := command(opts)
	if err != nil {
		return err
	}

	// Own the read ends: Cmd.Wait closes StdoutPipe/StderrPipe before a slow
	// reader can drain the final bytes. Close our writer copies after Start.
	out, outW, err := os.Pipe()
	if err != nil {
		return err
	}
	defer out.Close()
	stderr, errW, err := os.Pipe()
	if err != nil {
		outW.Close()
		return err
	}
	defer stderr.Close()
	cmd.Stdout, cmd.Stderr = outW, errW
	done, err := m.StartCommand(cmd)
	outW.Close()
	errW.Close()
	if err != nil {
		return err
	}

	var enc encoding.Encoding
	switch strings.ToLower(opts.Charset) {
	case "":
	case "gb18030":
		enc = simplifiedchinese.GB18030
	case "gbk":
		enc = simplifiedchinese.GBK
	default:
		opts.Logger.Error("unknown charset: ", opts.Charset)
	}
	results := make(chan error, 2)
	stream := func(dst mlog.Output, src io.Reader) {
		if enc != nil {
			src = enc.NewDecoder().Reader(src)
		}
		_, err := dst.ReadFrom(src)
		results <- err
	}
	go stream(opts.Logger.Out(), out)
	go stream(opts.Logger.Err(), stderr)
	waitErr := cmd.Wait()
	result := commandResult(cmd, waitErr, opts.SuccessCodes)
	done()
	if result != nil && opts.OnFailure != nil {
		opts.OnFailure(result)
	}
	// A grandchild may have inherited a writer. Bound that wait, but allow
	// normal readers to drain until EOF, even after a fast command exits.
	deadline := time.After(cmd.WaitDelay)
	var streamErr error
	for range 2 {
		select {
		case err := <-results:
			streamErr = errors.Join(streamErr, err)
		case <-deadline:
			// A custom logger may be blocked in Write, not Read. The
			// deferred closes release readers without waiting on that sink.
			return result
		}
	}
	if streamErr != nil {
		opts.Logger.Errorf("minit: %s: log stream failed: %v", opts.Name, streamErr)
	}
	return result
}

func commandResult(cmd *exec.Cmd, waitErr error, successCodes []int) error {
	var exit *exec.ExitError
	if waitErr != nil && !errors.As(waitErr, &exit) {
		return waitErr
	}
	code := cmd.ProcessState.ExitCode()
	if checkSuccessCode(successCodes, code) {
		return nil
	}
	if waitErr != nil {
		return fmt.Errorf("exit code %d is not in success_codes: %w", code, waitErr)
	}
	return fmt.Errorf("exit code %d is not in success_codes", code)
}

func checkSuccessCode(successCodes []int, code int) bool {
	if len(successCodes) == 0 {
		return code == 0
	}
	for _, c := range successCodes {
		if c == code {
			return true
		}
	}
	return false
}
