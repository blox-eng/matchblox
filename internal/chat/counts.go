package chat

import "sync"

// Counts holds the unknown records seen per `agent/version`. The zero
// value is ready, it is safe for concurrent use, and a nil Counts counts
// nothing.
type Counts struct {
	mu sync.Mutex
	m  map[string]int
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
}

func (c *Counts) Get(key string) int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[key]
}
