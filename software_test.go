package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

func TestSoftwarePublishDoesNotSplitCommaInImageURL(t *testing.T) {
	var publishCmd *cli.Command
	for _, sub := range software.Commands {
		if sub.Name == "publish" {
			publishCmd = sub
			break
		}
	}
	require.NotNil(t, publishCmd)
	require.True(t, publishCmd.DisableSliceFlagSeparator)

	origAction := publishCmd.Action
	t.Cleanup(func() { publishCmd.Action = origAction })

	var gotImages []string
	publishCmd.Action = func(ctx context.Context, c *cli.Command) error {
		gotImages = c.StringSlice("image")
		return nil
	}

	imageURL := "https://res.cloudinary.com/demo/image/upload/w_800,h_600/shot.png"
	err := software.Run(t.Context(), []string{"software", "publish", "--image", imageURL})
	require.NoError(t, err)
	require.Equal(t, []string{imageURL}, gotImages)
}
