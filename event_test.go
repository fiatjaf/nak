package main

import (
	"context"
	stdjson "encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/khatru"
	"fiatjaf.com/nostr/keyer"
	"fiatjaf.com/nostr/sdk"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

func TestEventStdinKindReset(t *testing.T) {
	origStdin := os.Stdin
	origStdout := stdout
	t.Cleanup(func() {
		os.Stdin = origStdin
		stdout = origStdout
	})

	r, w, err := os.Pipe()
	require.NoError(t, err)
	_, err = w.WriteString("{\"kind\":7,\"content\":\"+\"}\n{\"tags\":[[\"t\",\"kind\"]],\"content\":\"x\"}\n")
	require.NoError(t, err)
	require.NoError(t, w.Close())
	os.Stdin = r

	var outputs []string
	stdout = func(a ...any) {
		outputs = append(outputs, strings.TrimSpace(fmt.Sprint(a...)))
	}

	err = app.Run(t.Context(), []string{"nak", "event", "--ts", "1699485669", "--sec", "01"})
	require.NoError(t, err)
	require.Len(t, outputs, 2)

	var evt1, evt2 nostr.Event
	require.NoError(t, stdjson.Unmarshal([]byte(outputs[0]), &evt1))
	require.NoError(t, stdjson.Unmarshal([]byte(outputs[1]), &evt2))

	require.Equal(t, nostr.Kind(7), evt1.Kind)
	require.Equal(t, nostr.Kind(0), evt2.Kind)
}

func TestPublishFlowAuthAcrossMultipleRelays(t *testing.T) {
	newAuthRelay := func() (*httptest.Server, *int) {
		rl := khatru.NewRelay()
		received := 0
		rl.OnEvent = func(ctx context.Context, evt nostr.Event) (bool, string) {
			if _, ok := khatru.GetAuthed(ctx); !ok {
				return true, "auth-required: authenticate first"
			}
			received++
			return false, ""
		}
		srv := httptest.NewServer(rl)
		t.Cleanup(srv.Close)
		return srv, &received
	}

	srv1, got1 := newAuthRelay()
	srv2, got2 := newAuthRelay()

	origSys := sys
	origLog := log
	t.Cleanup(func() {
		sys = origSys
		log = origLog
	})
	sys = sdk.NewSystem()
	log = func(msg string, args ...any) {}

	ws1 := "ws" + strings.TrimPrefix(srv1.URL, "http")
	ws2 := "ws" + strings.TrimPrefix(srv2.URL, "http")

	r1, err := nostr.RelayConnect(t.Context(), ws1, nostr.RelayOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { r1.Close() })

	r2, err := nostr.RelayConnect(t.Context(), ws2, nostr.RelayOptions{})
	require.NoError(t, err)
	t.Cleanup(func() { r2.Close() })

	var sk nostr.SecretKey
	sk[31] = 1
	kr := keyer.NewPlainKeySigner(sk)

	evt := nostr.Event{Kind: 1, CreatedAt: nostr.Now(), Content: "hi"}
	require.NoError(t, kr.SignEvent(t.Context(), &evt))

	cmd := &cli.Command{
		Name: "test",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "auth"},
			&cli.BoolFlag{Name: "confirm"},
			&cli.BoolFlag{Name: "nevent"},
		},
		Action: func(ctx context.Context, c *cli.Command) error {
			return publishFlow(ctx, c, kr, evt, []*nostr.Relay{r1, r2})
		},
	}

	err = cmd.Run(t.Context(), []string{"test", "--auth"})
	require.NoError(t, err)
	require.Equal(t, 1, *got1)
	require.Equal(t, 1, *got2)
}
