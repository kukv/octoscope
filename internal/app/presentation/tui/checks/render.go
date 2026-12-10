package checks

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/app/presentation/tui/icon"
	"github.com/kukv/octoscope/internal/app/presentation/tui/layout"
	"github.com/kukv/octoscope/internal/app/presentation/tui/theme"
	"github.com/kukv/octoscope/internal/i18n"
)

const (
	// headerHeight is the title line, the summary line and the heading rule
	// under them.
	headerHeight = 3

	// keyBarHeight is the single line at the bottom of the screen.
	keyBarHeight = 1

	// listWidth is the check list's fixed width, matching the diff view's
	// own sidebar.
	listWidth = 22
)

func (m Model) View() string {
	if m.width <= 0 {
		return ""
	}
	if m.loading {
		return layout.Clip(m.spin.View()+" "+i18n.T("checks.loading"), m.width)
	}

	lines := append(m.header(), m.body()...)
	if m.errText != "" {
		lines = append(lines, m.errLine())
	}
	if m.notice != "" {
		lines = append(lines, m.noticeLine())
	}
	if m.declined != "" {
		lines = append(lines, m.declinedLine())
	}
	if m.mode == modeRerun {
		lines = append(lines, m.rerunLines()...)
	}
	return strings.Join(append(lines, m.keyBar()), "\n")
}

func (m Model) keyBar() string {
	hints := m.Hints()
	if len(hints) == 0 {
		return ""
	}
	return theme.Dim().Render(layout.FitKeyBar(hints, i18n.T("footer.help"), m.width))
}

// Hints is the checks view's key bar, most important hint first. esc is
// first because layout.FitKeyBar never drops it: it is the only way out of
// the view; in the rerun popup it is the popup's own way out.
func (m Model) Hints() []string {
	if m.mode == modeRerun {
		if m.rerunPhase == rerunWorking {
			return nil // every key is swallowed until GitHub answers
		}
		return []string{
			i18n.T("footer.checks.rerun_cancel"),
			i18n.T("footer.checks.rerun_scope"),
			i18n.T("footer.checks.rerun_send"),
		}
	}
	return []string{
		i18n.T("footer.checks.esc"),
		i18n.T("footer.checks.move"),
		i18n.T("footer.checks.log"),
		i18n.T("footer.checks.full"),
		i18n.T("footer.checks.rerun"),
		i18n.T("footer.checks.pane"),
		i18n.T("footer.checks.open"),
		i18n.T("footer.checks.refresh"),
	}
}

// header draws the pull request's own name and number, and beneath it the
// summary of what is wrong. The run number is left out here: with several
// workflows on screen there is no single run it could name (it is drawn on
// each workflow's own heading instead).
func (m Model) header() []string {
	title := fmt.Sprintf("%s #%d", m.ref.Repo, m.ref.Number)
	return []string{
		layout.Clip(theme.Title().Render(title), m.width),
		layout.Clip(m.summaryLine(), m.width),
		m.headingLine(),
	}
}

func (m Model) summaryLine() string {
	if !m.loaded {
		return ""
	}
	return theme.Dim().Render(i18n.Tf("checks.summary", map[string]any{
		"Failing": m.checks.Failed,
		"Running": m.checks.Running,
	}))
}

// headingLine draws the rule under the header, with the list's own heading
// on the left and the log pane's current mode -- failed steps or full log --
// where the divider crosses into it.
func (m Model) headingLine() string {
	left := layout.Fill(theme.Heading().Render(i18n.T("checks.title")), listWidth)
	div := theme.Rule().Render("│")
	label := theme.Heading().Render(m.logModeLabel())
	rest := max(m.width-listWidth-ansi.StringWidth(div)-ansi.StringWidth(label), 0)
	return layout.Clip(left+div+label+theme.Rule().Render(strings.Repeat("─", rest)), m.width)
}

func (m Model) logModeLabel() string {
	if m.wholeJob {
		return i18n.T("checks.log_whole_job")
	}
	if m.failedOnly {
		return i18n.T("checks.log_failed_only")
	}
	return i18n.T("checks.log_full")
}

func (m Model) errLine() string {
	text := theme.Error().Render(i18n.T("common.error_prefix")) + singleLine(m.errText)
	return layout.Clip(text, m.width)
}

func (m Model) errHeight() int {
	if m.errText != "" {
		return 1
	}
	return 0
}

func (m Model) noticeLine() string {
	text := i18n.T("notice.fetch_failed") + " · " + layout.OneLine(m.notice)
	return theme.Error().Render(layout.Notice(text, m.width))
}

