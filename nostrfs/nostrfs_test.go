package nostrfs

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/khatru"
	"fiatjaf.com/nostr/sdk"
	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/stretchr/testify/require"
)

func TestAsyncFileConcurrentLoadAndEOFRead(t *testing.T) {
	var calls atomic.Int32
	af := &AsyncFile{
		ctx: t.Context(),
		load: func() ([]byte, nostr.Timestamp) {
			calls.Add(1)
			time.Sleep(15 * time.Millisecond)
			return []byte("hello"), 1234
		},
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out fuse.AttrOut
			require.Equal(t, syscall.Errno(0), af.Getattr(t.Context(), nil, &out))
			require.Equal(t, uint64(5), out.Size)
			require.Equal(t, uint64(1234), out.Mtime)

			buf := make([]byte, 16)
			res, errno := af.Read(t.Context(), nil, buf, 100)
			require.Equal(t, syscall.Errno(0), errno)
			b, status := res.Bytes(buf)
			require.Equal(t, fuse.OK, status)
			require.Empty(t, b)
		}()
	}
	wg.Wait()
	require.Equal(t, int32(1), calls.Load())
}

func TestDeterministicFileEOFRead(t *testing.T) {
	f := &DeterministicFile{
		get: func() (uint64, uint64, string) {
			return 1, 2, "abc"
		},
	}
	buf := make([]byte, 8)
	res, errno := f.Read(t.Context(), nil, buf, 10)
	require.Equal(t, syscall.Errno(0), errno)
	b, status := res.Bytes(buf)
	require.Equal(t, fuse.OK, status)
	require.Empty(t, b)
}

func TestWriteableFileOverwriteTruncateAndEOFRead(t *testing.T) {
	var latest string
	f := (&NostrRoot{}).NewWriteableFile("hello world", 1, 2, func(s string) {
		latest = s
	})

	// partial overwrite at offset 0 must not truncate trailing bytes
	n, errno := f.Write(t.Context(), nil, []byte("HELLO"), 0)
	require.Equal(t, syscall.Errno(0), errno)
	require.Equal(t, uint32(5), n)
	require.Equal(t, "HELLO world", latest)

	// Setattr with FATTR_SIZE truncates and populates AttrOut
	in := &fuse.SetAttrIn{
		SetAttrInCommon: fuse.SetAttrInCommon{
			Valid: fuse.FATTR_SIZE,
			Size:  5,
		},
	}
	var out fuse.AttrOut
	require.Equal(t, syscall.Errno(0), f.Setattr(t.Context(), nil, in, &out))
	require.Equal(t, uint64(5), out.Size)
	require.Equal(t, uint32(0666), out.Mode)
	require.Equal(t, "HELLO", latest)

	// Read past EOF returns empty instead of panicking
	buf := make([]byte, 8)
	res, errno := f.Read(t.Context(), nil, buf, 50)
	require.Equal(t, syscall.Errno(0), errno)
	b, status := res.Bytes(buf)
	require.Equal(t, fuse.OK, status)
	require.Empty(t, b)
}

func TestEntityDirUnlinkContentDotExtension(t *testing.T) {
	e := &EntityDir{
		event: &nostr.Event{
			Kind:    30023,
			Content: "original body",
		},
	}
	e.updating.content = "edited body"

	errno := e.Unlink(t.Context(), "content.md")
	require.Equal(t, syscall.ENOTDIR, errno)
	require.Equal(t, "original body", e.updating.content)
}

func TestViewDirCreateReadOnlyReturnsEPERM(t *testing.T) {
	pk := nostr.MustPubKeyFromHex("79be667ef9dcbbac55a06295ce870b07029bfcdb2dce28d959f2815b16f81798")
	vd := &ViewDir{
		root:       &NostrRoot{rootPubKey: pk, signer: nil},
		createable: true,
		filter:     nostr.Filter{Authors: []nostr.PubKey{pk}, Kinds: []nostr.Kind{1}},
	}

	_, _, _, errno := vd.Create(t.Context(), "new", 0, 0644, nil)
	require.Equal(t, syscall.EPERM, errno)
}

func TestFetchAndCreateEventDirNotFound(t *testing.T) {
	rl := khatru.NewRelay()
	srv := httptest.NewServer(rl)
	t.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	sys := sdk.NewSystem()
	sys.FallbackRelays = sdk.NewRelayStream(wsURL)

	root := &NostrRoot{
		ctx: context.Background(),
		sys: sys,
	}

	missingID := nostr.MustIDFromHex("0000000000000000000000000000000000000000000000000000000000000001")
	inode, err := root.FetchAndCreateEventDir(root, nostr.EventPointer{ID: missingID, Relays: []string{wsURL}})
	require.Nil(t, inode)
	require.ErrorContains(t, err, "event not found")
}
