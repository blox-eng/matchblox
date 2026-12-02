package panestream

// Chunk is one piece of a pane's output and its sequence number.
type Chunk struct {
	Seq  uint64
	Data []byte
}

// Ring numbers a pane's output and keeps its last bytes, up to a cap, so a
// phone that lost its link can resume where it stopped. It is not safe for
// concurrent use.
type Ring struct {
	limit  int
	size   int
	seq    uint64
	chunks []Chunk
}

func NewRing(limit int) *Ring { return &Ring{limit: limit} }

// Push keeps data as the next chunk and gives its seq; the oldest chunks go
// while the ring holds more than its cap.
func (r *Ring) Push(data []byte) uint64 {
	r.seq++
	r.chunks = append(r.chunks, Chunk{Seq: r.seq, Data: data})
	r.size += len(data)
	for r.size > r.limit {
		r.size -= len(r.chunks[0].Data)
		r.chunks = r.chunks[1:]
	}
	return r.seq
}

// Since gives the chunks after seq. It is false when seq is too old: chunks
// after it were dropped, or it is past the last.
func (r *Ring) Since(seq uint64) ([]Chunk, bool) {
	oldest := r.seq + 1
	if len(r.chunks) > 0 {
		oldest = r.chunks[0].Seq
	}
	if seq+1 < oldest || seq > r.seq {
		return nil, false
	}
	return r.chunks[len(r.chunks)-int(r.seq-seq):], true
}

// Reset drops every chunk and goes on from seq: after a fresh screen,
// nothing before it can be resumed.
func (r *Ring) Reset(seq uint64) {
	r.seq, r.size, r.chunks = seq, 0, nil
}

// Seq is the last chunk's seq.
func (r *Ring) Seq() uint64 { return r.seq }
