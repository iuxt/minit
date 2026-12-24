package mlog

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

type rotatingFile struct {
	opts RotatingFileOptions
	// The descriptor and its size belong to one generation. Never swap them
	// between a write and its accounting, or while another writer is active.
	mu      sync.Mutex
	fd      *os.File
	size    int64
	next    int64
	closed  bool
	ordered bool
}

// RotatingFileOptions controls the active file and its numbered archives.
type RotatingFileOptions struct {
	Dir          string
	Filename     string
	MaxFileSize  int64
	MaxFileCount int64 // zero keeps all archives
}

func NewRotatingFile(opts RotatingFileOptions) (io.WriteCloser, error) {
	if opts.MaxFileSize == 0 {
		opts.MaxFileSize = 128 * 1024 * 1024
	}
	if opts.MaxFileSize < 0 || opts.MaxFileCount < 0 {
		return nil, errors.New("invalid log rotation limits")
	}
	rf := &rotatingFile{opts: opts, next: 1}
	if err := rf.open(); err != nil {
		return nil, err
	}
	return rf, nil
}

func (rf *rotatingFile) currentPath() string {
	return filepath.Join(rf.opts.Dir, rf.opts.Filename+".log")
}

func (rf *rotatingFile) rotatedPath(id int64) string {
	return filepath.Join(rf.opts.Dir, fmt.Sprintf("%s.%d.log", rf.opts.Filename, id))
}

func (rf *rotatingFile) open() error {
	fd, err := os.OpenFile(rf.currentPath(), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	info, err := fd.Stat()
	if err != nil {
		_ = fd.Close()
		return err
	}
	rf.fd, rf.size = fd, info.Size()
	return nil
}

// Older versions filled slots in ascending order, then reused slot 1.
// Normalize once before the first bounded rotation. Stable ties preserve
// current numbering on filesystems with coarse timestamps.
func (rf *rotatingFile) orderArchives() error {
	var archives []os.FileInfo
	var paths []string
	for i := int64(1); i <= rf.opts.MaxFileCount; i++ {
		path := rf.rotatedPath(i)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("invalid log archive %s", path)
		}
		archives = append(archives, info)
		paths = append(paths, path)
	}
	newer := func(i, j int) bool { return archives[i].ModTime().After(archives[j].ModTime()) }
	if sort.SliceIsSorted(archives, newer) {
		return nil
	}
	sort.SliceStable(archives, newer)
	// Preserve every source before replacing any slot. A failed install
	// leaves the remaining originals in the recovery directory.
	dir, err := os.MkdirTemp(rf.opts.Dir, ".minit-archives-")
	if err != nil {
		return err
	}
	for _, info := range archives {
		if err := os.Link(filepath.Join(rf.opts.Dir, info.Name()), filepath.Join(dir, info.Name())); err != nil {
			return errors.Join(err, os.RemoveAll(dir))
		}
	}
	for i, info := range archives {
		if err := os.Rename(filepath.Join(dir, info.Name()), paths[i]); err != nil {
			return fmt.Errorf("reorder archives (backup in %s): %w", dir, err)
		}
	}
	return os.RemoveAll(dir)
}

// rotate runs under mu. With bounded retention .1 is always the newest
// archive, so restarting minit does not reset the retention order.
func (rf *rotatingFile) rotate() error {
	id := int64(1)
	if limit := rf.opts.MaxFileCount; limit > 0 {
		if !rf.ordered {
			if err := rf.orderArchives(); err != nil {
				return err
			}
			rf.ordered = true
		}
		for i := limit; i > 1; i-- {
			if err := os.Rename(rf.rotatedPath(i-1), rf.rotatedPath(i)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	} else {
		for {
			_, err := os.Lstat(rf.rotatedPath(rf.next))
			if os.IsNotExist(err) {
				break
			}
			if err != nil {
				return err
			}
			rf.next++
		}
		id = rf.next
	}
	if err := os.Rename(rf.currentPath(), rf.rotatedPath(id)); err != nil {
		return err
	}
	// Leave fd nil on reopen failure so a subsequent write can retry.
	old := rf.fd
	rf.fd = nil
	return errors.Join(old.Close(), rf.open())
}

func (rf *rotatingFile) Write(p []byte) (int, error) {
	rf.mu.Lock()
	defer rf.mu.Unlock()
	if rf.closed {
		return 0, os.ErrClosed
	}
	if rf.fd == nil {
		if err := rf.open(); err != nil {
			return 0, err
		}
	}
	n, err := rf.fd.Write(p)
	rf.size += int64(n)
	if err == nil && rf.size > rf.opts.MaxFileSize {
		err = rf.rotate()
	}
	return n, err
}

func (rf *rotatingFile) Close() error {
	rf.mu.Lock()
	defer rf.mu.Unlock()
	rf.closed = true
	if rf.fd == nil {
		return nil
	}
	err := rf.fd.Close()
	rf.fd = nil
	return err
}
