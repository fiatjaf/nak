package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unsafe"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/keyer"
	"fiatjaf.com/nostr/nipb7/blossom"
	"github.com/urfave/cli/v3"
)

var blossomCmd = &cli.Command{
	Name:                      "blossom",
	Suggest:                   true,
	UseShortOptionHandling:    true,
	Usage:                     "an army knife for blossom things",
	DisableSliceFlagSeparator: true,
	Flags: combineFlags([][]cli.Flag{},
		&cli.StringSliceFlag{
			Name:    "server",
			Aliases: []string{"s"},
			Usage:   "the hostname of the target mediaserver",
		},
	),
	Commands: []*cli.Command{
		{
			Name:                      "list",
			Usage:                     "lists blobs from a pubkey",
			Description:               `takes one pubkey passed as an argument or derives one from the --sec supplied. if that is given then it will also pre-authorize the list, which some servers may require.`,
			DisableSliceFlagSeparator: true,
			ArgsUsage:                 "[pubkey]",
			Action: func(ctx context.Context, c *cli.Command) error {
				var client *blossom.Client
				pubkey := c.Args().First()
				if pubkey != "" {
					pk, err := parsePubKeyForCommand(ctx, c, pubkey)
					if err != nil {
						return fmt.Errorf("invalid public key '%s': %w", pubkey, err)
					}
					servers := c.StringSlice("server")
					if len(servers) == 0 {
						return fmt.Errorf("no server specified")
					}
					if err := validateBlossomServerURL(servers[0]); err != nil {
						return err
					}
					client = blossom.NewClient(servers[0], keyer.NewReadOnlySigner(pk))
				} else {
					var err error
					client, err = getBlossomClient(ctx, c)
					if err != nil {
						return err
					}
				}

				bds, err := client.List(ctx)
				if err != nil {
					return err
				}

				for _, bd := range bds {
					stdout(bd)
				}

				return nil
			},
		},
		{
			Name:                      "upload",
			Usage:                     "uploads a file to a specific mediaserver.",
			Description:               `takes any number of local file paths and uploads them to a mediaserver, printing the resulting blob descriptions when successful.`,
			DisableSliceFlagSeparator: true,
			ArgsUsage:                 "[files...]",
			Flags: []cli.Flag{
				&cli.BoolFlag{
					Name:  "auto",
					Usage: "upload to the current user's advertised blossom servers",
				},
			},
			Action: func(ctx context.Context, c *cli.Command) error {
				keyer, _, err := gatherKeyerFromArguments(ctx, c)
				if err != nil {
					return err
				}

				servers := c.StringSlice("server")
				for _, s := range servers {
					if err := validateBlossomServerURL(s); err != nil {
						return err
					}
				}
				if c.Bool("auto") {
					pubkey, err := keyer.GetPublicKey(ctx)
					if err != nil {
						return fmt.Errorf("failed to get public key: %w", err)
					}
					advertised := sys.FetchBlossomServerList(ctx, pubkey)
					for _, server := range advertised.Items {
						if validateBlossomServerURL(server.Value()) != nil {
							continue
						}
						// skip servers already given with --server, compared the way the client normalizes them
						if !slices.ContainsFunc(servers, func(s string) bool {
							return nostr.NormalizeURL(s) == nostr.NormalizeURL(server.Value())
						}) {
							servers = append(servers, server.Value())
						}
					}
				}

				if len(servers) == 0 {
					return fmt.Errorf("no server specified and no blossom servers advertised")
				}

				// one client for all servers, so each blob is authorized with a single signature
				mc := blossom.NewMultiClient(servers, keyer)

				printResults := func(what string, results []blossom.MultiResult) {
					for _, res := range results {
						if res.Err != nil {
							ctx = lineProcessingError(ctx, "failed to upload %s to '%s': %s", what, res.Server, res.Err)
							continue
						}

						j, _ := json.Marshal(res.Blob)
						stdout(string(j))
					}
				}

				if isPiped() {
					// get file from stdin
					if c.Args().Len() > 0 {
						return fmt.Errorf("do not pass arguments when piping from stdin")
					}

					data, err := io.ReadAll(os.Stdin)
					if err != nil {
						return fmt.Errorf("failed to read stdin: %w", err)
					}
					results, err := mc.UploadBlob(ctx, bytes.NewReader(data), "")
					if err != nil && results == nil {
						return err
					}
					printResults("stdin", results)
				} else {
					// get filenames from arguments
					fpaths := c.Args().Slice()
					for i, results := range mc.UploadFilePaths(ctx, fpaths) {
						printResults("'"+fpaths[i]+"'", results)
					}
				}

				exitIfLineProcessingError(ctx)

				return nil
			},
		},
		{
			Name:                      "download",
			Usage:                     "downloads files from mediaservers",
			Description:               `takes any number of sha256 hashes as hex, downloads them and prints them to stdout (unless --output is specified).`,
			DisableSliceFlagSeparator: true,
			ArgsUsage:                 "[sha256...]",
			Flags: []cli.Flag{
				&cli.StringSliceFlag{
					Name:    "output",
					Aliases: []string{"o"},
					Usage:   "file name to save downloaded file to, can be passed multiple times when downloading multiple hashes",
				},
			},
			Action: func(ctx context.Context, c *cli.Command) error {
				client, err := getBlossomClient(ctx, c)
				if err != nil {
					return err
				}

				outputs := c.StringSlice("output")

				hasError := false
				var hash [32]byte
				for i, hhash := range c.Args().Slice() {
					if len(hhash) != 64 {
						log("invalid blob hash '%s'\n", hhash)
						hasError = true
						continue
					}
					if _, err := hex.Decode(hash[:], unsafe.Slice(unsafe.StringData(hhash), 64)); err != nil {
						log("invalid blob hash '%s': %s\n", hhash, err)
						hasError = true
						continue
					}

					if len(outputs)-1 >= i && outputs[i] != "--" {
						// save to this file
						err := client.DownloadToFile(ctx, hash, outputs[i])
						if err != nil {
							log("download failed for '%s': %s\n", hhash, err)
							hasError = true
						}
					} else {
						// if output wasn't specified, print to stdout
						data, err := client.Download(ctx, hash)
						if err != nil {
							fmt.Fprintf(os.Stderr, "%s\n", err)
							hasError = true
							continue
						}
						os.Stdout.Write(data)
					}
				}

				if hasError {
					os.Exit(2)
				}
				return nil
			},
		},
		{
			Name:    "del",
			Aliases: []string{"delete"},
			Usage:   "deletes a file from a mediaserver",
			Description: `takes any number of sha256 hashes, signs authorizations and deletes them from the current mediaserver.

if any of the files are not deleted command will fail, otherwise it will succeed. it will also print error messages to stderr and the hashes it successfully deletes to stdout.`,
			DisableSliceFlagSeparator: true,
			ArgsUsage:                 "[sha256...]",
			Action: func(ctx context.Context, c *cli.Command) error {
				client, err := getBlossomClient(ctx, c)
				if err != nil {
					return err
				}

				hasError := false
				for _, hash := range c.Args().Slice() {
					err := client.Delete(ctx, hash)
					if err != nil {
						fmt.Fprintf(os.Stderr, "%s\n", err)
						hasError = true
						continue
					}

					stdout(hash)
				}

				if hasError {
					os.Exit(3)
				}
				return nil
			},
		},
		{
			Name:  "check",
			Usage: "asks the mediaserver if it has the specified hashes.",
			Description: `uses the HEAD request to succintly check if the server has the specified sha256 hash.

if any of the files are not found the command will fail, otherwise it will succeed. it will also print error messages to stderr and the hashes it finds to stdout.`,
			DisableSliceFlagSeparator: true,
			ArgsUsage:                 "[sha256...]",
			Action: func(ctx context.Context, c *cli.Command) error {
				client, err := getBlossomClient(ctx, c)
				if err != nil {
					return err
				}

				hasError := false
				for _, hash := range c.Args().Slice() {
					// a sha256 is 64 hex characters, anything after that is an extension
					if len(hash) > 64 {
						hash = hash[0:64]
					}

					err := client.Check(ctx, hash)
					if err != nil {
						hasError = true
						fmt.Fprintf(os.Stderr, "%s\n", err)
						continue
					}

					stdout(hash)
				}

				if hasError {
					os.Exit(2)
				}
				return nil
			},
		},
		{
			Name:  "mirror",
			Usage: "mirrors a from a server to another",
			Description: `examples:
  mirroring a single blob:
    nak blossom mirror https://nostr.download/5672be22e6da91c12b929a0f46b9e74de8b5366b9b19a645ff949c24052f9ad4 -s blossom.band

  mirroring all blobs from a certain pubkey from one server to the other:
    nak blossom list 78ce6faa72264387284e647ba6938995735ec8c7d5c5a65737e55130f026307d -s nostr.download | nak blossom mirror -s blossom.band`,
			DisableSliceFlagSeparator: true,
			Action: func(ctx context.Context, c *cli.Command) error {
				client, err := getBlossomClient(ctx, c)
				if err != nil {
					return err
				}

				if input := c.Args().First(); input != "" {
					blobURL := input
					var bd blossom.BlobDescriptor
					if err := json.Unmarshal([]byte(input), &bd); err == nil {
						blobURL = bd.URL
					}
					mirrored, err := client.MirrorBlob(ctx, blobURL)
					if err != nil {
						return err
					}
					out, _ := json.Marshal(mirrored)
					stdout(string(out))
					return nil
				}

				for input := range getJsonsOrBlank(false) {
					if input == "{}" {
						continue
					}

					// decode each line into a fresh descriptor, otherwise fields missing from
					// this line would be taken from the previous one
					var bd blossom.BlobDescriptor
					if err := json.Unmarshal([]byte(input), &bd); err != nil || bd.URL == "" {
						ctx = lineProcessingError(ctx, "no blob url in '%s'", input)
						continue
					}
					blobURL := bd.URL
					mirrored, err := client.MirrorBlob(ctx, blobURL)
					if err != nil {
						ctx = lineProcessingError(ctx, "failed to mirror '%s': %s", blobURL, err)
						continue
					}
					out, _ := json.Marshal(mirrored)
					stdout(string(out))
				}

				exitIfLineProcessingError(ctx)
				return nil
			},
		},
	},
}

func validateBlossomServerURL(raw string) error {
	normalized := nostr.NormalizeURL(raw)
	if !strings.HasPrefix(normalized, "ws://") && !strings.HasPrefix(normalized, "wss://") {
		return fmt.Errorf("invalid blossom server URL %q", raw)
	}
	return nil
}

func getBlossomClient(ctx context.Context, c *cli.Command) (*blossom.Client, error) {
	keyer, _, err := gatherKeyerFromArguments(ctx, c)
	if err != nil {
		return nil, err
	}
	servers := c.StringSlice("server")
	if len(servers) == 0 {
		return nil, fmt.Errorf("no server specified")
	}
	if err := validateBlossomServerURL(servers[0]); err != nil {
		return nil, err
	}
	return blossom.NewClient(servers[0], keyer), nil
}
