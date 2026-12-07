package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseCurlArgs(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantURL    string
		wantMethod string
	}{
		{
			name:       "default GET",
			args:       []string{"https://example.com/api"},
			wantURL:    "https://example.com/api",
			wantMethod: "GET",
		},
		{
			name:       "upload-file implies PUT",
			args:       []string{"--upload-file", "test.bin", "https://example.com/upload"},
			wantURL:    "https://example.com/upload",
			wantMethod: "PUT",
		},
		{
			name:       "short -T implies PUT",
			args:       []string{"-T", "test.bin", "https://example.com/upload"},
			wantURL:    "https://example.com/upload",
			wantMethod: "PUT",
		},
		{
			name:       "attached -XPOST",
			args:       []string{"-XPOST", "https://example.com/api"},
			wantURL:    "https://example.com/api",
			wantMethod: "POST",
		},
		{
			name:       "attached --request=DELETE",
			args:       []string{"--request=delete", "https://example.com/item"},
			wantURL:    "https://example.com/item",
			wantMethod: "DELETE",
		},
		{
			name:       "explicit -X overrides --upload-file",
			args:       []string{"--upload-file", "test.bin", "-X", "PATCH", "https://example.com/upload"},
			wantURL:    "https://example.com/upload",
			wantMethod: "PATCH",
		},
		{
			name:       "-d implies POST",
			args:       []string{"-d", "hello", "https://example.com/post"},
			wantURL:    "https://example.com/post",
			wantMethod: "POST",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotURL, gotMethod := parseCurlArgs(tc.args)
			require.Equal(t, tc.wantURL, gotURL)
			require.Equal(t, tc.wantMethod, gotMethod)
		})
	}
}

func TestSplitCurlArgs(t *testing.T) {
	t.Run("--sec=value stays in keyFlags", func(t *testing.T) {
		keyFlags, passthrough := splitCurlArgs([]string{"--sec=01", "https://example.com"})
		require.Equal(t, []string{"--sec=01"}, keyFlags)
		require.Equal(t, []string{"https://example.com"}, passthrough)
	})

	t.Run("non-flag sec value is not swallowed", func(t *testing.T) {
		keyFlags, passthrough := splitCurlArgs([]string{"-d", "sec", "https://example.com"})
		require.Empty(t, keyFlags)
		require.Equal(t, []string{"-d", "sec", "https://example.com"}, passthrough)
	})

	t.Run("single-dash -prompt-sec does not swallow next arg", func(t *testing.T) {
		keyFlags, passthrough := splitCurlArgs([]string{"-prompt-sec", "https://example.com"})
		require.Equal(t, []string{"-prompt-sec"}, keyFlags)
		require.Equal(t, []string{"https://example.com"}, passthrough)
	})

	t.Run("--help goes to keyFlags", func(t *testing.T) {
		keyFlags, passthrough := splitCurlArgs([]string{"--help"})
		require.Equal(t, []string{"--help"}, keyFlags)
		require.Empty(t, passthrough)
	})
}
