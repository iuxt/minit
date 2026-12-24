package mlog

import (
	"bytes"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLog(t *testing.T) {
	log, err := NewProcLogger(ProcLoggerOptions{
		FileOptions: &RotatingFileOptions{
			Dir:      t.TempDir(),
			Filename: "test",
		},
		ConsolePrefix: "test",
	})
	require.NoError(t, err)
	defer log.Close()
	log.Print("hello", "world")
	log.Printf("hello, %s", "world")
	log.Error("error", "world")
	log.Errorf("error, %s", "world")
}

func TestStalledSinkHasBoundedBacklog(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	s := &sink{dst: w}
	_, err := s.Write([]byte("a"))
	require.ErrorIs(t, err, os.ErrDeadlineExceeded)
	tail := bytes.Repeat([]byte("b"), maxBacklog)
	_, err = s.Write(tail)
	require.NoError(t, err)
	tail[0] = 'c'
	n, err := s.Write([]byte("overflow"))
	require.Zero(t, n)
	require.ErrorContains(t, err, "backlog full")
	require.NoError(t, s.Close())
	data, err := io.ReadAll(r)
	require.NoError(t, err)
	require.Equal(t, append([]byte("a"), bytes.Repeat([]byte("b"), maxBacklog)...), data)
	_, err = s.Write(nil)
	require.ErrorIs(t, err, os.ErrClosed)
}
