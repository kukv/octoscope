package api

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

// A finished job's log never changes: a rerun is a new attempt with new job
// ids. Opening the same log again used to download the run's whole archive
// again, so what this checks is that the second open asks GitHub nothing and
// shows exactly what the first one did.
func TestReopeningAFinishedJobsLogAsksGitHubNothing(t *testing.T) {
	t.Parallel()

	c, got := serveJobLog(t, twoStepJob, zipOf(t, map[string]string{
		"build/1_Set up job.txt": "2026-09-07T09:15:20.0000000Z starting\n",
		"build/2_Run tests.txt":  "2026-09-07T09:15:22.0000000Z FAIL\n",
	}))

	first, err := c.JobLog(context.Background(), "kukv/octoscope", 61, false)
	if err != nil {
		t.Fatalf("JobLog: %v", err)
	}
	fetched := len(*got)

	again, err := c.JobLog(context.Background(), "kukv/octoscope", 61, false)
	if err != nil {
		t.Fatalf("JobLog again: %v", err)
	}
	if len(*got) != fetched {
		t.Errorf("requests = %d after reopening, want %d: the log was fetched again", len(*got), fetched)
	}
	if !reflect.DeepEqual(again, first) {
		t.Errorf("reopened log = %+v, want the same as the first open %+v", again, first)
	}
}

// The failed steps and the whole log are two different answers for the same
// job. Sharing one entry would answer L with the failed steps alone, or enter
// with every step.
func TestTheFailedStepsAndTheWholeLogAreKeptApart(t *testing.T) {
	t.Parallel()

	c, _ := serveJobLog(t, twoStepJob, zipOf(t, map[string]string{
		"build/1_Set up job.txt": "starting\n",
		"build/2_Run tests.txt":  "FAIL\n",
	}))

	failedOnly, err := c.JobLog(context.Background(), "kukv/octoscope", 61, true)
	if err != nil {
		t.Fatalf("JobLog failedOnly: %v", err)
	}
	whole, err := c.JobLog(context.Background(), "kukv/octoscope", 61, false)
	if err != nil {
		t.Fatalf("JobLog: %v", err)
	}
	if len(failedOnly) != 1 || len(whole) != 2 {
		t.Errorf("lines = %d failed-only and %d whole, want 1 and 2", len(failedOnly), len(whole))
	}
}

// Two jobs are two logs. A key that left the job out would show the first
// job's log for every job opened after it.
func TestAnotherJobIsNotAnsweredWithTheFirstJobsLog(t *testing.T) {
	t.Parallel()

	c, _ := serveREST(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/actions/runs/7/logs"):
			_, _ = w.Write(zipOf(t, map[string]string{
				"0_build.txt": "built\n",
				"1_lint.txt":  "linted\n",
			}))
		case strings.HasSuffix(r.URL.Path, "/actions/jobs/62"):
			_, _ = io.WriteString(w, `{"id": 62, "run_id": 7, "name": "lint", "status": "completed", "conclusion": "failure"}`)
		default:
			_, _ = io.WriteString(w, `{"id": 61, "run_id": 7, "name": "build", "status": "completed", "conclusion": "failure"}`)
		}
	})

	if _, err := c.JobLog(context.Background(), "kukv/octoscope", 61, false); err != nil {
		t.Fatalf("JobLog 61: %v", err)
	}
	lines, err := c.JobLog(context.Background(), "kukv/octoscope", 62, false)
	if err != nil {
		t.Fatalf("JobLog 62: %v", err)
	}
	if len(lines) != 1 || lines[0].Text != "linted" {
		t.Errorf("lines = %+v, want job 62's own log", lines)
	}
}

// A job that has not finished has no log yet, and it will have one later.
// Remembering the refusal would keep refusing after the job finished.
func TestAJobStillRunningIsAskedAboutAgain(t *testing.T) {
	t.Parallel()

	var finished atomic.Bool
	archive := zipOf(t, map[string]string{"0_build.txt": "done\n"})
	c, _ := serveREST(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/logs"):
			_, _ = w.Write(archive)
		case finished.Load():
			_, _ = io.WriteString(w, `{"id": 61, "run_id": 7, "name": "build", "status": "completed", "conclusion": "failure"}`)
		default:
			_, _ = io.WriteString(w, `{"id": 61, "run_id": 7, "name": "build", "status": "in_progress"}`)
		}
	})

	if _, err := c.JobLog(context.Background(), "kukv/octoscope", 61, false); err == nil {
		t.Fatal("JobLog: want an error for a job that has not finished")
	}
	finished.Store(true)
	lines, err := c.JobLog(context.Background(), "kukv/octoscope", 61, false)
	if err != nil {
		t.Fatalf("JobLog after the job finished: %v", err)
	}
	if len(lines) != 1 || lines[0].Text != "done" {
		t.Errorf("lines = %+v, want the finished job's log", lines)
	}
}

