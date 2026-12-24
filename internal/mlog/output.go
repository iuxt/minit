package mlog

import (
	"bufio"
	"errors"
	"io"
)

// Output accepts individual log lines and streams.
type Output interface {
	io.WriteCloser
	io.ReaderFrom
}

type ProcOutput interface {
	Out() Output
	Err() Output
}

type writerOutput struct {
	pfx, sfx []byte
	w        io.Writer
}

func NewWriterOutput(w io.Writer, pfx, sfx []byte) Output {
	return &writerOutput{w: w, pfx: pfx, sfx: sfx}
}

func (w *writerOutput) Write(p []byte) (int, error) {
	line := p
	if len(w.pfx)+len(w.sfx) > 0 {
		line = make([]byte, 0, len(w.pfx)+len(p)+len(w.sfx))
		line = append(line, w.pfx...)
		line = append(line, p...)
		line = append(line, w.sfx...)
	}
	n, err := w.w.Write(line)
	if n != len(line) && err == nil {
		err = io.ErrShortWrite
	}
	return min(len(p), max(0, n-len(w.pfx))), err
}

func (w *writerOutput) Close() error {
	if c, ok := w.w.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

func (w *writerOutput) ReadFrom(r io.Reader) (int64, error) { return readLines(w, r) }

// Keep draining after a failed sink so it cannot block the child or starve
// healthy destinations. Retain only the first write error for this stream.
func readLines(dst io.Writer, src io.Reader) (int64, error) {
	br := bufio.NewReader(src)
	var total int64
	var first error
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			total += int64(len(line))
			if line[len(line)-1] != '\n' {
				line = append(line, '\n')
			}
			if _, e := dst.Write(line); first == nil {
				first = e
			}
		}
		if err != nil {
			if err == io.EOF {
				return total, first
			}
			return total, errors.Join(first, err)
		}
	}
}

type multiOutput struct{ outputs []Output }

func MultiOutput(outputs ...Output) Output { return &multiOutput{outputs: outputs} }

func (m *multiOutput) Close() error {
	var result error
	for _, out := range m.outputs {
		result = errors.Join(result, out.Close())
	}
	return result
}

func (m *multiOutput) Write(p []byte) (int, error) {
	var result error
	n := len(p)
	for _, out := range m.outputs {
		written, err := out.Write(p)
		n = min(n, written)
		result = errors.Join(result, err)
	}
	return n, result
}

func (m *multiOutput) ReadFrom(r io.Reader) (int64, error) { return readLines(m, r) }
