package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip0a"
	"fiatjaf.com/nostr/nip0a/dht"
	"github.com/urfave/cli/v3"
)

func newPakrrGatewayClient(gateways []string) (*nip0a.Client, error) {
	normalized := make([]string, 0, len(gateways))
	for _, gateway := range gateways {
		gateway = strings.TrimSpace(gateway)
		if gateway == "" {
			continue
		}
		if !strings.Contains(gateway, "://") {
			gateway = "https://" + gateway
		}
		gateway = strings.TrimRight(gateway, "/")
		if gateway == "" {
			continue
		}
		normalized = append(normalized, gateway)
	}
	if len(normalized) == 0 {
		return nil, fmt.Errorf("no pakrr gateway specified")
	}

	return nip0a.NewClient(nip0a.Config{
		Bootstrap: []string{},
		RelayURLs: normalized,
	})
}

type pakrrConnection struct {
	dht      *nip0a.Client
	gateway  *nip0a.Client
	dhtErr   error
	fallback bool
}

func newPakrrDHTClient(c *cli.Command) (*nip0a.Client, error) {
	bootstrap := append([]string(nil), dht.DefaultBootstrap...)
	for _, node := range c.StringSlice("node") {
		node = strings.TrimSpace(node)
		if node != "" {
			bootstrap = append(bootstrap, node)
		}
	}
	// disable gateway backends so this client uses only the DHT
	return nip0a.NewClient(nip0a.Config{
		Bootstrap: bootstrap,
		RelayURLs: []string{},
	})
}

func newPakrrConnection(c *cli.Command) (*pakrrConnection, error) {
	explicitGateways := c.StringSlice("gateway")
	useDefaultGateways := c.Bool("gateways")
	noGateways := c.Bool("no-gateways")

	if len(explicitGateways) > 0 && useDefaultGateways {
		return nil, fmt.Errorf("cannot use --gateway and --gateways together")
	}
	if noGateways && len(explicitGateways) > 0 {
		return nil, fmt.Errorf("cannot use --no-gateways and --gateway together")
	}
	if noGateways && useDefaultGateways {
		return nil, fmt.Errorf("cannot use --no-gateways and --gateways together")
	}

	if len(explicitGateways) > 0 {
		// use explicit gateways only, no DHT
		gateway, err := newPakrrGatewayClient(explicitGateways)
		if err != nil {
			return nil, err
		}
		return &pakrrConnection{gateway: gateway}, nil
	}

	if useDefaultGateways {
		// use default gateways only, no DHT
		gateway, err := newPakrrGatewayClient(nip0a.DefaultRelayURLs)
		if err != nil {
			return nil, err
		}
		return &pakrrConnection{gateway: gateway}, nil
	}

	if noGateways {
		// disable gateway backends so this client uses only the DHT
		dhtClient, dhtErr := newPakrrDHTClient(c)
		return &pakrrConnection{
			dht:    dhtClient,
			dhtErr: dhtErr,
		}, nil
	}

	// default: try the DHT first, then fall back to the public gateways
	gateway, err := newPakrrGatewayClient(nip0a.DefaultRelayURLs)
	if err != nil {
		return nil, err
	}
	dhtClient, dhtErr := newPakrrDHTClient(c)
	return &pakrrConnection{
		dht:      dhtClient,
		gateway:  gateway,
		dhtErr:   dhtErr,
		fallback: true,
	}, nil
}

