package main

import (
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
	"github.com/stretchr/testify/require"
)

func TestKeyCombineOffCurvePubKey(t *testing.T) {
	// ZeroPK (x = 0) is not on secp256k1; combining it must return an error instead of panicking.
	offCurveNpub := nip19.EncodeNpub(nostr.ZeroPK)
	validKey := "0279be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798"

	err := app.Run(t.Context(), []string{"nak", "key", "combine", offCurveNpub, validKey})
	require.ErrorContains(t, err, "error parsing key")
}
