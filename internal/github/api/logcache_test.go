package api

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"reflect"
	"testing"

	"github.com/kukv/octoscope/internal/github"
)

// The cache lives as long as the program does. Without a bound, reading
// through a day's runs would keep every archive in memory.
func TestTheLogCacheDropsWhatWasUsedLongestAgo(t *testing.T) {
	third := limitAnswers(t) / 3

	var c logCache
	for _, key := range []string{"a", "b", "c"} {
		c.put(key, make([]byte, third))
	}
	c.get("a")
	c.put("d", make([]byte, third))

	for key, want := range map[string]bool{"a": true, "b": false, "c": true, "d": true} {
		if _, ok := c.get(key); ok != want {
			t.Errorf("%s is cached = %v, want %v", key, ok, want)
		}
	}
}

// Two fetches of one log can be in flight together, and both store it.
// Counting it twice would push out logs there was still room for.
func TestStoringTheSameLogTwiceTakesItsRoomOnce(t *testing.T) {
	third := limitAnswers(t) / 3

	var c logCache
	c.put("a", make([]byte, third))
	for range 3 {
		c.put("b", make([]byte, third))
	}

	if _, ok := c.get("a"); !ok {
		t.Error("a was dropped although both logs fit")
	}
}

const (
	runArchivePath = "/repos/kukv/octoscope/actions/runs/7/logs"
	ownLogPath     = "/repos/kukv/octoscope/actions/jobs/61/logs"
)

// serveAnswers serves each path the body it has in answers at the moment it
// is asked, so a test can change what GitHub says between two openings. A
// path with no answer is a 404.
func serveAnswers(t *testing.T, answers map[string]string) (*Client, func(path string) int) {
	t.Helper()

	c, got := serveREST(t, func(w http.ResponseWriter, r *http.Request) {
		body, ok := answers[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			body = `{"message": "Not Found"}`
		}
		_, _ = io.WriteString(w, body)
	})
	return c, func(path string) int {
		n := 0
		for _, r := range *got {
			if r.URL.Path == path {
				n++
			}
		}
		return n
	}
}

func openLog(t *testing.T, c *Client, jobID int64, failedOnly bool) []github.LogLine {
	t.Helper()

	lines, err := c.JobLog(context.Background(), "kukv/octoscope", jobID, failedOnly)
	if err != nil {
		t.Fatalf("JobLog(%d, failedOnly=%v): %v", jobID, failedOnly, err)
	}
	return lines
}

func TestReopeningAJobsLogShowsTheSameLinesWithoutFetchingItAgain(t *testing.T) {
	t.Parallel()

	c, count := serveAnswers(t, map[string]string{
		"/repos/kukv/octoscope/actions/jobs/61": twoStepJob,
		runArchivePath: string(zipOf(t, map[string]string{
			"build/1_Set up job.txt": "2026-09-07T09:15:20.0000000Z starting\n",
			"build/2_Run tests.txt":  "2026-09-07T09:15:22.0000000Z FAIL\n",
		})),
	})

	first := openLog(t, c, 61, false)
	if len(first) != 2 {
		t.Fatalf("lines = %+v, want 2", first)
	}
	if again := openLog(t, c, 61, false); !reflect.DeepEqual(again, first) {
		t.Errorf("reopened = %+v, want %+v", again, first)
	}
	// What is kept is the whole archive, so narrowing to the failed steps
	// still has to happen on every read.
	if failedLines := openLog(t, c, 61, true); len(failedLines) != 1 || failedLines[0].Step != "Run tests" {
		t.Errorf("failed only = %+v, want the failed step alone", failedLines)
	}
	if n := count(runArchivePath); n != 1 {
		t.Errorf("archive requests = %d, want 1", n)
	}
}

// One archive holds every job of the run, which is what makes it worth
// fetching whole: going down the list of checks costs one download.
func TestAnotherJobOfTheSameRunIsReadFromTheSameArchive(t *testing.T) {
	t.Parallel()

	c, count := serveAnswers(t, map[string]string{
		"/repos/kukv/octoscope/actions/jobs/61": twoStepJob,
		"/repos/kukv/octoscope/actions/jobs/62": `{"id": 62, "run_id": 7, "name": "lint", "status": "completed",
			"conclusion": "failure", "steps": [{"name": "Lint", "number": 1, "conclusion": "failure"}]}`,
		runArchivePath: string(zipOf(t, map[string]string{
			"build/2_Run tests.txt": "FAIL\n",
			"lint/1_Lint.txt":       "unused variable\n",
		})),
	})

	openLog(t, c, 61, false)
	if lines := openLog(t, c, 62, false); len(lines) != 1 || lines[0].Text != "unused variable" {
		t.Errorf("lines = %+v, want the other job's own", lines)
	}
	if n := count(runArchivePath); n != 1 {
		t.Errorf("archive requests = %d, want 1", n)
	}
}

