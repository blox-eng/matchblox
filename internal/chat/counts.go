package chat

import "sync"

// Counts holds the unknown records seen per `agent/version`. The zero
// value is ready, and it is safe for concurrent use.
type Counts struct {
	mu sync.Mutex
	m  map[string]int
}

func (c *Counts) Add(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]int{}
	}
	c.m[key]++
}

func (c *Counts) Get(key string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.m[key]
}
