package main

import (
	"context"
	"fmt"
	"strings"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip0a"
	"github.com/urfave/cli/v3"
)

func normalizePakrrGateway(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	return strings.TrimRight(raw, "/")
}

func newPakrrClient(c *cli.Command) (*nip0a.Client, error) {
	gateways := c.StringSlice("gateway")
	if len(gateways) == 0 {
		gateways = nip0a.DefaultRelayURLs
	}

	normalized := make([]string, 0, len(gateways))
	for _, gateway := range gateways {
		gateway = normalizePakrrGateway(gateway)
		if gateway == "" {
			continue
		}
		normalized = append(normalized, gateway)
	}
	if len(normalized) == 0 {
		return nil, fmt.Errorf("no pakrr gateway specified")
	}

	// The pakrr command works through gateways only; an explicit empty
	// bootstrap list disables the default DHT backend.
	return nip0a.NewClient(nip0a.Config{
		Bootstrap: []string{},
		RelayURLs: normalized,
	})
}

var pakrrCmd = &cli.Command{
	Name:                      "pakrr",
	Usage:                     "read or publish NIP-0A write relays via pakrr gateways",
	Description:               "Reads or publishes NIP-0A write-relay records (`_write.<npub>` TXT records) using Pakrr packets through the public Pakrr gateways.",
	Suggest:                   true,
	UseShortOptionHandling:    true,
	DisableSliceFlagSeparator: true,
	Flags: []cli.Flag{
		&cli.StringSliceFlag{
			Name:    "gateway",
			Aliases: []string{"g", "gateways"},
			Usage:   "pakrr gateway URL to use (repeatable; defaults to the public pakrr gateways)",
		},
		&cli.StringSliceFlag{
			Name:    "relay",
			Aliases: []string{"r"},
			Usage:   "write relay URL to publish (can be repeated)",
		},
	},
	Commands: []*cli.Command{
		{
			Name:                      "resolve",
			Aliases:                   []string{"get"},
			Usage:                     "read the write relays for a public key",
			Description:               "Resolves the public key's pakrr packet and prints its NIP-0A write relay URLs, one per line.",
			ArgsUsage:                 "[pubkey]",
			DisableSliceFlagSeparator: true,
			Action: func(ctx context.Context, c *cli.Command) error {
				var pk nostr.PubKey
				if input := c.Args().First(); input != "" {
					var err error
					pk, err = parsePubKeyForCommand(ctx, c, input)
					if err != nil {
						return fmt.Errorf("invalid public key %q: %w", input, err)
					}
				} else {
					kr, _, err := gatherKeyerFromArguments(ctx, c)
					if err != nil {
						return err
					}
					pk, err = kr.GetPublicKey(ctx)
					if err != nil {
						return fmt.Errorf("failed to get public key: %w", err)
					}
				}

				client, err := newPakrrClient(c)
				if err != nil {
					return err
				}
				defer client.Close()

				relays, err := client.ResolveWriteRelays(ctx, pk)
				if err != nil {
					return err
				}
				for _, relay := range relays {
					stdout(relay)
				}
				return nil
			},
		},
		{
			Name:                      "publish",
			Aliases:                   []string{"put"},
			Usage:                     "publish write relays for the signer's public key",
			Description:               "Publishes NIP-0A write-relay records (`_write.<npub>` TXT records) for the signer's public key.",
			DisableSliceFlagSeparator: true,
			Action: func(ctx context.Context, c *cli.Command) error {
				kr, _, err := gatherKeyerFromArguments(ctx, c)
				if err != nil {
					return err
				}

				relays := c.StringSlice("relay")
				if len(relays) == 0 {
					pubkey, err := kr.GetPublicKey(ctx)
					if err != nil {
						return fmt.Errorf("failed to get public key: %w", err)
					}
					relays = sys.FetchWriteRelays(ctx, pubkey)
					if len(relays) == 0 {
						return fmt.Errorf("no write relays found for %s", pubkey.Hex())
					}
				}

				client, err := newPakrrClient(c)
				if err != nil {
					return err
				}
				defer client.Close()

				if err := client.PublishWriteRelays(ctx, kr, relays); err != nil {
					return err
				}
				log("published %d write relay(s)\n", len(relays))
				return nil
			},
		},
	},
}
