package api

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kukv/octoscope/internal/github"
)

// Opening a log again is moving to another check and back. Each time used to
// cost the whole run's archive, whichever of the three places the log came
// from.
func TestReopeningALogAsksGitHubForNothing(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		entries map[string]string
	}{
		{"per-step entries", map[string]string{"build/1_Set up job.txt": "starting\n", "build/2_Run tests.txt": "FAIL\n"}},
		{"whole-job entry", map[string]string{"0_build.txt": "starting\nFAIL\n"}},
		{"the job's own endpoint", map[string]string{"0_other job.txt": "not this one\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			archive := zipOf(t, tc.entries)
			c, got := serveREST(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/actions/runs/7/logs"):
					_, _ = w.Write(archive)
				case strings.HasSuffix(r.URL.Path, "/actions/jobs/61/logs"):
					_, _ = io.WriteString(w, "starting\nFAIL\n")
				default:
					_, _ = io.WriteString(w, twoStepJob)
				}
			})

			first := readLog(t, c, false)
			if len(first) != 2 {
				t.Fatalf("lines = %+v, want 2", first)
			}
			asked := len(*got)

			if again := readLog(t, c, false); !slices.Equal(again, first) {
				t.Errorf("reopened log = %+v, want %+v", again, first)
			}
			if len(*got) != asked {
				t.Errorf("reopening made %d requests, want none", len(*got)-asked)
			}
		})
	}
}

// L switches between the failed steps and everything. Both are cuts of the
// same download, so neither direction may fetch it again -- nor hand back the
// cut that was asked for first.
func TestSwitchingBetweenFailedStepsAndAllUsesOneDownload(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		first bool
	}{
		{"failed steps first", true},
		{"everything first", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			c, got := serveJobLog(t, twoStepJob, zipOf(t, map[string]string{
				"build/1_Set up job.txt": "starting\n",
				"build/2_Run tests.txt":  "FAIL\n",
			}))
			for _, failedOnly := range []bool{tc.first, !tc.first} {
				want := 2
				if failedOnly {
					want = 1
				}
				if lines := readLog(t, c, failedOnly); len(lines) != want {
					t.Errorf("failedOnly=%v: lines = %+v, want %d", failedOnly, lines, want)
				}
			}
			if len(*got) != 2 {
				t.Errorf("requests = %d, want 2: the job and its log once", len(*got))
			}
		})
	}
}

// A passing job has no failed steps, and that has to hold for a remembered log
// too: a whole-job log names no step, so nothing in its lines says it passed.
func TestARememberedPassingJobStillHasNoFailedSteps(t *testing.T) {
	t.Parallel()

	c, _ := serveJobLog(t,
		`{"id": 61, "run_id": 7, "name": "build", "status": "completed", "conclusion": "success"}`,
		zipOf(t, map[string]string{"0_build.txt": "all good\n"}))

	if lines := readLog(t, c, false); len(lines) != 1 {
		t.Fatalf("lines = %+v, want the whole log", lines)
	}
	if lines := readLog(t, c, true); len(lines) != 0 {
		t.Errorf("lines = %+v, want none", lines)
	}
}

// GitHub answers 404 for a run's archive until the whole run is done, and a
// job that is still going has no log at all. Remembering either would keep the
// log out of reach after it arrives.
func TestALogThatWasNotThereYetIsAskedForAgain(t *testing.T) {
	t.Parallel()

	archive := zipOf(t, map[string]string{"build/2_Run tests.txt": "FAIL\n"})
	for _, tc := range []struct {
		name  string
		early func(w http.ResponseWriter, r *http.Request)
	}{
		{"job still running", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"id": 61, "run_id": 7, "name": "build", "status": "in_progress"}`)
		}},
		{"run still running", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/logs") {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"message": "Not Found"}`)
				return
			}
			_, _ = io.WriteString(w, twoStepJob)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			done := false
			c, _ := serveREST(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case !done:
					tc.early(w, r)
				case strings.HasSuffix(r.URL.Path, "/logs"):
					_, _ = w.Write(archive)
				default:
					_, _ = io.WriteString(w, twoStepJob)
				}
			})

			if _, err := c.JobLog(context.Background(), "kukv/octoscope", 61, true); err == nil {
				t.Fatal("JobLog: want an error while there is no log")
			}
			done = true
			if lines := readLog(t, c, true); len(lines) != 1 {
				t.Errorf("lines = %+v, want the log that has arrived since", lines)
			}
		})
	}
}

// A session that opens log after log must not grow without end, and the log
// just opened is the one most likely to be opened again -- even when it alone
// is past the limit.
func TestTheOldestLogGivesWayAndTheNewestStays(t *testing.T) {
	t.Parallel()

	logOf := func(text string) jobLog {
		return jobLog{sections: []logSection{{lines: []github.LogLine{{Text: text}}}}}
	}
	small := logOf("x")
	c := logCache{limit: 2 * small.size()}
	has := func(id int64) bool {
		_, ok := c.get(id)
		return ok
	}

	c.put(1, small)
	c.put(2, small)
	if !has(1) || !has(2) {
		t.Fatal("a log within the limit was dropped")
	}
	c.put(3, small)
	if has(1) || !has(2) || !has(3) {
		t.Errorf("after a third log: kept 1=%v 2=%v 3=%v, want only the oldest gone", has(1), has(2), has(3))
	}
	c.put(4, logOf(strings.Repeat("x", c.limit)))
	if has(2) || has(3) || !has(4) {
		t.Errorf("after a huge log: kept 2=%v 3=%v 4=%v, want only the newest", has(2), has(3), has(4))
	}
}

// Asking twice for a log that has not arrived yet runs two fetches side by
// side, and both store what they read. Counting it twice would push other logs
// out for nothing.
func TestALogStoredTwiceCountsOnce(t *testing.T) {
	t.Parallel()

	l := jobLog{sections: []logSection{{lines: []github.LogLine{{Text: "x"}}}}}
	c := logCache{limit: 2 * l.size()}
	c.put(1, l)

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { c.put(2, l) })
	}
	wg.Wait()

	if _, ok := c.get(1); !ok {
		t.Error("storing one log repeatedly pushed another out")
	}
}

func readLog(t *testing.T, c *Client, failedOnly bool) []github.LogLine {
	t.Helper()

	lines, err := c.JobLog(context.Background(), "kukv/octoscope", 61, failedOnly)
	if err != nil {
		t.Fatalf("JobLog: %v", err)
	}
	return lines
}
