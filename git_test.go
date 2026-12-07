package main

import (
	"os/exec"
	"strings"
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
	"github.com/stretchr/testify/require"
)

func TestNip34ConfigToRepositorySkipsInvalidGraspServers(t *testing.T) {
	cfg := Nip34Config{
		Identifier:   "repo",
		Owner:        "79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798",
		GraspServers: []string{"", "://bad", "gitnostr.com"},
	}

	repo := cfg.ToRepository()
	require.Equal(t, []string{"wss://gitnostr.com"}, repo.Relays)
	require.Len(t, repo.Clone, 1)
}

func TestGitSetupRemotesNormalizedRelaysAndBadURL(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("git", "init")
	cmd.Dir = dir
	require.NoError(t, cmd.Run())

	pk := nostr.MustPubKeyFromHex("79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798")
	repo := nip34.Repository{
		ID:     "demo",
		Relays: []string{"wss://gitnostr.com/", "", "://bad"},
		Event:  nostr.Event{PubKey: pk},
	}

	origLogVerbose := logverbose
	t.Cleanup(func() { logverbose = origLogVerbose })

	var verboseLogs []string
	logverbose = func(msg string, args ...any) {
		verboseLogs = append(verboseLogs, msg)
	}

	// first call creates the remote
	gitSetupRemotes(t.Context(), dir, repo)

	out, err := exec.Command("git", "-C", dir, "remote").Output()
	require.NoError(t, err)
	require.Equal(t, "nip34/grasp/gitnostr.com", strings.TrimSpace(string(out)))

	// second call with the same trailing-slash relay must NOT delete and recreate the remote
	verboseLogs = nil
	gitSetupRemotes(t.Context(), dir, repo)
	for _, msg := range verboseLogs {
		require.NotContains(t, msg, "deleting remote")
		require.NotContains(t, msg, "adding new remote")
	}
}
