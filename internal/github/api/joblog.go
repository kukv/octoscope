package api

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/kukv/octoscope/internal/github"
)

// jobNameLimit is how many UTF-16 code units of a job's name the server keeps
// when it builds the zip. The limit is there to stay under a zip path length
// limit, and it counts the way the server's runtime counts: a character
// outside the basic plane takes two.
const jobNameLimit = 90

// logFileName is what a job is called inside the log archive. The server drops
// the characters it cannot put in a path and cuts the rest short, so a job's
// own name does not find its entry.
func logFileName(jobName string) string {
	name := strings.ReplaceAll(jobName, "/", "")
	name = strings.ReplaceAll(name, ":", "")
	if units := utf16.Encode([]rune(name)); len(units) > jobNameLimit {
		name = string(utf16.Decode(units[:jobNameLimit]))
	}
	return strings.TrimSpace(name)
}

// sgr is a colour code: ESC [, parameters, m. The runner puts one around
// every command it echoes.
var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

// sanitizeControls replaces the control characters a log line may carry with
// caret notation. A log is output from somewhere else that ends up on this
// terminal, and an escape character in it would be acted on rather than shown.
// Tab, newline, vertical tab and carriage return are left alone: they are how
// the runner lays output out, and so is delete, which gh leaves alone too.
//
// A colour code goes altogether rather than into caret notation: on every
// command line the runner echoes, it is only noise. The cli backend drops the
// caret form gh hands it the same way.
func sanitizeControls(line string) string {
	line = sgr.ReplaceAllString(line, "")
	var b strings.Builder
	for _, r := range line {
		if c, ok := caret(r); ok {
			b.WriteString(c)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// jobLogLines reads the job's log out of the run's archive. GitHub builds one
// zip per run, so a single job's log is a matter of finding its entries in it.
//
// The order is the one gh reads in: per-step entries when the archive has any,
// the job's whole log when it does not, and the job's own endpoint when the
// archive names neither. An archive that cannot be fetched or read at all is
// an error rather than a fourth case: gh stops there too, and answering with
// the job endpoint would hide a failure behind a log with no step names.
//
// The archive is worth its size over the job's own endpoint because only it
// has step names. GitHub takes the per-step entries out some time after the
// run, so a fresh run's archive has them and an older one's may not.
func (c *Client) jobLogLines(ctx context.Context, repo string, j job, failedOnly bool) ([]github.LogLine, error) {
	path := fmt.Sprintf("repos/%s/actions/runs/%d/logs", repo, j.RunID)
	// A rerun keeps the run's id and replaces what this path answers.
	key := fmt.Sprintf("%s attempt %d", path, j.RunAttempt)
	archive, cached := c.logs.get(key)
	if !cached {
		var err error
		if archive, err = c.read(ctx, path, ""); err != nil {
			return nil, err
		}
	}
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("read the run's log archive: %w", err)
	}
	// While a rerun is going the answer is an archive with nothing in it. The
	// real one takes its place when the run is done.
	if !cached && len(zr.File) > 0 {
		c.logs.put(key, archive)
	}

	lines, ok, err := stepLines(zr, j, failedOnly)
	if err != nil {
		return nil, err
	}
	if ok {
		return lines, nil
	}
	if f := match(zr, wholeJobPattern(j.Name)); f != nil {
		return readEntry(f, github.UnknownStep)
	}
	return c.wholeJobLog(ctx, repo, j)
}

// stepLines reads one entry per step. ok is false when the archive has no
// per-step entry for this job at all, which is the caller's signal to fall
// back rather than to show an empty log.
func stepLines(zr *zip.Reader, j job, failedOnly bool) (lines []github.LogLine, ok bool, err error) {
	steps := slices.Clone(j.Steps)
	slices.SortFunc(steps, func(a, b jobStep) int { return a.Number - b.Number })

	dir := logFileName(j.Name)
	for _, s := range steps {
		f := match(zr, stepPattern(dir, s.Number))
		if f == nil {
			continue
		}
		ok = true
		if failedOnly && !failed(s.Conclusion) {
			continue
		}
		// s.Name is GitHub's step name, unsanitized; gh's cli backend gets its
		// step name through gh's own asciisanitizer, so this call keeps the
		// two backends showing the same thing for a step name that carries a
		// control character, the way sanitizeControls already does for Text.
		entry, entryErr := readEntry(f, sanitizeControls(s.Name))
		if entryErr != nil {
			return nil, false, entryErr
		}
		lines = append(lines, entry...)
	}
	return lines, ok, nil
}

// wholeJobLog reads the job's own log endpoint, which answers with plain text
// rather than an archive. There are no step boundaries in it.
//
// Only a completed job gets here, and rerunning one makes a job with another
// id, so what this path answers does not change.
func (c *Client) wholeJobLog(ctx context.Context, repo string, j job) ([]github.LogLine, error) {
	path := fmt.Sprintf("repos/%s/actions/jobs/%d/logs", repo, j.ID)
	body, cached := c.logs.get(path)
	if !cached {
		var err error
		if body, err = c.read(ctx, path, ""); err != nil {
			return nil, err
		}
		c.logs.put(path, body)
	}
	return logLines(string(body), github.UnknownStep), nil
}

func readEntry(f *zip.File, step string) ([]github.LogLine, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("read log entry %s: %w", f.Name, err)
	}
	defer func() { _ = rc.Close() }()
	body, err := readLimited(rc)
	if err != nil {
		return nil, fmt.Errorf("read log entry %s: %w", f.Name, err)
	}
	return logLines(string(body), step), nil
}

// logLines splits one entry into the lines the screen shows. A blank line in
// the middle of a log is kept: gh prints one for it too, and dropping it here
// would put a shorter log on the screen than the cli backend shows.
//
// An entry with nothing in it is no lines at all, which is why the empty body
// is answered before the split: splitting "" yields one empty line.
func logLines(body, step string) []github.LogLine {
	if body == "" {
		return nil
	}
	var lines []github.LogLine
	for _, raw := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		lines = append(lines, github.ParseLogLine(step, sanitizeControls(strings.TrimSuffix(raw, "\r"))))
	}
	return lines
}

// stepPattern is where a step's output sits: under the job's directory, named
// after the step's number and the step's own name. The name after the number
// is the server's, not ours, so only the number is matched.
func stepPattern(dir string, number int) *regexp.Regexp {
	return regexp.MustCompile(fmt.Sprintf(`^%s/%d_.*\.txt$`, regexp.QuoteMeta(dir), number))
}

// wholeJobPattern is the top-level entry holding one job's entire log. The
// number in front is an ordinal that says nothing about which job it is, and
// the older Actions service puts a negative job id there instead.
func wholeJobPattern(jobName string) *regexp.Regexp {
	return regexp.MustCompile(fmt.Sprintf(`^-?\d+_%s\.txt$`, regexp.QuoteMeta(logFileName(jobName))))
}

func match(zr *zip.Reader, re *regexp.Regexp) *zip.File {
	for _, f := range zr.File {
		if re.MatchString(f.Name) {
			return f
		}
	}
	return nil
}
