package nostrfs

import (
	"context"
	"sync"
	"syscall"

	"fiatjaf.com/nostr"
	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

type AsyncFile struct {
	fs.Inode
	ctx  context.Context
	once sync.Once
	data []byte
	ts   nostr.Timestamp
	load func() ([]byte, nostr.Timestamp)
}

var (
	_ = (fs.NodeOpener)((*AsyncFile)(nil))
	_ = (fs.NodeGetattrer)((*AsyncFile)(nil))
)

func (af *AsyncFile) ensureLoaded() {
	af.once.Do(func() {
		af.data, af.ts = af.load()
	})
}

func (af *AsyncFile) Getattr(ctx context.Context, f fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	af.ensureLoaded()

	out.Size = uint64(len(af.data))
	out.Mtime = uint64(af.ts)
	return fs.OK
}

func (af *AsyncFile) Open(ctx context.Context, flags uint32) (fs.FileHandle, uint32, syscall.Errno) {
	af.ensureLoaded()

	return nil, fuse.FOPEN_KEEP_CACHE, 0
}

func (af *AsyncFile) Read(
	ctx context.Context,
	f fs.FileHandle,
	dest []byte,
	off int64,
) (fuse.ReadResult, syscall.Errno) {
	af.ensureLoaded()
	if off < 0 || off >= int64(len(af.data)) {
		return fuse.ReadResultData(nil), 0
	}
	end := int(off) + len(dest)
	if end > len(af.data) {
		end = len(af.data)
	}
	return fuse.ReadResultData(af.data[off:end]), 0
}