// A rerun keeps the run's id and replaces its archive. Cached under the id
// alone, the log from before the rerun would be shown for good.
func TestARerunsLogIsFetchedRatherThanReadFromTheAttemptBeforeIt(t *testing.T) {
	t.Parallel()

	answers := map[string]string{
		"/repos/kukv/octoscope/actions/jobs/61": `{"id": 61, "run_id": 7, "run_attempt": 1, "name": "build",
			"status": "completed", "conclusion": "failure"}`,
		"/repos/kukv/octoscope/actions/jobs/71": `{"id": 71, "run_id": 7, "run_attempt": 2, "name": "build",
			"status": "completed", "conclusion": "success"}`,
		runArchivePath: string(zipOf(t, map[string]string{"0_build.txt": "FAIL\n"})),
	}
	c, _ := serveAnswers(t, answers)
	openLog(t, c, 61, false)

	answers[runArchivePath] = string(zipOf(t, map[string]string{"0_build.txt": "ok\n"}))
	if lines := openLog(t, c, 71, false); len(lines) != 1 || lines[0].Text != "ok" {
		t.Errorf("lines = %+v, want the rerun's", lines)
	}
}

// While a rerun is going, GitHub answers with an archive that has nothing in
// it, even for the jobs that have finished. Keeping that one would leave those
// jobs without step names after the run is done.
func TestTheEmptyArchiveOfARunStillGoingIsNotKept(t *testing.T) {
	t.Parallel()

	answers := map[string]string{
		"/repos/kukv/octoscope/actions/jobs/61": twoStepJob,
		ownLogPath:                              "FAIL\n",
		runArchivePath:                          string(zipOf(t, nil)),
	}
	c, _ := serveAnswers(t, answers)
	if lines := openLog(t, c, 61, false); len(lines) != 1 || lines[0].Step != github.UnknownStep {
		t.Fatalf("lines = %+v, want the job's own log while the run is going", lines)
	}

	answers[runArchivePath] = string(zipOf(t, map[string]string{"build/2_Run tests.txt": "FAIL\n"}))
	if lines := openLog(t, c, 61, false); len(lines) != 1 || lines[0].Step != "Run tests" {
		t.Errorf("lines = %+v, want the step names the finished run's archive has", lines)
	}
}

// Rerunning one job gives the others new ids but leaves them out of the new
// archive, so their logs only ever come from the job's own endpoint.
func TestReopeningAJobItsArchiveLeavesOutFetchesNothingAgain(t *testing.T) {
	t.Parallel()

	c, count := serveAnswers(t, map[string]string{
		"/repos/kukv/octoscope/actions/jobs/61": twoStepJob,
		ownLogPath:                              "FAIL\n",
		runArchivePath:                          string(zipOf(t, map[string]string{"0_other job.txt": "not this one\n"})),
	})

	first := openLog(t, c, 61, false)
	if again := openLog(t, c, 61, false); !reflect.DeepEqual(again, first) {
		t.Errorf("reopened = %+v, want %+v", again, first)
	}
	if n := count(runArchivePath); n != 1 {
		t.Errorf("archive requests = %d, want 1", n)
	}
	if n := count(ownLogPath); n != 1 {
		t.Errorf("job log requests = %d, want 1", n)
	}
}

// A failure is worth asking again about. Keeping the answer would leave the
// log unreadable until the program is restarted.
func TestALogThatCouldNotBeReadIsFetchedAgain(t *testing.T) {
	t.Parallel()

	archive := string(zipOf(t, map[string]string{"build/2_Run tests.txt": "FAIL\n"}))
	for _, tc := range []struct {
		name           string
		broken, mended map[string]string
	}{
		{"archive is gone", nil, map[string]string{runArchivePath: archive}},
		{
			"archive is not a zip",
			map[string]string{runArchivePath: "this is not an archive"},
			map[string]string{runArchivePath: archive},
		},
		{
			"job's own log is gone",
			map[string]string{runArchivePath: string(zipOf(t, nil))},
			map[string]string{ownLogPath: "FAIL\n"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			answers := map[string]string{"/repos/kukv/octoscope/actions/jobs/61": twoStepJob}
			maps.Copy(answers, tc.broken)
			c, _ := serveAnswers(t, answers)
			if _, err := c.JobLog(context.Background(), "kukv/octoscope", 61, false); err == nil {
				t.Fatal("JobLog: want an error")
			}

			maps.Copy(answers, tc.mended)
			if lines := openLog(t, c, 61, false); len(lines) != 1 || lines[0].Text != "FAIL" {
				t.Errorf("lines = %+v, want the log once it can be read", lines)
			}
		})
	}
}

// Misread, every attempt would be attempt 0 and a rerun would show the log
// from before it. The job JSON above is this file's own; this one is GitHub's.
func TestARecordedJobSaysWhichAttemptItBelongsTo(t *testing.T) {
	t.Parallel()

	recorded, err := os.ReadFile("testdata/job.json")
	if err != nil {
		t.Fatalf("read the recorded job: %v", err)
	}
	var j job
	if err := json.Unmarshal(recorded, &j); err != nil {
		t.Fatalf("decode the recorded job: %v", err)
	}
	if j.RunAttempt != 1 {
		t.Errorf("RunAttempt = %d, want 1", j.RunAttempt)
	}
}
