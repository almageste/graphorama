package app

import (
	"context"
	"errors"
	"io"
)

// ErrTooMuchRead stops the reading of a file whose structure leads everywhere.
var ErrTooMuchRead = errors.New("too much of the file read")

const (
	readBlock  = 256 << 10 // one request to the storage
	readBlocks = 16        // kept in memory
)

// StoredFile reads a private file at any position, by blocks: small reads next to each other cost a
// single request to the storage.
type StoredFile struct {
	Size  int64
	ctx   context.Context
	files RangeReader
	key   string
	// left bounds what is still read from the storage; negative: no bound.
	left   int64
	blocks map[int64][]byte
	order  []int64
	err    error
}

var _ io.ReaderAt = (*StoredFile)(nil)

// OpenStoredFile returns ErrFileNotFound if the file does not exist. limit bounds the bytes read
// from the storage; 0: no bound. Not for several goroutines at once.
func OpenStoredFile(ctx context.Context, files RangeReader, key string, limit int64) (*StoredFile, error) {
	size, err := files.Size(ctx, key)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = -1
	}
	return &StoredFile{Size: size, ctx: ctx, files: files, key: key, left: limit, blocks: map[int64][]byte{}}, nil
}

// Err returns the error of the storage that interrupted a read, if any: the reader of a format takes
// it for a damaged file.
func (f *StoredFile) Err() error { return f.err }

func (f *StoredFile) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) {
		at := off + int64(n)
		if at < 0 || at >= f.Size {
			return n, io.EOF
		}
		block, err := f.block(at / readBlock)
		if err != nil {
			return n, err
		}
		inside := at % readBlock
		if inside >= int64(len(block)) {
			return n, io.ErrUnexpectedEOF
		}
		n += copy(p[n:], block[inside:])
	}
	return n, nil
}

func (f *StoredFile) block(i int64) ([]byte, error) {
	if b, ok := f.blocks[i]; ok {
		return b, nil
	}
	if f.err != nil {
		return nil, f.err
	}
	if f.left == 0 {
		return nil, ErrTooMuchRead
	}
	b, err := f.files.ReadRange(f.ctx, f.key, i*readBlock, readBlock)
	if err != nil {
		f.err = err
		return nil, err
	}
	if f.left > 0 {
		f.left = max(f.left-int64(len(b)), 0)
	}
	if len(f.order) == readBlocks {
		delete(f.blocks, f.order[0])
		f.order = f.order[1:]
	}
	f.blocks[i], f.order = b, append(f.order, i)
	return b, nil
}
