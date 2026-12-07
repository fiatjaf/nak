package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/keyer"
	"fiatjaf.com/nostr/nip19"
	"fiatjaf.com/nostr/nip5a"
	"fiatjaf.com/nostr/nipb7/blossom"
	"github.com/fatih/color"
	"github.com/urfave/cli/v3"
)

var nsite = &cli.Command{
	Name:                      "nsite",
	Suggest:                   true,
	Usage:                     "publishes and downloads nip-5A static sites",
	ArgsUsage:                 "<directory> [relay...]",
	DisableSliceFlagSeparator: true,
	Flags:                     combineFlags([][]cli.Flag{}),
	Commands: []*cli.Command{
		{
			Name:                      "upload",
			Usage:                     "uploads site files and publishes manifest event",
			ArgsUsage:                 "<directory> [relay...]",
			DisableSliceFlagSeparator: true,
			Flags: []cli.Flag{
				&cli.BoolFlag{
					Name:  "outbox",
					Usage: "append given relays to user's outbox relays instead of using them exclusively",
				},
				&cli.BoolFlag{
					Name:  "root",
					Usage: "publish root site as kind 15128",
				},
				&cli.StringFlag{
					Name:    "identifier",
					Aliases: []string{"d"},
					Usage:   "publish named site as kind 35128 with this d tag",
				},
				&cli.StringFlag{
					Name:  "title",
					Usage: "a human-readable title for the site",
				},
				&cli.StringFlag{
					Name:  "description",
					Usage: "a human-readable description of the site",
				},
				&cli.StringFlag{
					Name:  "source",
					Usage: "a link to the source code of the site",
				},
				&cli.StringSliceFlag{
					Name:        "server",
					Aliases:     []string{"s"},
					Usage:       "blossom server hostname or URL, can be given multiple times",
					DefaultText: "defaults to the publisher's list of preferred blossom servers",
				},
				&cli.StringSliceFlag{
					Name:    "tag",
					Aliases: []string{"t"},
					Usage:   "inject extra tag into the manifest event, e.g. -t action=profile",
				},
				&cli.BoolFlag{
					Name:    "yes",
					Aliases: []string{"y"},
					Usage:   "skip upload confirmation prompt",
				},
			},
			Action: func(ctx context.Context, c *cli.Command) error {
				dir := c.Args().First()
				if dir == "" {
					return fmt.Errorf("missing directory")
				}

				st, err := os.Stat(dir)
				if err != nil {
					return fmt.Errorf("failed to stat %s: %w", dir, err)
				}
				if !st.IsDir() {
					return fmt.Errorf("%s is not a directory", dir)
				}

				root := c.Bool("root")
				identifier := c.String("identifier")
				if root == (identifier != "") {
					return fmt.Errorf("pick exactly one of --root or --identifier/-d")
				}

				kr, _, err := gatherKeyerFromArguments(ctx, c)
				if err != nil {
					return err
				}
				pk, err := kr.GetPublicKey(ctx)
				if err != nil {
					return fmt.Errorf("failed to get public key: %w", err)
				}

				manifest := nip5a.SiteManifest{
					Pubkey:      pk,
					Root:        root,
					Identifier:  identifier,
					Paths:       make(map[string][32]byte),
					Title:       c.String("title"),
					Description: c.String("description"),
					Source:      c.String("source"),
				}

				blossomServers := c.StringSlice("server")
				if len(blossomServers) != 0 {
					for _, s := range blossomServers {
						if !isValidBlossomServerURL(s) {
							return fmt.Errorf("invalid blossom server URL %q", s)
						}
					}
					manifest.Servers = blossomServers
				} else {
					servers := sys.FetchBlossomServerList(ctx, pk)
					for _, s := range servers.Items {
						if isValidBlossomServerURL(s.Value()) {
							blossomServers = append(blossomServers, s.Value())
						}
					}
					if len(blossomServers) == 0 {
						return fmt.Errorf("no blossom servers advertised in manifest or kind:10063")
					}
				}

				walkDir, err := filepath.EvalSymlinks(dir)
				if err != nil {
					return fmt.Errorf("failed to resolve directory %s: %w", dir, err)
				}

				var paths, relPaths []string
				if err := filepath.WalkDir(walkDir, func(path string, d os.DirEntry, err error) error {
					if err != nil {
						return err
					}
					if d.IsDir() || !d.Type().IsRegular() {
						return nil
					}

					relPath, err := filepath.Rel(walkDir, path)
					if err != nil {
						return fmt.Errorf("failed to get relative path for %s: %w", path, err)
					}

					paths = append(paths, path)
					relPaths = append(relPaths, "/"+filepath.ToSlash(relPath))
					return nil
				}); err != nil {
					return err
				}
				if len(paths) == 0 {
					// publishing a manifest with no paths would replace the existing site with an empty one
					return fmt.Errorf("no files found in %s", dir)
				}

				if !c.Bool("yes") {
					log("%s\n", color.CyanString("files:"))
					for _, relPath := range relPaths {
						log("  %s\n", color.GreenString(relPath))
					}

					log("%s\n", color.CyanString("blossom servers:"))
					for _, server := range blossomServers {
						log("  %s\n", color.YellowString(server))
					}
					if !askConfirmation("upload nsite and publish manifest? [y/n] ") {
						return fmt.Errorf("aborted")
					}
				}

				// one client for all servers, so each batch of files is authorized with a single signature
				mc := blossom.NewMultiClient(blossomServers, kr)

				for i, results := range mc.UploadFilePaths(ctx, paths) {
					path := paths[i]

					var hash [32]byte
					var hasHash bool
					var uploadErrors []error
					for _, res := range results {
						if res.Err != nil {
							uploadErrors = append(uploadErrors, fmt.Errorf("%s: %w", res.Server, res.Err))
							log("failed to upload %s to %s: %s\n", color.GreenString("%s", path), color.YellowString("%s", res.Server), res.Err)
							continue
						}
						decoded, err := decodeBlossomSHA256(res.Blob.SHA256)
						if err != nil {
							uploadErrors = append(uploadErrors, fmt.Errorf("%s: %w", res.Server, err))
							log("failed to upload %s to %s: %s\n", color.GreenString("%s", path), color.YellowString("%s", res.Server), err)
							continue
						}
						hash = decoded
						hasHash = true
						log("uploaded %s to %s as %s\n", color.GreenString("%s", path), color.YellowString("%s", res.Server), color.CyanString("%s", res.Blob.SHA256))
					}
					if !hasHash {
						return fmt.Errorf("failed to upload %s to any blossom server: %w", path, errors.Join(uploadErrors...))
					}

					manifest.Paths[relPaths[i]] = hash
				}

				evt := manifest.ToEvent()

				for _, tagFlag := range c.StringSlice("tag") {
					tagName, tagValue, found := strings.Cut(tagFlag, "=")
					tag := []string{tagName}
					if found {
						tag = append(tag, strings.Split(tagValue, ";")...)
					}
					evt.Tags = append(evt.Tags, tag)
				}

				if err := kr.SignEvent(ctx, &evt); err != nil {
					return fmt.Errorf("error signing manifest event: %w", err)
				}

				givenRelays := c.Args().Slice()[1:]
				var relayURLs []string
				if len(givenRelays) == 0 {
					relayURLs = sys.FetchWriteRelays(ctx, pk)
				} else if c.Bool("outbox") {
					relayURLs = nostr.AppendUnique(sys.FetchWriteRelays(ctx, pk), givenRelays...)
				} else {
					relayURLs = givenRelays
				}
				if len(relayURLs) == 0 {
					return fmt.Errorf("no relays to publish this nsite to")
				}

				relays := connectToAllRelays(ctx, c, relayURLs)
				if len(relays) == 0 {
					return fmt.Errorf("failed to connect to any of [ %v ]", relayURLs)
				}

				stdout(evt.String())
				if identifier == "" {
					log("%s", nip19.EncodeNpub(pk)+"\n")
				} else {
					log("%s", nip5a.PubKeyToBase36(pk)+identifier+"\n")
				}

				return publishFlow(ctx, c, kr, evt, relays)
			},
		},
		{
			Name:                      "download",
			Usage:                     "downloads all files from a published nsite",
			ArgsUsage:                 "<site> [directory]",
			DisableSliceFlagSeparator: true,
			Flags: []cli.Flag{
				&cli.StringSliceFlag{
					Name:    "server",
					Aliases: []string{"s"},
					Usage:   "extra blossom server hostname or URL to try, can be given multiple times",
				},
			},
			Action: func(ctx context.Context, c *cli.Command) error {
				input := c.Args().First()
				if input == "" {
					return fmt.Errorf("missing site")
				}

				outputDir := c.Args().Get(1)
				if outputDir == "" {
					return fmt.Errorf("missing write directory")
				}
				if st, err := os.Stat(outputDir); err == nil {
					if st.IsDir() {
						return fmt.Errorf("output directory %s already exists", outputDir)
					}
					return fmt.Errorf("output path %s already exists and is not a directory", outputDir)
				} else if !os.IsNotExist(err) {
					return fmt.Errorf("failed to stat output directory %s: %w", outputDir, err)
				}

				var filter nostr.Filter
				var relays []string
				var readOnlySigner nostr.Signer = keyer.NewReadOnlySigner(nostr.ZeroPK)

				if strings.HasPrefix(input, "nostr:") {
					input = input[6:]
				}

				if strings.HasPrefix(input, "nevent1") || strings.HasPrefix(input, "naddr1") {
					ptr, err := nip19.ToPointer(input)
					if err != nil {
						return err
					}
					filter = ptr.AsFilter()

					if pk := ptr.AssociatedPublicKey(); pk != nostr.ZeroPK {
						relays = sys.FetchWriteRelays(ctx, pk)
						readOnlySigner = keyer.NewReadOnlySigner(pk)
					}
					relays = append(relays, ptr.RelayHints()...)
				} else if pk, identifier, isRoot, err := nip5a.DecodeSiteURL(input); err == nil {
					filter = nostr.Filter{
						Authors: []nostr.PubKey{pk},
						Limit:   1,
					}
					if isRoot {
						filter.Kinds = []nostr.Kind{nostr.KindNsiteRoot}
					} else {
						filter.Kinds = []nostr.Kind{nostr.KindNsiteNamed}
						filter.Tags = nostr.TagMap{"d": []string{identifier}}
					}

					relays = sys.FetchWriteRelays(ctx, pk)
					readOnlySigner = keyer.NewReadOnlySigner(pk)
				} else {
					return err
				}

				res := sys.Pool.QuerySingle(ctx, relays, filter, nostr.SubscriptionOptions{
					Label: "nak-nsite",
				})
				if res == nil {
					return fmt.Errorf("failed to fetch nsite with filter %v", filter)
				}

				mnf, err := nip5a.ParseSiteManifest(&res.Event)
				if err != nil {
					return fmt.Errorf("invalid nsite %s: %w", res.Event, err)
				}

				var blossomServers []string
				for _, s := range mnf.Servers {
					if isValidBlossomServerURL(s) {
						blossomServers = nostr.AppendUnique(blossomServers, s)
					}
				}
				if len(blossomServers) == 0 {
					servers := sys.FetchBlossomServerList(ctx, res.Event.PubKey)
					for _, s := range servers.Items {
						if isValidBlossomServerURL(s.Value()) {
							blossomServers = nostr.AppendUnique(blossomServers, s.Value())
						}
					}
				}
				for _, s := range c.StringSlice("server") {
					if !isValidBlossomServerURL(s) {
						return fmt.Errorf("invalid blossom server URL %q", s)
					}
					blossomServers = nostr.AppendUnique(blossomServers, s)
				}
				if len(blossomServers) == 0 {
					return fmt.Errorf("no blossom servers advertised in manifest or kind:10063")
				}

				mc := blossom.NewMultiClient(blossomServers, readOnlySigner)
				for path, hash := range mnf.Paths {
					fullPath, err := resolveNsiteOutputPath(outputDir, path)
					if err != nil {
						return err
					}
					if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
						return fmt.Errorf("failed to create %s: %w", filepath.Dir(fullPath), err)
					}

					data, err := mc.Download(ctx, hash)
					if err != nil {
						return fmt.Errorf("failed to download '%s': %w", path, err)
					}
					if err := os.WriteFile(fullPath, data, 0o644); err != nil {
						return fmt.Errorf("failed to write %s: %w", fullPath, err)
					}
					stdout(path)
				}

				absDir, err := filepath.Abs(outputDir)
				if err != nil {
					absDir = outputDir
				}
				log("%s %s\n", color.CyanString("downloaded to:"), absDir)

				return nil
			},
		},
	},
}

func isValidBlossomServerURL(raw string) bool {
	u := nostr.NormalizeURL(raw)
	return strings.HasPrefix(u, "ws://") || strings.HasPrefix(u, "wss://")
}

func decodeBlossomSHA256(h string) ([32]byte, error) {
	var hash [32]byte
	if len(h) != 64 {
		return hash, fmt.Errorf("invalid blob hash '%s'", h)
	}
	if _, err := hex.Decode(hash[:], []byte(h)); err != nil {
		return hash, fmt.Errorf("invalid blob hash '%s': %w", h, err)
	}
	return hash, nil
}

func resolveNsiteOutputPath(outputDir, manifestPath string) (string, error) {
	relPath := strings.TrimPrefix(manifestPath, "/")
	if !filepath.IsLocal(relPath) || filepath.Clean(relPath) == "." {
		return "", fmt.Errorf("manifest path %q escapes output directory", manifestPath)
	}
	return filepath.Join(outputDir, filepath.FromSlash(relPath)), nil
}
