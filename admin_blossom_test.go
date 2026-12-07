package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdminInvalidRelayURLDoesNotPanic(t *testing.T) {
	for _, bad := range []string{"", "://bad", "ftp://example.com"} {
		err := app.Run(t.Context(), []string{"nak", "admin", "--sec", "01", "stats", bad})
		require.ErrorContains(t, err, "invalid relay URL")
	}
}

func TestBlossomInvalidServerURLDoesNotPanic(t *testing.T) {
	pk := "79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798"

	for _, bad := range []string{"", "://bad"} {
		err := app.Run(t.Context(), []string{"nak", "blossom", "-s", bad, "list", pk})
		require.ErrorContains(t, err, "invalid blossom server URL")

		err = app.Run(t.Context(), []string{"nak", "blossom", "--sec", "01", "-s", bad, "upload"})
		require.ErrorContains(t, err, "invalid blossom server URL")
	}
}
