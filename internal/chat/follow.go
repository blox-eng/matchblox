package chat

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strconv"
	"time"
)

// ErrChanged: the followed file was replaced or rewritten. A fresh Tail
// takes the window's place.
var ErrChanged = errors.New("chat: the transcript was replaced")

// ErrMoved: moved said the chat goes on elsewhere.
var ErrMoved = errors.New("chat: the chat moved on")

// MovedEvery is how often Follow asks moved.
const MovedEvery = time.Second

// Follow reads the whole lines written to the transcript at path after m,
// as segment seg, and hands their entries to emit: what each poll every
// `every` finds, gathered over one more poll, so lines written close
// together come as one batch. A poll is a stat; the file is read only when
// it grew or moved. A gone file is waited for. Follow ends with ctx, with
// ErrChanged when the file is not the one m was read from, or with
// ErrMoved, after handing out what it read, when moved (asked every
// MovedEvery; nil: never) says so.
func Follow(ctx context.Context, path string, seg int, m Mark, dec Decoder, every time.Duration, emit func([]Entry), moved func() bool) error {
	f := follower{path: path, seg: seg, m: m, seen: m.file, dec: dec}
	tick := time.NewTicker(every)
	defer tick.Stop()
	var batch []Entry
	held := false
	perAsk := max(int(MovedEvery/every), 1)
	for polls := 1; ; polls++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		got, err := f.poll()
		if err != nil {
			return err
		}
		batch = append(batch, got...)
		if moved != nil && polls%perAsk == 0 && moved() {
			if len(batch) > 0 {
				emit(batch)
			}
			return ErrMoved
		}
		switch {
		case held:
			emit(batch)
			batch, held = nil, false
		case len(batch) > 0:
			held = true
		}
	}
}

type follower struct {
	path string
	seg  int
	m    Mark
	seen os.FileInfo // the file as the last poll found it
	dec  Decoder
	// line is the head of the line being written after m, at most
	// RecordCap+1 bytes of its size.
	line []byte
	size int64
}

// poll gives the entries of the lines written since the last poll.
func (f *follower) poll() ([]Entry, error) {
	info, err := os.Stat(f.path)
	if err != nil {
		return nil, nil
	}
	if f.seen != nil && os.SameFile(info, f.seen) && info.Size() == f.seen.Size() && info.ModTime().Equal(f.seen.ModTime()) {
		return nil, nil
	}
	f.seen = info
	if info.Size() < f.m.Offset+f.size || Changed(f.path, f.m) {
		return nil, ErrChanged
	}
	file, err := os.Open(f.path)
	if err != nil {
		return nil, nil
	}
	defer file.Close()
	var out []Entry
	buf := make([]byte, min(chunk, info.Size()-f.m.Offset-f.size))
	for pos := f.m.Offset + f.size; pos < info.Size(); {
		n, err := file.ReadAt(buf[:min(int64(len(buf)), info.Size()-pos)], pos)
		if n == 0 {
			if err != nil {
				return nil, err
			}
			break
		}
		pos += int64(n)
		data := buf[:n]
		for {
			i := bytes.IndexByte(data, '\n')
			if i < 0 {
				f.hold(data)
				break
			}
			f.hold(data[:i])
			out = append(out, f.decode()...)
			data = data[i+1:]
		}
	}
	f.m.file = info
	f.m.guard, err = readGuard(file, f.m.Offset)
	return out, err
}

// hold keeps b, the next bytes of the line being written.
func (f *follower) hold(b []byte) {
	f.size += int64(len(b))
	if room := RecordCap + 1 - len(f.line); room > 0 {
		f.line = append(f.line, b[:min(len(b), room)]...)
	}
}

// decode gives the entries of the line held, now whole, and moves m past
// it.
func (f *follower) decode() []Entry {
	at := strconv.Itoa(f.seg) + ":" + strconv.FormatInt(f.m.Offset, 10)
	var es []Entry
	switch rec := bytes.TrimRight(f.line, "\r"); {
	case f.size > RecordCap:
		es = []Entry{cutEntry(f.line, f.size, at)}
	case len(rec) > 0:
		es = f.dec.Decode(rec, at)
	}
	for i := range es {
		es[i].Segment = f.seg
	}
	f.m.Offset += f.size + 1
	f.line, f.size = f.line[:0], 0
	return es
}
