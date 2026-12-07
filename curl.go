package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/sdk"
	"github.com/urfave/cli/v3"
	"golang.org/x/exp/slices"
)

var curlFlags []string

var curl = &cli.Command{
	Name:                      "curl",
	Usage:                     "calls curl but with a nip98 header",
	Description:               "accepts all flags and arguments exactly as they would be passed to curl.",
	DisableSliceFlagSeparator: true,
	// this command is always run standalone (see realCurl()), never under the root
	// command, so it needs its own copy of the key flags
	Flags: defaultKeyFlags,
	Action: func(ctx context.Context, c *cli.Command) error {
		kr, _, err := gatherKeyerFromArguments(ctx, c)
		if err != nil {
			return err
		}

		// cowboy parsing of curl flags to get the data we need for nip98
		if len(curlFlags) < 2 {
			args := c.Args().Slice()
			curlFlags = make([]string, 2, len(args)+2)
			curlFlags = append(curlFlags, args...)
		}

		url, method := parseCurlArgs(curlFlags[2:])

		if url == "" {
			return fmt.Errorf("can't create nip98 event: target url is empty")
		}

		// make and sign event
		evt := nostr.Event{
			Kind:      27235,
			CreatedAt: nostr.Now(),
			Tags: nostr.Tags{
				{"u", url},
				{"method", method},
			},
		}
		if err := kr.SignEvent(ctx, &evt); err != nil {
			return err
		}

		// the first 2 indexes of curlFlags were reserved for this
		curlFlags[0] = "-H"
		curlFlags[1] = fmt.Sprintf("Authorization: Nostr %s", base64.StdEncoding.EncodeToString([]byte(evt.String())))

		// call curl
		cmd := exec.Command("curl", curlFlags...)
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		if err := cmd.Run(); err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				os.Exit(exitErr.ExitCode())
			}
			return fmt.Errorf("failed to run curl: %w", err)
		}
		return nil
	},
}

func parseCurlArgs(args []string) (url, method string) {
	var presumedMethod string

	curlBodyBuildingFlags := []string{
		"-d",
		"--data",
		"--data-binary",
		"--data-ascii",
		"--data-raw",
		"--data-urlencode",
		"-F",
		"--form",
		"--form-string",
		"--form-escape",
	}

	normalizeMethod := func(m string) string {
		m, _ = strings.CutPrefix(m, `"`)
		m, _ = strings.CutSuffix(m, `"`)
		return strings.ToUpper(m)
	}

	nextIsMethod := false
	for _, f := range args {
		if nextIsMethod {
			method = normalizeMethod(f)
			nextIsMethod = false
			continue
		}
		if strings.HasPrefix(f, "https://") || strings.HasPrefix(f, "http://") {
			url = f
		} else if f == "--request" || f == "-X" {
			nextIsMethod = true
		} else if m, ok := strings.CutPrefix(f, "--request="); ok {
			method = normalizeMethod(m)
		} else if strings.HasPrefix(f, "-X") && len(f) > 2 {
			method = normalizeMethod(f[2:])
		} else if f == "--upload-file" || strings.HasPrefix(f, "--upload-file=") || f == "-T" || strings.HasPrefix(f, "-T") {
			presumedMethod = "PUT"
		} else if slices.Contains(curlBodyBuildingFlags, f) ||
			slices.ContainsFunc(curlBodyBuildingFlags, func(s string) bool {
				return strings.HasPrefix(f, s)
			}) {
			presumedMethod = "POST"
		}
	}

	if method == "" {
		if presumedMethod != "" {
			method = presumedMethod
		} else {
			method = "GET"
		}
	}

	return url, method
}

func splitCurlArgs(args []string) (keyFlags, passthrough []string) {
	keyFlags = make([]string, 0, 5)
	passthrough = make([]string, 0, len(args))

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "-h" || arg == "--help" {
			keyFlags = append(keyFlags, arg)
			continue
		}

		if strings.HasPrefix(arg, "-") {
			bareArg := strings.TrimPrefix(arg, "-")
			bareArg = strings.TrimPrefix(bareArg, "-")
			flagName, _, hasEq := strings.Cut(bareArg, "=")

			var matched cli.Flag
			for _, f := range defaultKeyFlags {
				if slices.Contains(f.Names(), flagName) {
					matched = f
					break
				}
			}
			if matched != nil {
				keyFlags = append(keyFlags, arg)
				_, isBool := matched.(*cli.BoolFlag)
				if !isBool && !hasEq && i+1 < len(args) {
					i++
					keyFlags = append(keyFlags, args[i])
				}
				continue
			}
		}

		passthrough = append(passthrough, arg)
	}

	return keyFlags, passthrough
}

func realCurl() error {
	keyFlags, passthrough := splitCurlArgs(os.Args[2:])
	curlFlags = make([]string, 2, len(passthrough)+2)
	curlFlags = append(curlFlags, passthrough...)

	// the root command's Before() doesn't run here, but bunker signers need the pool
	if sys == nil {
		sys = sdk.NewSystem()
	}

	// Run treats the first element as the program name, so prepend one
	return curl.Run(context.Background(), append([]string{"nak curl"}, keyFlags...))
}
