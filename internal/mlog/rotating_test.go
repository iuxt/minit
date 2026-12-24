package mlog

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRotationRetainsNewestAfterRestart(t *testing.T) {
	dir := t.TempDir()
	opts := RotatingFileOptions{Dir: dir, Filename: "app", MaxFileSize: 1, MaxFileCount: 2}
	for _, s := range []string{"AA", "BB", "CC", "DD"} {
		w, err := NewRotatingFile(opts)
		require.NoError(t, err)
		_, err = io.WriteString(w, s)
		require.NoError(t, err)
		require.NoError(t, w.Close())
		_, err = w.Write(nil)
		require.ErrorIs(t, err, os.ErrClosed)
	}
	for name, want := range map[string]string{"app.1.log": "DD", "app.2.log": "CC", "app.log": ""} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		require.Equal(t, want, string(data))
	}
}

func TestConcurrentRotation(t *testing.T) {
	dir := t.TempDir()
	w, err := NewRotatingFile(RotatingFileOptions{Dir: dir, Filename: "app", MaxFileSize: 32})
	require.NoError(t, err)
	var wg sync.WaitGroup
	var want, got []string
	for i := 0; i < 6; i++ {
		for j := 0; j < 50; j++ {
			want = append(want, fmt.Sprintf("%d.%d", i, j))
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if _, err := fmt.Fprintf(w, "%d.%d\n", i, j); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	require.NoError(t, w.Close())
	files, err := filepath.Glob(filepath.Join(dir, "*.log"))
	require.NoError(t, err)
	require.Greater(t, len(files), 1)
	for _, path := range files {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		got = append(got, strings.Fields(string(data))...)
	}
	require.ElementsMatch(t, want, got)
}

func TestLogFailures(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.1.log")
	require.NoError(t, os.Mkdir(path, 0755))
	w, err := NewRotatingFile(RotatingFileOptions{Dir: dir, Filename: "app", MaxFileSize: 1, MaxFileCount: 1})
	require.NoError(t, err)
	defer w.Close()
	_, err = w.Write([]byte("AA"))
	require.Error(t, err)
	require.NoError(t, os.Remove(path))
	_, err = w.Write([]byte("BB"))
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "AABB", string(data))
	_, err = CreateSimpleLogger(filepath.Join(path, "sub"), "app", "")
	require.ErrorContains(t, err, "log directory")
}

type failedSink struct{}

func (failedSink) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestMultiOutputSurvivesFailedSink(t *testing.T) {
	var console bytes.Buffer
	out := MultiOutput(NewWriterOutput(failedSink{}, nil, nil), NewWriterOutput(&console, nil, nil))
	_, err := out.Write([]byte("first\n"))
	require.ErrorContains(t, err, "disk full")
	n, err := out.ReadFrom(strings.NewReader("second\nthird"))
	require.ErrorContains(t, err, "disk full")
	require.EqualValues(t, 12, n)
	require.Equal(t, "first\nsecond\nthird\n", console.String())
}

func TestRotationUpgradesLegacyArchives(t *testing.T) {
	for _, tc := range []struct {
		name  string
		slots []string
		want  []string
	}{
		{"ascending", []string{"A", "B"}, []string{"D", "B"}},
		{"wrapped", []string{"C", "A", "B"}, []string{"D", "C", "B"}},
		{"current", []string{"C", "B", "A"}, []string{"D", "C", "B"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := func(i int) string { return filepath.Join(dir, fmt.Sprintf("app.%d.log", i+1)) }
			for i, text := range tc.slots {
				require.NoError(t, os.WriteFile(path(i), []byte(text), 0644))
				when := time.Unix(1700000000+int64(text[0])*10, 0)
				require.NoError(t, os.Chtimes(path(i), when, when))
			}
			w, err := NewRotatingFile(RotatingFileOptions{Dir: dir, Filename: "app", MaxFileSize: 1, MaxFileCount: int64(len(tc.slots))})
			require.NoError(t, err)
			_, err = io.WriteString(w, "D\n")
			require.NoError(t, err)
			require.NoError(t, w.Close())
			for i, want := range tc.want {
				data, err := os.ReadFile(path(i))
				require.NoError(t, err)
				require.Equal(t, want, strings.TrimSpace(string(data)))
			}
		})
	}
}
