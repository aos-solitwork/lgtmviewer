package main

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
)

// cache is a small FIFO-evicting store keyed by content hash. Highlighting is
// by far the most expensive step in rendering a diff, and the HEAD side of a
// file does not change while you edit the worktree side, so caching on content
// makes repeated views of the same file cheap.
type cache[T any] struct {
	mu    sync.Mutex
	items map[string]T
	order []string
	max   int
}

func newCache[T any](max int) *cache[T] {
	return &cache[T]{items: make(map[string]T, max), max: max}
}

func (c *cache[T]) get(key string) (T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.items[key]
	return v, ok
}

func (c *cache[T]) put(key string, v T) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.items[key]; exists {
		c.items[key] = v
		return
	}
	if len(c.order) >= c.max {
		delete(c.items, c.order[0])
		c.order = c.order[1:]
	}
	c.items[key] = v
	c.order = append(c.order, key)
}

// contentKey identifies a render by filename (which selects the lexer) and the
// exact bytes being rendered.
func contentKey(filename, src string) string {
	sum := sha256.Sum256([]byte(src))
	return filename + ":" + hex.EncodeToString(sum[:12])
}
