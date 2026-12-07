package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	stdjson "encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/khatru"
	"fiatjaf.com/nostr/sdk"
	"github.com/stretchr/testify/require"
)

func TestDecodeBlossomSHA256(t *testing.T) {
	valid := strings.Repeat("ab", 32)
	got, err := decodeBlossomSHA256(valid)
	require.NoError(t, err)
	require.Equal(t, valid, hex.EncodeToString(got[:]))

	// shorter than 64 hex chars must fail instead of silently zero-padding
	_, err = decodeBlossomSHA256("deadbeef")
	require.Error(t, err)

	// longer than 64 hex chars must fail instead of panicking on hex.Decode
	_, err = decodeBlossomSHA256(strings.Repeat("ab", 33))
	require.Error(t, err)

	// empty string must fail
	_, err = decodeBlossomSHA256("")
	require.Error(t, err)
}

func TestResolveNsiteOutputPath(t *testing.T) {
	outDir := t.TempDir()

	p, err := resolveNsiteOutputPath(outDir, "/index.html")
	require.NoError(t, err)
	require.Equal(t, filepath.Join(outDir, "index.html"), p)

	for _, bad := range []string{"", "/", ".", "/.", "/a/..", "/../escape", "/a/../../escape"} {
		_, err := resolveNsiteOutputPath(outDir, bad)
		require.Error(t, err, "expected error for path %q", bad)
	}
}

func TestIsValidBlossomServerURL(t *testing.T) {
	require.True(t, isValidBlossomServerURL("https://blossom.example"))
	require.True(t, isValidBlossomServerURL("http://127.0.0.1:8080"))
	require.True(t, isValidBlossomServerURL("blossom.example"))
	require.False(t, isValidBlossomServerURL(""))
	require.False(t, isValidBlossomServerURL("://bad"))
}

func TestNsiteUploadSymlinkDirAndBadServer(t *testing.T) {
	realDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(realDir, "index.html"), []byte("hello"), 0o644))

	linkParent := t.TempDir()
	linkDir := filepath.Join(linkParent, "site-link")
	require.NoError(t, os.Symlink(realDir, linkDir))

	// server 1 returns valid sha256; server 2 returns HTTP 200 with empty sha256
	srvGood := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sum := sha256.Sum256(body)
		w.Header().Set("Content-Type", "application/json")
		_ = stdjson.NewEncoder(w).Encode(map[string]any{
			"url":    "http://" + r.Host + "/" + hex.EncodeToString(sum[:]),
			"sha256": hex.EncodeToString(sum[:]),
			"size":   len(body),
			"type":   "text/html",
		})
	}))
	t.Cleanup(srvGood.Close)

	srvBadHash := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srvBadHash.Close)

	var published nostr.Event
	rl := khatru.NewRelay()
	rl.OnEvent = func(ctx context.Context, evt nostr.Event) (bool, string) {
		published = evt
		return false, ""
	}
	relaySrv := httptest.NewServer(rl)
	t.Cleanup(relaySrv.Close)
	wsURL := "ws" + strings.TrimPrefix(relaySrv.URL, "http")

	origSys := sys
	origLog := log
	t.Cleanup(func() {
		sys = origSys
		log = origLog
	})
	sys = sdk.NewSystem()
	log = func(msg string, args ...any) {}

	err := app.Run(t.Context(), []string{
		"nak", "nsite", "upload",
		"--sec", "01",
		"--root",
		"--yes",
		"-s", srvGood.URL,
		"-s", srvBadHash.URL,
		linkDir,
		wsURL,
	})
	require.NoError(t, err)
	require.Equal(t, nostr.Kind(15128), published.Kind)

	expectedSum := sha256.Sum256([]byte("hello"))
	foundPath := false
	for _, tag := range published.Tags {
		if len(tag) >= 3 && tag[0] == "path" && tag[1] == "/index.html" {
			require.Equal(t, hex.EncodeToString(expectedSum[:]), tag[2])
			foundPath = true
		}
	}
	require.True(t, foundPath)

	// invalid server URL must return an error instead of panicking
	err = app.Run(t.Context(), []string{
		"nak", "nsite", "upload",
		"--sec", "01",
		"--root",
		"--yes",
		"-s", "",
		linkDir,
		wsURL,
	})
	require.ErrorContains(t, err, "invalid blossom server URL")
}
