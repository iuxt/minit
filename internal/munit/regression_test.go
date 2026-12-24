package munit

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestArgsPreserveCommandSeparator(t *testing.T) {
	command := []string{"grep", "--", "pattern", "file"}
	for _, prefix := range [][]string{nil, {"--once", "--"}} {
		u, ok, err := LoadArgs(append(prefix, command...))
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, command, u.Command)
	}
}

func TestReplicasCannotShadowExplicitNames(t *testing.T) {
	for _, order := range []string{"-1", "1"} {
		env := map[string]string{
			"MINIT_UNIT_ONE_COMMAND": "true", "MINIT_UNIT_ONE_NAME": "worker", "MINIT_UNIT_ONE_COUNT": "2",
			"MINIT_UNIT_TWO_COMMAND": "true", "MINIT_UNIT_TWO_NAME": "worker-1", "MINIT_UNIT_TWO_ORDER": order,
		}
		_, _, err := Load(LoadOptions{Env: env})
		require.ErrorContains(t, err, "worker-1")
	}
}

func TestEnvUnitOrderingAndScript(t *testing.T) {
	script := "echo 'hello world'\nprintf '%s' \"$HOME\""
	env := map[string]string{
		"MINIT_UNIT_A_COMMAND": script,
		"MINIT_UNIT_A_SHELL":   "/bin/sh",
		"MINIT_UNIT_A_KIND":    "once",
		"MINIT_UNIT_B_COMMAND": "true",
		"MINIT_UNIT_B_KIND":    "once",
	}
	for i := 0; i < 20; i++ {
		units, _, err := Load(LoadOptions{Env: env})
		require.NoError(t, err)
		require.Len(t, units, 2)
		require.Equal(t, "env-a", units[0].Name)
		require.Equal(t, []string{script}, units[0].Command)
	}
}

func TestInvalidUnitEnv(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"COUNT", "-1"}, {"COUNT", "0"}, {"COUNT", "65536"}, {"COUNT", "9999999999999999999999"},
		{"ORDER", "1.5"}, {"CRITICAL", "ture"}, {"BLOCKING", "nope"}, {"IMMEDIATE", ""}, {"RAW", "2"},
		{"ENV", "invalid"}, {"SUCCESS_CODES", "0,typo"}, {"SUCCESS_CODES", "256"},
	} {
		key := "MINIT_UNIT_TEST_" + tc.key
		env := map[string]string{"MINIT_UNIT_TEST_COMMAND": "true", key: tc.value}
		_, _, err := Load(LoadOptions{Env: env})
		require.ErrorContains(t, err, key)
	}
	for _, shell := range []string{"  ", "''", "'broken"} {
		require.ErrorContains(t, Unit{Command: []string{"true"}, Shell: shell}.RequireCommand(), "shell")
	}
	require.Error(t, Unit{Command: []string{""}}.RequireCommand())
	require.Error(t, Unit{}.RequireCommand())
}

func TestInvalidDocumentsAndDirectories(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "init.yaml")
	for _, tc := range []struct{ doc, want string }{
		{"name: job", "missing kind"}, {"kind: once\nblock: false", "block"},
		{"kind: once\ncount: -1", "count"}, {"kind: once\ncount: 0", "count"},
		{"kind: once\nsuccess_codes: [256]", "success_codes"}, {"name: [", "yaml"},
	} {
		require.NoError(t, os.WriteFile(file, []byte("---\n# empty\n---\n"+tc.doc), 0600))
		_, err := LoadFile(file)
		require.ErrorContains(t, err, tc.want)
		require.ErrorContains(t, err, file)
		require.ErrorContains(t, err, "document 2")
	}
	_, err := LoadDir(file)
	require.ErrorContains(t, err, file)
	_, err = LoadDir(filepath.Join(dir, "missing"))
	require.Error(t, err)
}
