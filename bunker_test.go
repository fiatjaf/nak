package main

import (
	"bytes"
	"testing"

	"fiatjaf.com/nostr"
	"github.com/stretchr/testify/require"
)

func TestBunkerAuthHandlerUsesResolvedSecretKey(t *testing.T) {
	var sec nostr.SecretKey
	sec[31] = 7
	expectedPK := sec.Public()

	var buf bytes.Buffer
	term := newBunkerTerminal(&buf, func(string, ...any) {}, 0)

	// without --auth, rejects without signing
	denied := newBunkerAuthHandler(sec, false, term)
	authEvt := nostr.Event{
		Kind: 22242,
		Tags: nostr.Tags{{"relay", "wss://relay.example"}, {"challenge", "abc"}},
	}
	err := denied(t.Context(), &authEvt)
	require.ErrorContains(t, err, "--auth flag not given")
	require.Equal(t, nostr.ZeroPK, authEvt.PubKey)

	// with --auth, signs using sec directly
	allowed := newBunkerAuthHandler(sec, true, term)
	err = allowed(t.Context(), &authEvt)
	require.NoError(t, err)
	require.Equal(t, expectedPK, authEvt.PubKey)
	require.True(t, authEvt.VerifySignature())
}
