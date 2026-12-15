package api

import (
	"slices"
	"sync"
)

// logCache keeps the job log answers this client has read, so that opening a
// log again does not download it again. They stay in memory: a log written to
// disk would outlive the program, and it can come from a private repository.
//
// What is kept is the answer as it arrived rather than the lines read out of
// it: an archive stays compressed, and serves every job of its run.
type logCache struct {
	mu sync.Mutex
	// answers is in the order they were last used, the most recent last.
	answers []logAnswer
}

type logAnswer struct {
	key  string
	body []byte
}

func (c *logCache) get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := c.index(key)
	if i < 0 {
		return nil, false
	}
	a := c.answers[i]
	c.answers = append(slices.Delete(c.answers, i, i+1), a)
	return a.body, true
}

// put drops the answers used longest ago until what is left fits in
// answerLimit. No single answer is larger than that, so the one being put
// always stays.
func (c *logCache) put(key string, body []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if i := c.index(key); i >= 0 {
		c.answers = slices.Delete(c.answers, i, i+1)
	}
	c.answers = append(c.answers, logAnswer{key: key, body: body})

	var total int64
	for _, a := range c.answers {
		total += int64(len(a.body))
	}
	for total > answerLimit {
		total -= int64(len(c.answers[0].body))
		c.answers = slices.Delete(c.answers, 0, 1)
	}
}

func (c *logCache) index(key string) int {
	return slices.IndexFunc(c.answers, func(a logAnswer) bool { return a.key == key })
}
