package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Exercise the real supervisor without inheriting any host setup options.
func configure(t *testing.T, spec string) string {
	t.Helper()
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if strings.HasPrefix(key, "MINIT_") {
			t.Setenv(key, "")
			require.NoError(t, os.Unsetenv(key))
		}
	}
	dir := t.TempDir()
	t.Setenv("MINIT_UNIT_DIR", dir)
	t.Setenv("MINIT_LOG_DIR", filepath.Join(dir, "logs"))
	t.Setenv("WORK", dir)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "test.yml"), []byte(spec), 0600))
	return dir
}

func startSupervisor(t *testing.T) (chan os.Signal, <-chan error) {
	t.Helper()
	signals := make(chan os.Signal, 1)
	done := make(chan error, 1)
	go func() { done <- run(nil, signals, 500*time.Millisecond); close(done) }()
	t.Cleanup(func() {
		select {
		case signals <- syscall.SIGTERM:
		default:
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("supervisor did not stop")
		}
	})
	return signals, done
}

func waitFile(t *testing.T, path string) {
	t.Helper()
	require.Eventually(t, func() bool { _, err := os.Stat(path); return err == nil }, 5*time.Second, 10*time.Millisecond)
}

func waitExit(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(6 * time.Second):
		t.Fatal("supervisor did not exit")
		return nil
	}
}

func TestShutdownDuringInitialization(t *testing.T) {
	dir := configure(t, `kind: once
name: init-job
critical: true
shell: /bin/sh
command:
  - trap 'touch "$WORK/stopped"; exit 0' TERM
  - touch "$WORK/ready"
  - while true; do sleep 0.05; done
---
kind: once
name: next-job
command: ["touch","$WORK/should-not-run"]
`)
	signals, done := startSupervisor(t)
	waitFile(t, filepath.Join(dir, "ready"))
	signals <- syscall.SIGTERM
	require.ErrorContains(t, waitExit(t, done), "initialization interrupted")
	require.FileExists(t, filepath.Join(dir, "stopped"))
	require.NoFileExists(t, filepath.Join(dir, "should-not-run"))
}

func TestShutdownProcessGroup(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux process groups")
	}
	dir := configure(t, `kind: daemon
name: service
shell: /bin/sh
command:
  - trap 'touch "$WORK/parent"; wait; exit 0' TERM
  - sh -c 'trap "touch $WORK/child; exit 0" TERM; touch "$WORK/ready"; while true; do sleep 0.05; done' &
  - wait
`)
	signals, done := startSupervisor(t)
	waitFile(t, filepath.Join(dir, "ready"))
	signals <- syscall.SIGTERM
	require.NoError(t, waitExit(t, done))
	require.FileExists(t, filepath.Join(dir, "parent"))
	require.FileExists(t, filepath.Join(dir, "child"))
}

func TestShutdownEscalation(t *testing.T) {
	dir := configure(t, `kind: daemon
name: ignore
shell: /bin/sh
command:
  - trap '' TERM
  - touch "$WORK/ready"
  - while true; do sleep 0.05; done
`)
	signals, done := startSupervisor(t)
	waitFile(t, filepath.Join(dir, "ready"))
	signals <- syscall.SIGTERM
	require.NoError(t, waitExit(t, done))
	data, err := os.ReadFile(filepath.Join(dir, "logs/minit.err.log"))
	require.NoError(t, err)
	require.Contains(t, string(data), "shutdown timed out")
}

func TestQuickExitWaitsForConcurrentOnce(t *testing.T) {
	dir := configure(t, `kind: once
name: background
blocking: false
critical: true
shell: /bin/sh
command:
  - while [ ! -e "$WORK/started" ]; do sleep 0.05; done
  - touch "$WORK/finished"
  - exit 2
---
kind: once
name: other
command: ["touch","$WORK/started"]
`)
	t.Setenv("MINIT_QUICK_EXIT", "true")
	_, done := startSupervisor(t)
	require.ErrorContains(t, waitExit(t, done), "once/background")
	require.FileExists(t, filepath.Join(dir, "finished"))
}

func TestCriticalCronInterruptsOverlappingJobs(t *testing.T) {
	dir := configure(t, `kind: cron
name: schedule
cron: "@every 1s"
shell: /bin/sh
critical: true
command:
  - if [ -e "$WORK/ready" ]; then exit 2; fi
  - touch "$WORK/ready"
  - exec sleep 30
`)
	_, done := startSupervisor(t)
	require.ErrorContains(t, waitExit(t, done), "cron/schedule")
	require.FileExists(t, filepath.Join(dir, "ready"))
}

