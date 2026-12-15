package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"fiatjaf.com/nostr"
	"github.com/urfave/cli/v3"
)

var encrypt = &cli.Command{
	Name:                      "encrypt",
	Usage:                     "encrypts a string with nip44 (or nip04 if specified using a flag) and returns the resulting ciphertext as base64",
	ArgsUsage:                 "[plaintext string, or read from stdin]",
	DisableSliceFlagSeparator: true,
	Flags: []cli.Flag{
		&PubKeyFlag{
			Name:     "recipient-pubkey",
			Aliases:  []string{"p", "tgt", "target", "pubkey", "to"},
			Required: true,
		},
		&cli.BoolFlag{
			Name:  "nip04",
			Usage: "use nip04 encryption instead of nip44",
		},
	},
	Action: func(ctx context.Context, c *cli.Command) error {
		target := getPubKey(c, "recipient-pubkey")

		plaintext, err := getArgumentOrStdin(c)
		if err != nil {
			return err
		}
		plaintext = strings.TrimSuffix(plaintext, "\n")

		if c.Bool("nip04") {
			kr, err := gatherNip04KeyerFromArguments(ctx, c)
			if err != nil {
				return err
			}

			ciphertext, err := kr.Nip04Encrypt(ctx, plaintext, target)
			if err != nil {
				return fmt.Errorf("failed to encrypt as nip04: %w", err)
			}
			stdout(ciphertext)
		} else {
			kr, _, err := gatherKeyerFromArguments(ctx, c)
			if err != nil {
				return err
			}

			res, err := kr.Encrypt(ctx, plaintext, target)
			if err != nil {
				return fmt.Errorf("failed to encrypt: %w", err)
			}
			stdout(res)
		}

		return nil
	},
}

var decrypt = &cli.Command{
	Name:                      "decrypt",
	Usage:                     "decrypts a base64 nip44 ciphertext (or nip04 if specified using a flag) and returns the resulting plaintext",
	ArgsUsage:                 "[ciphertext base64, or read from stdin]",
	DisableSliceFlagSeparator: true,
	Flags: []cli.Flag{
		&PubKeyFlag{
			Name:     "sender-pubkey",
			Aliases:  []string{"p", "src", "source", "pubkey", "from"},
			Required: true,
		},
		&cli.BoolFlag{
			Name:  "nip04",
			Usage: "use nip04 encryption instead of nip44",
		},
	},
	Action: func(ctx context.Context, c *cli.Command) error {
		source := getPubKey(c, "sender-pubkey")

		ciphertext, err := getArgumentOrStdin(c)
		if err != nil {
			return err
		}
		ciphertext = strings.TrimSpace(ciphertext)

		if c.Bool("nip04") {
			kr, err := gatherNip04KeyerFromArguments(ctx, c)
			if err != nil {
				return err
			}

			plaintext, err := kr.Nip04Decrypt(ctx, ciphertext, source)
			if err != nil {
				return fmt.Errorf("failed to decrypt as nip04: %w", err)
			}
			stdout(plaintext)
		} else {
			kr, _, err := gatherKeyerFromArguments(ctx, c)
			if err != nil {
				return err
			}

			res, err := kr.Decrypt(ctx, ciphertext, source)
			if err != nil {
				return fmt.Errorf("failed to decrypt: %w", err)
			}
			stdout(res)
		}

		return nil
	},
}

func getArgumentOrStdin(c *cli.Command) (string, error) {
	if c.Args().Len() > 0 {
		return c.Args().First(), nil
	}
	if isPiped() {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", fmt.Errorf("failed to read from stdin: %w", err)
		}
		return string(data), nil
	}
	return "", fmt.Errorf("no input given. pipe it or pass it as an argument.")
}

type nip04Keyer interface {
	Nip04Encrypt(ctx context.Context, plaintext string, recipient nostr.PubKey) (string, error)
	Nip04Decrypt(ctx context.Context, ciphertext string, sender nostr.PubKey) (string, error)
}

func gatherNip04KeyerFromArguments(ctx context.Context, c *cli.Command) (nip04Keyer, error) {
	kr, _, err := gatherKeyerFromArguments(ctx, c)
	if err != nil {
		return nil, err
	}
	n04, ok := kr.(nip04Keyer)
	if !ok {
		return nil, fmt.Errorf("signer doesn't support nip04")
	}
	return n04, nil
}
