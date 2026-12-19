package chat

import (
	"errors"
	"io/fs"
	"maps"
	"sync"

	"github.com/blox-eng/matchblox/internal/statefile"
)

// Counts holds the unknown records seen per `agent/version`. The zero
// value is ready, it is safe for concurrent use, and a nil Counts counts
// nothing.
type Counts struct {
	mu    sync.Mutex
	m     map[string]int
	dirty bool // an Add since the last Save
}

func (c *Counts) Add(key string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]int{}
	}
	c.m[key]++
	c.dirty = true
}

func (c *Counts) Get(key string) int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[key]
}

type countsDoc struct {
	statefile.Head
	Counts map[string]int `json:"counts"`
}

func countsFile(dir string) statefile.File {
	return statefile.File{Dir: dir, Name: "chat-unknown.v1.json", Format: 1}
}

// ReadCounts gives the counts saved in dir. A missing file is none.
func ReadCounts(dir string) (map[string]int, error) {
	var d countsDoc
	if err := countsFile(dir).Read(&d); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return d.Counts, nil
}

// Load adds the counts saved in dir to c.
func (c *Counts) Load(dir string) error {
	saved, err := ReadCounts(dir)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]int{}
	}
	for k, n := range saved {
		c.m[k] += n
	}
	return nil
}

// Save writes c to dir when an Add came since its last Save.
func (c *Counts) Save(dir string) error {
	c.mu.Lock()
	if !c.dirty {
		c.mu.Unlock()
		return nil
	}
	m := maps.Clone(c.m)
	c.dirty = false
	c.mu.Unlock()
	if err := countsFile(dir).Write(countsDoc{Counts: m}); err != nil {
		c.mu.Lock()
		c.dirty = true
		c.mu.Unlock()
		return err
	}
	return nil
}