func (m Model) noticeHeight() int {
	if m.notice != "" {
		return 1
	}
	return 0
}

func (m Model) declinedLine() string {
	return layout.Clip(theme.Dim().Render(m.declined), m.width)
}

func (m Model) declinedHeight() int {
	if m.declined != "" {
		return 1
	}
	return 0
}

// rerunLines draws the rerun popup: a blank separator, the title naming the
// workflow, the two scopes with the selected one picked out, and either a
// failed send's error or the spinner while it is in flight.
func (m Model) rerunLines() []string {
	title := i18n.Tf("checks.rerun_title", map[string]any{"Workflow": m.rerunWorkflow})
	lines := []string{
		"",
		layout.Clip(theme.Title().Render(title), m.width),
		layout.Clip(m.rerunOption(domain.RerunFailed, i18n.T("checks.rerun_failed_only")), m.width),
		layout.Clip(m.rerunOption(domain.RerunAll, i18n.T("checks.rerun_all")), m.width),
	}
	switch {
	case m.errText != "":
		lines = append(lines, layout.Clip(theme.Error().Render(i18n.T("common.error_prefix"))+singleLine(m.errText), m.width))
	case m.rerunPhase == rerunWorking:
		lines = append(lines, layout.Clip(m.spin.View()+" "+i18n.T("confirm.working"), m.width))
	}
	return lines
}

func (m Model) rerunOption(scope domain.RerunScope, text string) string {
	if scope == m.rerunScope {
		return theme.SelectedLine(text)
	}
	return text
}

// rerunHeight is what rerunLines takes, out of the pane's height budget the
// same way declinedHeight is, so the popup never pushes the key bar off the
// bottom.
func (m Model) rerunHeight() int {
	if m.mode != modeRerun {
		return 0
	}
	h := 4
	if m.errText != "" || m.rerunPhase == rerunWorking {
		h++
	}
	return h
}

// paneHeight is what is left for the two panes once the header, the key bar
// and the footer lines have been paid for.
func (m Model) paneHeight() int {
	if m.height <= 0 {
		return 0
	}
	return max(m.height-headerHeight-keyBarHeight-m.errHeight()-m.noticeHeight()-m.declinedHeight()-m.rerunHeight(), 1)
}

// body lays the check list and the log pane side by side, the way the diff
// view lays its sidebar and its own pane out.
func (m Model) body() []string {
	h := m.paneHeight()
	left := m.visibleRows()
	right := m.visibleLogRows()
	div := theme.Rule().Render("│")
	lines := make([]string, h)
	for i := range lines {
		l := ""
		if i < len(left) {
			l = left[i]
		}
		r := ""
		if i < len(right) {
			r = right[i]
		}
		lines[i] = layout.Fill(l, listWidth) + div + r
	}
	return lines
}

// visibleRows flattens the ordered checks into drawn lines, from top for
// paneHeight of them.
func (m Model) visibleRows() []string {
	lines := m.allRows()
	end := min(m.top+m.paneHeight(), len(lines))
	start := min(m.top, len(lines))
	return lines[start:end]
}

// allRows builds every line the list would draw, ungated by scrolling: the
// workflow headings and one line per check.
func (m Model) allRows() []string {
	if !m.loaded {
		return nil
	}
	if len(m.order) == 0 {
		return []string{layout.Clip(theme.Dim().Render(i18n.T("checks.none")), listWidth)}
	}
	var lines []string
	for i, r := range m.order {
		if m.hasHeading(i) {
			lines = append(lines, layout.Clip(theme.Heading().Render(m.workflowTitle(r)), listWidth))
		}
		lines = append(lines, m.checkLine(r, i == m.row))
	}
	return lines
}

// hasHeading reports whether the list draws a heading above order[i].
// arrange keeps the checks of one workflow together and the checks with no
// run of their own last, so the row before is enough to tell a new group
// from a continuing one.
func (m Model) hasHeading(i int) bool {
	r := m.order[i]
	if i == 0 {
		return true
	}
	prev := m.order[i-1]
	if !hasWorkflow(r) {
		// The first of them opens the group; the rest continue it.
		return hasWorkflow(prev)
	}
	return prev.Workflow != r.Workflow
}

// cursorLine is which line of allRows the cursor sits on: its row plus every
// heading drawn at or above it.
func (m Model) cursorLine() int {
	line := m.row
	for i := 0; i <= m.row && i < len(m.order); i++ {
		if m.hasHeading(i) {
			line++
		}
	}
	return line
}

