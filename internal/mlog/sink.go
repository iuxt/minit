package mlog

import (
	"bytes"
	"errors"
	"io"
	"os"
	"sync"
	"time"
)

const (
	writeTimeout = 500 * time.Millisecond
	maxBacklog   = 256 << 10
)

// A blocked device cannot be interrupted through io.Writer. Keep at most
// one write in flight per destination and retain a bounded tail for recovery.
// Healthy writes remain synchronous, including their errors.
type sink struct {
	dst     io.Writer
	writeMu sync.Mutex // serialize callers, never held by the device writer
	mu      sync.Mutex
	active  bool
	backlog []byte
	closed  bool
}

type writeResult struct {
	n   int
	err error
}

func (s *sink) Write(p []byte) (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, os.ErrClosed
	}
	if s.active {
		// The preceding caller timed out. Do not wait again on this sink.
		defer s.mu.Unlock()
		if len(p) > maxBacklog-len(s.backlog) {
			return 0, errors.New("log backlog full")
		}
		s.backlog = append(s.backlog, p...)
		return len(p), nil
	}
	s.active = true
	s.mu.Unlock()

	done := make(chan writeResult, 1)
	go s.drain(bytes.Clone(p), done)
	select {
	case result := <-done:
		return result.n, result.err
	case <-time.After(writeTimeout):
		return len(p), os.ErrDeadlineExceeded
	}
}

func (s *sink) drain(p []byte, done chan<- writeResult) {
	for {
		n, err := s.dst.Write(p)
		if err == nil && n != len(p) {
			err = io.ErrShortWrite
		}
		s.mu.Lock()
		if len(s.backlog) == 0 {
			s.active = false
			closed := s.closed
			s.mu.Unlock()
			done <- writeResult{n, err}
			if closed {
				_ = s.closeDestination()
			}
			return
		}
		p, s.backlog = s.backlog, nil
		s.mu.Unlock()
	}
}

func (s *sink) closeDestination() error {
	if c, ok := s.dst.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

func (s *sink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.active {
		// The outstanding writer owns the descriptor until it returns.
		return nil
	}
	return s.closeDestination()
}
