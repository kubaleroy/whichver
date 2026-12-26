package sandbox

import (
	"fmt"
	"sync"
	"time"
)

// floodAfter is how much may be dropped at full speed.
const floodAfter = 64 << 20

// capture keeps the first and the last half of what is written to it, in
// bounded memory.
type capture struct {
	mu    sync.Mutex
	limit int
	head  []byte
	tail  []byte // ring buffer once it is full
	pos   int    // oldest byte of a full ring
	total int64
}

func newCapture(limit int) *capture { return &capture{limit: limit} }

func (c *capture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.total > int64(c.limit)+floodAfter {
		// The pipe passes the delay on to the program, so that endless output
		// does not keep the engine's daemon busy.
		time.Sleep(time.Millisecond)
	}
	n := len(p)
	c.total += int64(n)
	if room := c.limit/2 - len(c.head); room > 0 {
		k := min(room, len(p))
		c.head = append(c.head, p[:k]...)
		p = p[k:]
	}
	size := c.limit - c.limit/2
	if len(p) > size {
		p = p[len(p)-size:]
	}
	if room := size - len(c.tail); room > 0 {
		k := min(room, len(p))
		c.tail = append(c.tail, p[:k]...)
		p = p[k:]
	}
	for len(p) > 0 {
		k := copy(c.tail[c.pos:], p)
		c.pos = (c.pos + k) % size
		p = p[k:]
	}
	return n, nil
}

func (c *capture) truncated() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.total > int64(c.limit)
}

// bytes returns what was kept. Where the middle was dropped, a note joins the
// two halves on one line: the second half may begin in the middle of a line,
// and that rest must not look like a line of its own.
func (c *capture) bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := append([]byte(nil), c.head...)
	if d := c.total - int64(c.limit); d > 0 {
		b = fmt.Appendf(b, " [... %d bytes dropped ...] ", d)
	}
	b = append(b, c.tail[c.pos:]...)
	return append(b, c.tail[:c.pos]...)
}
