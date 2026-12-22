package chat

import (
	"bytes"
	"math"
	"os"
	"strconv"
)

const (
	// chunk is how much of a transcript one backward read takes.
	chunk = 64 << 10
	// RecordCap is the largest record the chat decodes. A larger one is a
	// cut entry that holds its head.
	RecordCap = 2 << 20
)

// Window is a run of entries from one transcript file, oldest first.
// More says older entries exist before it. A tail's Mark is where it ends.
type Window struct {
	Entries []Entry
	More    bool
	Mark    Mark
}

// Mark is the offset after the last whole line a tail read, with what
// Changed needs to see the file replaced or rewritten.
type Mark struct {
	Offset int64
	file   os.FileInfo
	guard  []byte
}

// guardLen is how many bytes before a mark must stay the same.
const guardLen = 64

// Tail reads the newest entries of the transcript at path: at least n of
// them, and every entry of each record it holds. A last line with no
// newline yet is left for later.
func Tail(path string, seg int, n int, dec Decoder) (Window, error) {
	b, info, end, err := openBefore(path, math.MaxInt64)
	if err != nil {
		return Window{}, err
	}
	defer b.f.Close()
	w, err := b.page(seg, 0, end, n, dec)
	if err != nil {
		return Window{}, err
	}
	w.Mark = Mark{Offset: end, file: info}
	w.Mark.guard, err = readGuard(b.f, end)
	return w, err
}

// Older reads the entries of the whole lines from the offset from that end
// before the offset before, as Tail reads the newest.
func Older(path string, seg int, from, before int64, n int, dec Decoder) (Window, error) {
	b, _, end, err := openBefore(path, before)
	if err != nil {
		return Window{}, err
	}
	defer b.f.Close()
	return b.page(seg, from, end, n, dec)
}

// Changed says the file at path is not the one m was read from, or was
// rewritten up to m: it is gone, has another inode, is shorter than m, or
// the bytes just before m differ. An append is no change.
func Changed(path string, m Mark) bool {
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, m.file) || info.Size() < m.Offset {
		return true
	}
	g, err := readGuard(f, m.Offset)
	return err != nil || !bytes.Equal(g, m.guard)
}

func readGuard(f *os.File, off int64) ([]byte, error) {
	g := make([]byte, min(off, guardLen))
	_, err := f.ReadAt(g, off-int64(len(g)))
	return g, err
}

// openBefore opens path for a backward read of its whole lines before the
// offset before. end is the offset after the last of them.
func openBefore(path string, before int64) (b *backward, info os.FileInfo, end int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, 0, err
	}
	b = &backward{f: f}
	if info, err = f.Stat(); err == nil {
		end, err = b.lastNewline(min(before, info.Size()))
	}
	if err != nil {
		f.Close()
		return nil, nil, 0, err
	}
	return b, info, end + 1, nil
}

// backward reads a file from the end toward its start, one chunk at a time.
type backward struct {
	f   *os.File
	buf []byte // the chunk: the file's bytes from off
	off int64
}

// lastNewline is the offset of the last newline before pos, or -1.
func (b *backward) lastNewline(pos int64) (int64, error) {
	for pos > 0 {
		if pos <= b.off || pos > b.off+int64(len(b.buf)) {
			if err := b.load(pos); err != nil {
				return 0, err
			}
		}
		if i := bytes.LastIndexByte(b.buf[:pos-b.off], '\n'); i >= 0 {
			return b.off + int64(i), nil
		}
		pos = b.off
	}
	return -1, nil
}

// load reads the chunk that ends at pos.
func (b *backward) load(pos int64) error {
	if b.buf == nil {
		b.buf = make([]byte, chunk)
	}
	b.off = max(0, pos-chunk)
	b.buf = b.buf[:pos-b.off]
	_, err := b.f.ReadAt(b.buf, b.off)
	return err
}

// record reads the bytes from start to end.
func (b *backward) record(start, end int64) ([]byte, error) {
	if start >= b.off && end <= b.off+int64(len(b.buf)) {
		return b.buf[start-b.off : end-b.off], nil
	}
	rec := make([]byte, end-start)
	_, err := b.f.ReadAt(rec, start)
	return rec, err
}

// page decodes the records from the offset from that end before limit,
// newest first, until it holds n entries, and looks one record further for
// More.
func (b *backward) page(seg int, from, limit int64, n int, dec Decoder) (Window, error) {
	n = max(n, 1)
	var recs [][]Entry
	count := 0
	for limit > from {
		nl, err := b.lastNewline(limit - 1)
		if err != nil {
			return Window{}, err
		}
		start, end := nl+1, limit-1
		if start < from { // a line begun before from is the segment before's
			break
		}
		limit = start
		if start == end {
			continue
		}
		ents, err := b.decode(start, end, strconv.Itoa(seg)+":"+strconv.FormatInt(start, 10), dec)
		if err != nil {
			return Window{}, err
		}
		if len(ents) == 0 {
			continue
		}
		if count >= n {
			return Window{Entries: flatten(recs, count, seg), More: true}, nil
		}
		recs = append(recs, ents)
		count += len(ents)
	}
	return Window{Entries: flatten(recs, count, seg)}, nil
}

// decode gives the entries of the record from start to end, or a cut
// entry with its head when it is over RecordCap.
func (b *backward) decode(start, end int64, at string, dec Decoder) ([]Entry, error) {
	if end-start <= RecordCap {
		rec, err := b.record(start, end)
		if err != nil {
			return nil, err
		}
		if rec = bytes.TrimRight(rec, "\r"); len(rec) == 0 {
			return nil, nil
		}
		return dec.Decode(rec, at), nil
	}
	head, err := b.record(start, start+TextCap+1)
	if err != nil {
		return nil, err
	}
	return []Entry{cutEntry(head, end-start, at)}, nil
}

// cutEntry stands for a record of size bytes over RecordCap: it holds the
// record's first TextCap bytes, from head.
func cutEntry(head []byte, size int64, at string) Entry {
	return Entry{
		ID: at + "#0", At: at, Kind: KindCut,
		Text:  cutOnRune(string(head[:min(len(head), TextCap+1)]), TextCap),
		Extra: map[string]string{"cut": strconv.FormatInt(size, 10)},
	}
}

// flatten puts newest-first records in file order and marks their segment.
func flatten(recs [][]Entry, count, seg int) []Entry {
	out := make([]Entry, 0, count)
	for i := len(recs) - 1; i >= 0; i-- {
		for _, e := range recs[i] {
			e.Segment = seg
			out = append(out, e)
		}
	}
	return out
}
