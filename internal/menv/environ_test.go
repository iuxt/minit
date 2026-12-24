package menv

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEnviron(t *testing.T) {
	t.Setenv("TEST_MINIT_ENVIRON", "a=b")
	m := Environ()
	require.Equal(t, "a=b", m["TEST_MINIT_ENVIRON"])
}
