package api

import (
	"slices"
	"sync"

	"github.com/kukv/octoscope/internal/github"
)

// logCacheLimit bounds the log text the cache holds, in bytes. The largest
// job log measured on this repository was 434 KB, so this keeps well over a
// hundred of those, and it is half of what a single answer may already take
// in memory (answerLimit).
const logCacheLimit = 64 << 20

// lineOverhead is what one github.LogLine costs besides its text: two string
// headers and a time.Time on a 64-bit machine. The step name is not counted
// per line: every line of a step shares the one string.
const lineOverhead = 56

type logKey struct {
	repo       string
	jobID      int64
	failedOnly bool
}

// logCache keeps the logs of jobs that have finished. A finished job's log
// does not change -- a rerun is a new attempt with new job ids -- so an entry
// never goes stale, and reopening a log costs no request at all. gh keeps the
// run's archive on disk for the same reason; this one lives only as long as
// the process, so there is no file to expire or clean up.
//
// The run's archive is not what is kept: it is fetched for whatever jobs had
// finished at the time, and after a rerun the same run id serves the new
// attempt's archive, so a job could be read out of an archive that is not
// its own.
type logCache struct {
	mu      sync.Mutex
	entries map[logKey][]github.LogLine
	size    int64
	// limit is logCacheLimit; a field so tests can shrink it without
	// touching what other tests running in parallel see.
	limit int64
}

// get answers a copy: nothing in JobLog's signature says the slice is shared,
// and a caller writing to it must not change what the next open shows.
func (lc *logCache) get(k logKey) ([]github.LogLine, bool) {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	lines, ok := lc.entries[k]
	return slices.Clone(lines), ok
}

// put keeps lines under k. When they do not fit beside what is already kept,
// everything else goes rather than the new log: the log just opened is the
// likeliest to be opened again, and an order of eviction would be more
// bookkeeping than a cache this size is worth. A log larger than the whole
// limit is not kept at all.
func (lc *logCache) put(k logKey, lines []github.LogLine) {
	n := logSize(lines)
	lc.mu.Lock()
	defer lc.mu.Unlock()
	if n > lc.limit {
		return
	}
	if _, ok := lc.entries[k]; ok {
		return
	}
	if lc.entries == nil || lc.size+n > lc.limit {
		lc.entries = map[logKey][]github.LogLine{}
		lc.size = 0
	}
	lc.entries[k] = slices.Clone(lines)
	lc.size += n
}

func logSize(lines []github.LogLine) int64 {
	var n int64
	for _, l := range lines {
		n += int64(len(l.Text)) + lineOverhead
	}
	return n
}
