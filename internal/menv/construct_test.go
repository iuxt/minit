package menv

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConstruct(t *testing.T) {
	envs, err := Construct(map[string]string{
		"HOME": "/home/minit",
	}, map[string]string{
		"HOME-":         "NONE",
		"MINIT_ENV_BUF": "{{stringsToUpper \"bbb\"}}",
	})
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"BUF": "BBB",
	}, envs)
}

func TestTemplateDependencies(t *testing.T) {
	sys := map[string]string{"PATH": "/bin"}
	extra := map[string]string{
		"MINIT_ENV_A":    "{{if .Env.B}}{{stringsToUpper .Env.B}}{{end}}",
		"MINIT_ENV_B":    "{{index .Env \"Z\"}}",
		"MINIT_ENV_Z":    "hello",
		"MINIT_ENV_PATH": "/app:{{.Env.PATH}}",
	}
	for i := 0; i < 20; i++ {
		got, err := Construct(sys, extra)
		require.NoError(t, err)
		require.Equal(t, map[string]string{"A": "HELLO", "B": "hello", "Z": "hello", "PATH": "/app:/bin"}, got)
	}
	extra["MINIT_ENV_Z"] = "{{$.Env.A}}"
	_, err := Construct(sys, extra)
	require.ErrorContains(t, err, "cyclic")
	require.ErrorContains(t, err, "MINIT_ENV_Z")
	_, err = Construct(nil, map[string]string{"MINIT_ENV_BAD": "{{"})
	require.ErrorContains(t, err, "MINIT_ENV_BAD")
}

func TestEnvironmentTemplateScopes(t *testing.T) {
	got, err := Construct(nil, map[string]string{
		"MINIT_ENV_A": `{{with dict "Env" (dict "X" "local")}}{{.Env.X}}-{{$.Env.Z}}{{end}}`,
		"MINIT_ENV_B": `{{range dict "entry" (dict "Env" (dict "X" "item"))}}{{index .Env "X"}}{{end}}`,
		"MINIT_ENV_C": `{{or .Env.C "fallback"}}`,
		"MINIT_ENV_D": `{{(.Env).Z}}`,
		"MINIT_ENV_E": `{{define "sub"}}{{.Env.Z}}{{end}}{{template "sub" .}}`,
		"MINIT_ENV_X": `{{.Env.A}}/{{.Env.B}}`,
		"MINIT_ENV_Z": "root",
	})
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"A": "local-root", "B": "item", "C": "fallback", "D": "root",
		"E": "root", "X": "local-root/item", "Z": "root",
	}, got)
}
