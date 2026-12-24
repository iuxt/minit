package munit

import (
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadDir(t *testing.T) {
	blocking := false
	units, err := LoadDir("testdata")
	require.NoError(t, err)
	require.NotEmpty(t, units)

	sort.Slice(units, func(i, j int) bool {
		return units[i].Name < units[j].Name
	})

	require.Equal(t, []Unit{
		{
			Kind:     "once",
			Count:    1,
			Blocking: &blocking,
			Name:     "task-1",
			Group:    "group-echo",
			Command:  []string{"echo", "once", "$HOME"},
		},
		{
			Kind:         "daemon",
			Name:         "task-2",
			Group:        "group-echo",
			Count:        3,
			Critical:     true,
			Shell:        "/bin/bash",
			Command:      []string{"sleep 1 && echo hello world"},
			Charset:      "gbk",
			SuccessCodes: []int{0, 1, 2},
		},
		{
			Kind:    "daemon",
			Name:    "task-3",
			Count:   3,
			Command: []string{"sleep", "5"},
		},
		{
			Kind:      "cron",
			Count:     1,
			Name:      "task-4",
			Command:   []string{"echo", "cron"},
			Cron:      "@every ${DEBUG_EVERY}",
			Immediate: true,
		},
		{
			Kind:  "render",
			Count: 1,
			Name:  "task-5",
			Raw:   true,
			Files: []string{"testdata/conf/*.conf"},
		},
	}, units)
}

func TestUnitFileType(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, syscall.Mkfifo(path, 0600))
	_, err := LoadFile(path)
	require.ErrorContains(t, err, "not a regular file")
	require.NoError(t, os.Remove(path))
	target := filepath.Join(dir, "config")
	require.NoError(t, os.WriteFile(target, []byte("kind: once\nname: job"), 0600))
	require.NoError(t, os.Symlink(target, path))
	units, err := LoadFile(path)
	require.NoError(t, err)
	require.Len(t, units, 1)
}
