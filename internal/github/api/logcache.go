package api

import (
	"slices"
	"sync"
)

// logCacheLimit bounds how much memory the remembered logs take. One job of
// the largest run measured -- 38 jobs, about 90 MB of text between them --
// comes to a few MB, so a dozen or more of those fit, and well over a hundred
// of the ordinary ones.
const logCacheLimit = 64 << 20

// logCache remembers the job logs already read, so that opening one again does
// not fetch the whole run's archive again. Nothing in it goes stale: only a
// finished job has a log, and rerunning a job gives it a new id.
type logCache struct {
	limit int

	mu sync.Mutex
	// logs is in the order they were stored, oldest first.
	logs []cachedLog
	size int
}

type cachedLog struct {
	jobID int64
	log   jobLog
	size  int
}

func (c *logCache) get(jobID int64) (jobLog, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	i := c.index(jobID)
	if i < 0 {
		return jobLog{}, false
	}
	return c.logs[i].log, true
}

// put drops the oldest logs to make room, but never l itself, however large:
// the log just read is the one most likely to be opened again.
func (c *logCache) put(jobID int64, l jobLog) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Two fetches of one log can be in flight at once.
	if c.index(jobID) >= 0 {
		return
	}
	entry := cachedLog{jobID: jobID, log: l, size: l.size()}
	c.logs = append(c.logs, entry)
	c.size += entry.size
	for c.size > c.limit && len(c.logs) > 1 {
		c.size -= c.logs[0].size
		c.logs = slices.Delete(c.logs, 0, 1)
	}
}

// index needs mu held.
func (c *logCache) index(jobID int64) int {
	return slices.IndexFunc(c.logs, func(e cachedLog) bool { return e.jobID == jobID })
}
