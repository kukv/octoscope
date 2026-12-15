package api

import "sync"

// logCache remembers the logs already downloaded, the way gh does, but only
// for as long as octoscope runs: a file would outlive the process and need a
// rule for when it is stale. Nothing here expires: whoever does not find its job
// in a kept archive asks GitHub again.
//
// Together the entries stay under answerLimit. One that would go past it
// drops all the others first: no single answer is larger than the limit, so
// the newest always fits.
type logCache struct {
	mu   sync.Mutex
	held map[string][]byte
}

func (c *logCache) get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	body, ok := c.held[key]
	return body, ok
}

func (c *logCache) put(key string, body []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	total := int64(len(body))
	for k, b := range c.held {
		if k != key {
			total += int64(len(b))
		}
	}
	if c.held == nil || total > answerLimit {
		c.held = map[string][]byte{}
	}
	c.held[key] = body
}