// A fetch that failed says nothing about the log. Remembering it would leave
// the error on the screen for as long as octoscope runs.
func TestAFailedFetchIsNotRemembered(t *testing.T) {
	t.Parallel()

	var archiveUp atomic.Bool
	archive := zipOf(t, map[string]string{"0_build.txt": "done\n"})
	c, _ := serveREST(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/logs") {
			if !archiveUp.Load() {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"message": "Not Found"}`)
				return
			}
			_, _ = w.Write(archive)
			return
		}
		_, _ = io.WriteString(w, twoStepJob)
	})

	if _, err := c.JobLog(context.Background(), "kukv/octoscope", 61, false); err == nil {
		t.Fatal("JobLog: want an error while the archive is missing")
	}
	archiveUp.Store(true)
	lines, err := c.JobLog(context.Background(), "kukv/octoscope", 61, false)
	if err != nil {
		t.Fatalf("JobLog once the archive is there: %v", err)
	}
	if len(lines) != 1 || lines[0].Text != "done" {
		t.Errorf("lines = %+v, want the log", lines)
	}
}

// The gateway copies what it is handed, but nothing in JobLog's signature
// says the slice is shared. A caller writing to it must not change what the
// next open shows.
func TestWritingToAnAnswerDoesNotChangeTheNextOne(t *testing.T) {
	t.Parallel()

	c, _ := serveJobLog(t, twoStepJob, zipOf(t, map[string]string{
		"build/1_Set up job.txt": "starting\n",
	}))

	first, err := c.JobLog(context.Background(), "kukv/octoscope", 61, false)
	if err != nil {
		t.Fatalf("JobLog: %v", err)
	}
	first[0].Text = "overwritten"

	// The second answer comes out of the cache and the first did not, so
	// each is written to: either one shared with the cache would show here.
	for _, open := range []string{"second", "third"} {
		again, err := c.JobLog(context.Background(), "kukv/octoscope", 61, false)
		if err != nil {
			t.Fatalf("JobLog %s: %v", open, err)
		}
		if again[0].Text != "starting" {
			t.Errorf("%s open text = %q, want %q", open, again[0].Text, "starting")
		}
		again[0].Text = "overwritten"
	}
}

// A passing job's failed steps are no lines at all, and that answer is as
// settled as any other: reopening it must not ask for the job again.
func TestAnEmptyAnswerIsRememberedToo(t *testing.T) {
	t.Parallel()

	c, got := serveREST(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w,
			`{"id": 61, "run_id": 7, "name": "build", "status": "completed", "conclusion": "success"}`)
	})

	for range 2 {
		if _, err := c.JobLog(context.Background(), "kukv/octoscope", 61, true); err != nil {
			t.Fatalf("JobLog: %v", err)
		}
	}
	if len(*got) != 1 {
		t.Errorf("requests = %d, want 1", len(*got))
	}
}

// One log larger than the whole cache is not kept: keeping it would mean
// holding more than the limit says.
func TestALogLargerThanTheCacheIsNotKept(t *testing.T) {
	t.Parallel()

	c, got := serveJobLog(t, twoStepJob, zipOf(t, map[string]string{
		"build/1_Set up job.txt": strings.Repeat("x", 100) + "\n",
	}))
	c.logs.limit = 100

	for range 2 {
		if _, err := c.JobLog(context.Background(), "kukv/octoscope", 61, false); err != nil {
			t.Fatalf("JobLog: %v", err)
		}
	}
	if len(*got) != 4 {
		t.Errorf("requests = %d, want 4: a log past the limit must be fetched each time", len(*got))
	}
}

// A log that does not fit beside the ones already kept pushes them out rather
// than being turned away: the log just opened is the likeliest to be opened
// again.
func TestALogThatDoesNotFitPushesTheOthersOut(t *testing.T) {
	t.Parallel()

	var logs atomic.Int32
	c, _ := serveREST(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/logs"):
			logs.Add(1)
			_, _ = w.Write(zipOf(t, map[string]string{
				"0_build.txt": strings.Repeat("b", 40) + "\n",
				"1_lint.txt":  strings.Repeat("l", 40) + "\n",
			}))
		case strings.HasSuffix(r.URL.Path, "/actions/jobs/62"):
			_, _ = io.WriteString(w, `{"id": 62, "run_id": 7, "name": "lint", "status": "completed", "conclusion": "failure"}`)
		default:
			_, _ = io.WriteString(w, `{"id": 61, "run_id": 7, "name": "build", "status": "completed", "conclusion": "failure"}`)
		}
	})
	// Room for one of the two logs, not for both.
	c.logs.limit = 40 + lineOverhead + 10

	open := func(jobID int64) {
		t.Helper()
		if _, err := c.JobLog(context.Background(), "kukv/octoscope", jobID, false); err != nil {
			t.Fatalf("JobLog %d: %v", jobID, err)
		}
	}
	open(61)
	open(62)
	open(62)
	if n := logs.Load(); n != 2 {
		t.Errorf("archives fetched = %d after reopening the last log, want 2", n)
	}
	open(61)
	if n := logs.Load(); n != 3 {
		t.Errorf("archives fetched = %d after reopening the first log, want 3: it should have been pushed out", n)
	}
}
