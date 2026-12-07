package main

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
	"github.com/stretchr/testify/require"
)

func runWithStdin(t *testing.T, stdinData string, args ...string) string {
	t.Helper()

	origStdin := os.Stdin
	origStdout := stdout
	t.Cleanup(func() {
		os.Stdin = origStdin
		stdout = origStdout
	})

	r, w, err := os.Pipe()
	require.NoError(t, err)
	_, err = w.WriteString(stdinData)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	os.Stdin = r

	var out strings.Builder
	stdout = func(a ...any) {
		out.WriteString(fmt.Sprint(a...))
		out.WriteString("\n")
	}

	err = app.Run(t.Context(), args)
	require.NoError(t, err)
	return strings.TrimSpace(out.String())
}

func TestEncodeSubcommandsRawStdin(t *testing.T) {
	pkHex := "3bf0c63fcb93463407af97a5e5ee64fa883d107ef9e558472c4eb9aaaefa459d"
	idHex := "20a6606ed548fe7107533cf3416ce1aa5e957c315c2a40249e12bd9873dca7da"
	pk := nostr.MustPubKeyFromHex(pkHex)
	id := nostr.MustIDFromHex(idHex)

	t.Run("nprofile raw pubkey", func(t *testing.T) {
		got := runWithStdin(t, pkHex+"\n", "nak", "encode", "nprofile", "--outbox=0")
		require.Equal(t, nip19.EncodeNprofile(pk, nil), got)
	})

	t.Run("nevent raw id", func(t *testing.T) {
		got := runWithStdin(t, idHex+"\n", "nak", "encode", "nevent", "--outbox=0")
		require.Equal(t, nip19.EncodeNevent(id, nil, nostr.ZeroPK), got)
	})

	t.Run("nevent multiline json", func(t *testing.T) {
		input := "{\n  \"id\": \"" + idHex + "\",\n  \"relays\": [\"wss://relay.example\"]\n}\n"
		got := runWithStdin(t, input, "nak", "encode", "nevent", "--outbox=0")
		require.Equal(t, nip19.EncodeNevent(id, []string{"wss://relay.example"}, nostr.ZeroPK), got)
	})

	t.Run("naddr raw d identifier", func(t *testing.T) {
		got := runWithStdin(t, "my-article\n", "nak", "encode", "naddr", "-k", "30023", "-p", pkHex, "--outbox=0")
		require.Equal(t, nip19.EncodeNaddr(pk, 30023, "my-article", nil), got)
	})

	t.Run("naddr empty stdin with -d flag", func(t *testing.T) {
		got := runWithStdin(t, "", "nak", "encode", "naddr", "-k", "30023", "-p", pkHex, "-d", "flag-id", "--outbox=0")
		require.Equal(t, nip19.EncodeNaddr(pk, 30023, "flag-id", nil), got)
	})
}
