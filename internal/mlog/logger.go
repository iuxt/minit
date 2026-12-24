package mlog

import (
	"fmt"
	"io"
	"os"
	"reflect"
	"sync"

	"github.com/yankeguo/minit/internal/merrs"
)

type ProcLoggerOptions struct {
	ConsoleOut    io.Writer
	ConsoleErr    io.Writer
	ConsolePrefix string

	FilePrefix  string
	FileOptions *RotatingFileOptions
}

type ProcLogger interface {
	io.Closer
	Print(items ...interface{})
	Printf(layout string, items ...interface{})
	Error(items ...interface{})
	Errorf(layout string, items ...interface{})

	ProcOutput
}

type procLogger struct {
	out Output
	err Output
}

// Console streams are borrowed and may refer to the same writer.
type consoleWriter struct {
	mu  *sync.Mutex
	dst io.Writer
}

func (w consoleWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.dst.Write(p)
}

func NewProcLogger(opts ProcLoggerOptions) (pl ProcLogger, err error) {
	if opts.ConsoleOut == nil {
		opts.ConsoleOut = os.Stdout
	}
	if opts.ConsoleErr == nil {
		opts.ConsoleErr = os.Stderr
	}

	outMu, errMu := new(sync.Mutex), new(sync.Mutex)
	if !reflect.ValueOf(opts.ConsoleOut).Comparable() || opts.ConsoleOut == opts.ConsoleErr {
		errMu = outMu
	}
	opts.ConsoleOut = &sink{dst: consoleWriter{outMu, opts.ConsoleOut}}
	opts.ConsoleErr = &sink{dst: consoleWriter{errMu, opts.ConsoleErr}}
	if opts.FileOptions == nil {
		pl = &procLogger{
			out: NewWriterOutput(opts.ConsoleOut, []byte(opts.ConsolePrefix), nil),
			err: NewWriterOutput(opts.ConsoleErr, []byte(opts.ConsolePrefix), nil),
		}
		return
	}

	fileOpts := *opts.FileOptions
	if fileOpts.MaxFileSize == 0 {
		fileOpts.MaxFileSize = 128 * 1024 * 1024
	}
	if fileOpts.MaxFileCount == 0 {
		fileOpts.MaxFileCount = 5
	}

	var fileOut io.WriteCloser
	if fileOut, err = NewRotatingFile(RotatingFileOptions{
		Dir:          fileOpts.Dir,
		Filename:     fileOpts.Filename + ".out",
		MaxFileSize:  fileOpts.MaxFileSize,
		MaxFileCount: fileOpts.MaxFileCount,
	}); err != nil {
		return
	}

	var fileErr io.WriteCloser
	if fileErr, err = NewRotatingFile(RotatingFileOptions{
		Dir:          fileOpts.Dir,
		Filename:     fileOpts.Filename + ".err",
		MaxFileSize:  fileOpts.MaxFileSize,
		MaxFileCount: fileOpts.MaxFileCount,
	}); err != nil {
		_ = fileOut.Close()
		return
	}

	pl = &procLogger{
		out: MultiOutput(
			NewWriterOutput(&sink{dst: fileOut}, []byte(opts.FilePrefix), nil),
			NewWriterOutput(opts.ConsoleOut, []byte(opts.ConsolePrefix), nil),
		),
		err: MultiOutput(
			NewWriterOutput(&sink{dst: fileErr}, []byte(opts.FilePrefix), nil),
			NewWriterOutput(opts.ConsoleErr, []byte(opts.ConsolePrefix), nil),
		),
	}
	return
}

func (pl *procLogger) Close() error {
	eg := merrs.NewErrorGroup()
	eg.Add(pl.out.Close())
	eg.Add(pl.err.Close())
	return eg.Unwrap()
}

var diagnostics = &sink{dst: os.Stderr}

// Diagnosticf also bounds writes made outside a unit logger, including
// the final error reported while exiting.
func Diagnosticf(format string, args ...any) {
	fmt.Fprintf(diagnostics, "minit: "+format+"\n", args...)
}

func (pl *procLogger) write(out Output, p []byte) {
	if _, err := out.Write(p); err != nil {
		Diagnosticf("log write failed: %v", err)
	}
}

func (pl *procLogger) Print(items ...interface{}) {
	pl.write(pl.out, append([]byte(fmt.Sprint(items...)), '\n'))
}

func (pl *procLogger) Error(items ...interface{}) {
	pl.write(pl.err, append([]byte(fmt.Sprint(items...)), '\n'))
}

func (pl *procLogger) Printf(pattern string, items ...interface{}) {
	pl.write(pl.out, append([]byte(fmt.Sprintf(pattern, items...)), '\n'))
}

func (pl *procLogger) Errorf(pattern string, items ...interface{}) {
	pl.write(pl.err, append([]byte(fmt.Sprintf(pattern, items...)), '\n'))
}

func (pl *procLogger) Out() Output {
	return pl.out
}

func (pl *procLogger) Err() Output {
	return pl.err
}

const (
	dirNone = "none"
)

func CreateSimpleLogger(dir string, name string, pfx string) (ProcLogger, error) {
	var fo *RotatingFileOptions

	if dir != "" && dir != dirNone {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("create log directory %q: %w", dir, err)
		}
		fo = &RotatingFileOptions{
			Dir:      dir,
			Filename: name,
		}
	}

	return NewProcLogger(ProcLoggerOptions{
		ConsolePrefix: pfx,
		FileOptions:   fo,
	})
}
