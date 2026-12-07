package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/khatru"
	"fiatjaf.com/nostr/nip19"
	"fiatjaf.com/nostr/sdk"
	"github.com/stretchr/testify/require"
)

func TestPublishReplyTargetNotFound(t *testing.T) {
	rl := khatru.NewRelay()
	srv := httptest.NewServer(rl)
	t.Cleanup(srv.Close)

	origSys := sys
	origLog := log
	t.Cleanup(func() {
		sys = origSys
		log = origLog
	})
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	sys = sdk.NewSystem()
	sys.FallbackRelays = sdk.NewRelayStream(wsURL)
	log = func(msg string, args ...any) {}

	missingID := nostr.MustIDFromHex("0000000000000000000000000000000000000000000000000000000000000001")
	nevent := nip19.EncodeNevent(missingID, []string{wsURL}, nostr.ZeroPK)

	err := publish.Run(context.Background(), []string{"publish", "--reply", nevent, "hello"})
	require.ErrorContains(t, err, "reply target event not found")
}

func TestBuildNIP10ReplyTagsIgnoresMention(t *testing.T) {
	targetID := nostr.MustIDFromHex("1111111111111111111111111111111111111111111111111111111111111111")
	quotedID := "2222222222222222222222222222222222222222222222222222222222222222"
	authorPK := nostr.MustPubKeyFromHex("79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798")

	replyEvent := &nostr.Event{
		ID:     targetID,
		PubKey: authorPK,
		Kind:   1,
		Tags: nostr.Tags{
			{"e", quotedID, "wss://relay.example", "mention"},
		},
	}

	var evt nostr.Event
	buildNIP10ReplyTags(&evt, replyEvent)

	require.Equal(t, nostr.Tags{
		{"e", targetID.Hex(), "", "root"},
		{"p", authorPK.Hex()},
	}, evt.Tags)
}
