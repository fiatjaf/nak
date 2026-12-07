package main

import (
	"context"
	"iter"
	"net/http/httptest"
	"strings"
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/khatru"
	"fiatjaf.com/nostr/keyer"
	"fiatjaf.com/nostr/sdk"
	"github.com/stretchr/testify/require"
)

func TestCheckRelayLivekitMetadataSupportInvalidURL(t *testing.T) {
	for _, bad := range []string{"", "://bad"} {
		err := checkRelayLivekitMetadataSupport(t.Context(), bad)
		require.ErrorContains(t, err, "invalid relay URL")
	}
}

func TestGroupEditMetadataPreservesBanner(t *testing.T) {
	var sk nostr.SecretKey
	sk[31] = 1
	kr := keyer.NewPlainKeySigner(sk)

	metaEvt := nostr.Event{
		Kind:      39000,
		CreatedAt: nostr.Now(),
		Tags: nostr.Tags{
			{"d", "mygroup"},
			{"name", "Original"},
			{"picture", "https://example.com/pic.png"},
			{"banner", "https://example.com/banner.png"},
			{"about", "old about"},
		},
	}
	require.NoError(t, kr.SignEvent(t.Context(), &metaEvt))

	var published []nostr.Event
	rl := khatru.NewRelay()
	rl.QueryStored = func(ctx context.Context, filter nostr.Filter) iter.Seq[nostr.Event] {
		return func(yield func(nostr.Event) bool) {
			if filter.Matches(metaEvt) {
				yield(metaEvt)
			}
		}
	}
	rl.OnEvent = func(ctx context.Context, evt nostr.Event) (bool, string) {
		published = append(published, evt)
		return false, ""
	}
	srv := httptest.NewServer(rl)
	t.Cleanup(srv.Close)

	origSys := sys
	origLog := log
	t.Cleanup(func() {
		sys = origSys
		log = origLog
	})
	sys = sdk.NewSystem()
	log = func(msg string, args ...any) {}

	host := strings.TrimPrefix(srv.URL, "http://")
	err := app.Run(t.Context(), []string{
		"nak", "group", "edit-metadata",
		"--sec", "01",
		"--about", "new about",
		host + "'mygroup",
	})
	require.NoError(t, err)
	require.Len(t, published, 1)
	require.Equal(t, nostr.Kind(9002), published[0].Kind)

	banner := published[0].Tags.Find("banner")
	require.NotNil(t, banner)
	require.Equal(t, "https://example.com/banner.png", banner[1])
}