func (p *pakrrConnection) Close() error {
	var errs []error
	if p.dht != nil {
		if err := p.dht.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if p.gateway != nil {
		if err := p.gateway.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (p *pakrrConnection) dhtFailed(err error) {
	if !p.fallback {
		return
	}
	if errors.Is(err, nip0a.ErrNotFound) {
		log("pakrr: not found on the DHT; trying gateways\n")
	} else {
		log("pakrr: DHT failed (%v); trying gateways\n", err)
	}
}

var pakrrCmd = &cli.Command{
	Name:                      "pakrr",
	Usage:                     "read or publish NIP-0A write relays via pakrr",
	Description:               "Reads or publishes NIP-0A write-relay records (`_write.<npub>` TXT records) using Pakrr packets. Uses the DHT by default, falling back to the public Pakrr gateways if the DHT fails.",
	Suggest:                   true,
	UseShortOptionHandling:    true,
	DisableSliceFlagSeparator: true,
	Flags: []cli.Flag{
		&cli.StringSliceFlag{
			Name:    "gateway",
			Aliases: []string{"g"},
			Usage:   "pakrr gateway URL to use exclusively (repeatable; skips the DHT)",
		},
		&cli.BoolFlag{
			Name:  "gateways",
			Usage: "use the default public pakrr gateways and skip the DHT",
		},
		&cli.BoolFlag{
			Name:  "no-gateways",
			Usage: "use the DHT only and never fall back to gateways",
		},
		&cli.StringSliceFlag{
			Name:    "node",
			Aliases: []string{"n"},
			Usage:   "additional DHT bootstrap node host:port (repeatable; added to the default seed nodes)",
		},
	},
	Commands: []*cli.Command{
		{
			Name:                      "resolve",
			Usage:                     "read the write relays for a public key",
			Description:               "Resolves the public key's pakrr packet and prints its NIP-0A write relay URLs.",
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

				conn, err := newPakrrConnection(c)
				if err != nil {
					return err
				}
				defer conn.Close()

				var relays []string
				if conn.dht == nil {
					if conn.fallback && conn.dhtErr != nil {
						conn.dhtFailed(conn.dhtErr)
					}
					if conn.gateway != nil {
						relays, err = conn.gateway.ResolveWriteRelays(ctx, pk)
					} else if conn.dhtErr != nil {
						err = conn.dhtErr
					} else {
						err = fmt.Errorf("no pakrr backend available")
					}
				} else {
					relays, err = conn.dht.ResolveWriteRelays(ctx, pk)
					if err != nil {
						conn.dhtFailed(err)
						if conn.gateway != nil {
							relays, err = conn.gateway.ResolveWriteRelays(ctx, pk)
						} else {
							relays = nil
						}
					}
				}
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
			Usage:                     "announce write relays for the signer's public key",
			Description:               "Publishes NIP-0A write-relay records (`_write.<npub>` TXT records) for the signer's public key.",
			ArgsUsage:                 "[relay-url...]",
			DisableSliceFlagSeparator: true,
			Action: func(ctx context.Context, c *cli.Command) error {
				if !c.IsSet("sec") && !c.Bool("prompt-sec") && !c.Bool("nip07") {
					return fmt.Errorf("a signer is required to publish: pass --sec (or set NOSTR_SECRET_KEY)")
				}

				kr, _, err := gatherKeyerFromArguments(ctx, c)
				if err != nil {
					return err
				}

				var relays []string
				for relay := range getStdinLinesOrArguments(c.Args()) {
					relays = append(relays, relay)
				}
				if err := normalizeAndValidateRelayURLs(relays); err != nil {
					return err
				}
				if len(relays) == 0 {
					pubkey, err := kr.GetPublicKey(ctx)
					if err != nil {
						return fmt.Errorf("failed to get public key: %w", err)
					}
					discoveryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
					relays = sys.FetchWriteRelays(discoveryCtx, pubkey)
					cancel()
					if len(relays) == 0 {
						return fmt.Errorf("no write relays found for %s", pubkey.Hex())
					}
				}

				conn, err := newPakrrConnection(c)
				if err != nil {
					return err
				}
				defer conn.Close()

				if conn.dht != nil {
					err = conn.dht.PublishWriteRelays(ctx, kr, relays)
					if err != nil {
						conn.dhtFailed(err)
						if conn.gateway != nil {
							err = conn.gateway.PublishWriteRelays(ctx, kr, relays)
						}
					}
				} else {
					if conn.fallback && conn.dhtErr != nil {
						conn.dhtFailed(conn.dhtErr)
					}
					if conn.gateway != nil {
						err = conn.gateway.PublishWriteRelays(ctx, kr, relays)
					} else if conn.dhtErr != nil {
						err = conn.dhtErr
					} else {
						err = fmt.Errorf("no pakrr backend available")
					}
				}
				if err != nil {
					return err
				}

				log("published %d write relay(s)\n", len(relays))
				return nil
			},
		},
	},
}