func TestQuickExitConfiguration(t *testing.T) {
	dir := configure(t, "")
	t.Setenv("MINIT_QUICK_EXIT", "typo")
	require.ErrorContains(t, run(nil, nil, time.Second), "MINIT_QUICK_EXIT")
	t.Setenv("MINIT_QUICK_EXIT", "true")
	t.Setenv("MINIT_UNIT_JOB_KIND", "once")
	t.Setenv("MINIT_UNIT_JOB_CRITICAL", "true")
	t.Setenv("MINIT_UNIT_JOB_COMMAND", "echo 'hello there' > \"$WORK/result\"")
	t.Setenv("MINIT_UNIT_JOB_SHELL", " ")
	require.ErrorContains(t, run(nil, nil, time.Second), "env-job")
	t.Setenv("MINIT_UNIT_JOB_SHELL", "/bin/sh")
	require.NoError(t, run(nil, nil, time.Second))
	data, err := os.ReadFile(filepath.Join(dir, "result"))
	require.NoError(t, err)
	require.Equal(t, "hello there\n", string(data))
}

func TestShutdownTracksWorkersAfterShellExit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux process groups")
	}
	dir := configure(t, `kind: daemon
name: service
shell: /bin/sh
command:
  - trap 'exit 0' TERM
  - sh -c 'trap "" TERM; touch "$WORK/ready"; exec sleep 10' >/dev/null 2>&1 &
  - wait
`)
	signals, done := startSupervisor(t)
	waitFile(t, filepath.Join(dir, "ready"))
	signals <- syscall.SIGTERM
	require.NoError(t, waitExit(t, done))
	data, err := os.ReadFile(filepath.Join(dir, "logs/minit.err.log"))
	require.NoError(t, err)
	require.Contains(t, string(data), "shutdown timed out")
}

func TestQuickExitInterrupted(t *testing.T) {
	for _, blocking := range []string{"true", "false"} {
		t.Run(blocking, func(t *testing.T) {
			dir := configure(t, `kind: once
name: prepare
critical: true
blocking: `+blocking+`
shell: /bin/sh
command:
  - trap 'touch "$WORK/aborted"; exit 7' TERM
  - touch "$WORK/ready"
  - while true; do sleep 0.05; done
`)
			t.Setenv("MINIT_QUICK_EXIT", "true")
			signals, done := startSupervisor(t)
			waitFile(t, filepath.Join(dir, "ready"))
			signals <- syscall.SIGTERM
			require.ErrorContains(t, waitExit(t, done), "initialization interrupted")
			require.FileExists(t, filepath.Join(dir, "aborted"))
		})
	}
}

func TestCriticalLeaderExitsBeforeShutdown(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux process groups")
	}
	dir := configure(t, `kind: once
name: leader
critical: true
shell: /bin/sh
command:
  - sh -c 'trap "touch $WORK/stopped; exit 0" TERM; touch "$WORK/ready"; while true; do sleep 0.05; done' >/dev/null 2>&1 &
  - while [ ! -f "$WORK/ready" ]; do sleep 0.01; done
  - exit 9
`)
	_, done := startSupervisor(t)
	require.ErrorContains(t, waitExit(t, done), "exit code 9")
	require.FileExists(t, filepath.Join(dir, "stopped"))
}

func TestSignalDuringBlockedSetup(t *testing.T) {
	if os.Getenv("MINIT_TEST_BLOCKED_SETUP") == "1" {
		os.Args = os.Args[:1]
		main()
		return
	}
	dir := configure(t, "")
	t.Setenv("MINIT_TEST_BLOCKED_SETUP", "1")
	logs := filepath.Join(dir, "logs")
	require.NoError(t, os.Mkdir(logs, 0700))
	// Creating the first logger blocks opening the second output until a
	// reader appears. Exercise the real process so the syscall can stay blocked.
	require.NoError(t, syscall.Mkfifo(filepath.Join(logs, "minit.err.log"), 0600))
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSignalDuringBlockedSetup$")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	require.NoError(t, cmd.Start())
	waitFile(t, filepath.Join(logs, "minit.out.log"))
	require.NoError(t, cmd.Process.Signal(syscall.SIGTERM))
	require.Error(t, cmd.Wait())
	require.NoError(t, ctx.Err())
	require.Equal(t, 1, cmd.ProcessState.ExitCode())
	require.Contains(t, stderr.String(), "initialization interrupted")
}
