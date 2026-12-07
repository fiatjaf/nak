package main

import (
	"bytes"
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/sdk"
	"github.com/stretchr/testify/require"
)

func TestPrintThreadMetadataPreservesPercent(t *testing.T) {
	origSys := sys
	t.Cleanup(func() { sys = origSys })
	sys = sdk.NewSystem()

	evt := nostr.RelayEvent{
		Event: nostr.Event{
			ID:        nostr.MustIDFromHex("1111111111111111111111111111111111111111111111111111111111111111"),
			PubKey:    nostr.MustPubKeyFromHex("79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798"),
			Kind:      1621,
			CreatedAt: 1700000000,
			Tags: nostr.Tags{
				{"subject", "100% bitcoin %s fix"},
			},
		},
	}

	var buf bytes.Buffer
	printThreadMetadata(t.Context(), &buf, evt, "", true)
	out := buf.String()
	require.Contains(t, out, "100% bitcoin %s fix")
	require.NotContains(t, out, "%!")
}