// workflowTitle names the group a check belongs to. A check with no workflow
// run behind it has no name to take, so they share one heading.
func (m Model) workflowTitle(r domain.CheckRun) string {
	if !hasWorkflow(r) {
		return i18n.T("checks.other")
	}
	if r.RunNumber > 0 {
		return fmt.Sprintf("%s #%d", r.Workflow, r.RunNumber)
	}
	return r.Workflow
}

// checkLine draws one check: its glyph, its name and, once it has one, how
// long it took. It is highlighted only while the cursor acts on the list --
// once the log pane has focus the row it points at stays plain.
func (m Model) checkLine(r domain.CheckRun, cursor bool) string {
	text := "  " + icon.Check(r.State) + " " + r.Name
	// A cut duration reads as a shorter one rather than as a cut one, so a
	// name that leaves no room for it is drawn without it.
	if d := r.Duration(); d > 0 {
		if withDuration := text + "  " + minSec(d); ansi.StringWidth(withDuration) <= listWidth {
			text = withDuration
		}
	}
	if cursor && m.pane == paneList {
		return theme.SelectedLine(layout.Fill(text, listWidth))
	}
	return theme.Check(r.State).Render(layout.Clip(text, listWidth))
}

// minSec formats a duration as m:ss, the same shape the design's mockup
// draws checks with ("2m14s" there is display-only; the on-screen form
// drops the letters).
func minSec(d time.Duration) string {
	total := int(d.Seconds())
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

// logWidth is what is left for the log pane once the list and the divider
// between them have been paid for.
func (m Model) logWidth() int {
	return max(m.width-listWidth-1, 0)
}

// visibleLogRows cuts the log's rows to what is on screen: vertically from
// logRow for paneHeight of them, and horizontally from hscroll for the log
// pane's own width. The cut, not a wrap, is what keeps a long line from
// spilling into extra rows and shifting everything under it down.
func (m Model) visibleLogRows() []string {
	rows := m.logRows()
	end := min(m.logRow+m.paneHeight(), len(rows))
	start := min(m.logRow, len(rows))
	rows = rows[start:end]
	width := m.logWidth()
	lines := make([]string, len(rows))
	for i, r := range rows {
		lines[i] = ansi.Cut(r, m.hscroll, m.hscroll+width)
	}
	return lines
}

// logRows is every line the log pane would draw, ungated by scrolling. The
// log's own lines were built when it arrived (buildLogLines) and are fixed
// until it arrives again; what is left here is the three states that have
// no log to draw, and each depends on state that can change on any Update
// -- the spinner's frame changes on every tick, the fastest of the three.
func (m Model) logRows() []string {
	if m.logPhase == phaseLoading {
		return []string{m.spin.View() + " " + i18n.T("checks.log_loading")}
	}
	if len(m.log) == 0 {
		if m.logJob != "" && m.logJob == m.selectedJob() {
			if m.failedOnly {
				return []string{theme.Dim().Render(i18n.T("checks.log_empty_failed"))}
			}
			return []string{theme.Dim().Render(i18n.T("checks.log_empty_full"))}
		}
		return nil
	}
	return m.logLines
}

// buildLogLines draws a job's log as rows: a heading per step and the
// step's own lines under it. A line with no step named gets no heading:
// there is nothing to head it with. A continuation line has no timestamp of
// its own (LogLine.Time is zero), so only a stamped line gets one drawn in
// front of it.
func buildLogLines(log []domain.LogLine) []string {
	var lines []string
	last := ""
	first := true
	for _, l := range log {
		if (first || l.Step != last) && l.Step != "" {
			lines = append(lines, theme.Heading().Render(l.Step))
		}
		last = l.Step
		first = false
		text := expandTabs(l.Text)
		if !l.Time.IsZero() {
			text = l.Time.Format("15:04:05") + "  " + text
		}
		lines = append(lines, text)
	}
	return lines
}

// tabWidth is how many columns expandTabs turns a tab into, the same as the
// diff view's.
const tabWidth = 4

// expandTabs replaces a literal tab with spaces. ansi measures a tab as zero
// columns wide, so a log line laid out with tabs (go test's results) would
// draw its words run together.
func expandTabs(s string) string { return strings.ReplaceAll(s, "\t", strings.Repeat(" ", tabWidth)) }

// singleLine folds an error's body onto one row, the same way the diff
// view's does: a multi-line message would draw as extra visual rows and
// shift everything under it down.
func singleLine(s string) string { return strings.Join(strings.Fields(s), " ") }
