package main

import (
	"bytes"
	"context"
	"io"
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip77/negentropy"
	"github.com/stretchr/testify/require"
)

func TestParseMessageBuildNextRejectsShortReads(t *testing.T) {
	t.Run("truncated fingerprint", func(t *testing.T) {
		buf := &bytes.Buffer{}
		buf.WriteByte(negentropy.ProtocolVersion)
		bw := &negentropy.BoundWriter{}
		bw.WriteBound(buf, negentropy.InfiniteBound)
		negentropy.WriteVarInt(buf, uint64(negentropy.FingerprintMode))
		// write only 4 bytes instead of FingerprintSize (16)
		buf.Write([]byte{1, 2, 3, 4})

		_, err := parseMessageBuildNext(
			nostr.HexEncodeToString(buf.Bytes()),
			map[boundKey]struct{}{},
			func(nostr.ID) {},
			func(boundKey) {},
		)
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	})

	t.Run("truncated id", func(t *testing.T) {
		buf := &bytes.Buffer{}
		buf.WriteByte(negentropy.ProtocolVersion)
		bw := &negentropy.BoundWriter{}
		bw.WriteBound(buf, negentropy.InfiniteBound)
		negentropy.WriteVarInt(buf, uint64(negentropy.IdListMode))
		negentropy.WriteVarInt(buf, 1)
		// write only 10 bytes instead of 32
		buf.Write(bytes.Repeat([]byte{0xaa}, 10))

		_, err := parseMessageBuildNext(
			nostr.HexEncodeToString(buf.Bytes()),
			map[boundKey]struct{}{},
			func(nostr.ID) {},
			func(boundKey) {},
		)
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	})
}

func TestRelayThirdPartyRemoteReceiveRespectsCancel(t *testing.T) {
	rtpr := &RelayThirdPartyRemote{
		messages: make(chan string, 1),
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := rtpr.Receive(ctx)
	require.ErrorIs(t, err, context.Canceled)
}
