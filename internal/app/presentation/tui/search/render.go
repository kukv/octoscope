package search

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/app/presentation/tui/icon"
	"github.com/kukv/octoscope/internal/app/presentation/tui/layout"
	"github.com/kukv/octoscope/internal/app/presentation/tui/theme"
	"github.com/kukv/octoscope/internal/i18n"
)

// The panes and the result table's columns, in display columns: the filter
// names sit in a ten-column field, with the results beside them.
const (
	filterPaneWidth = 30
	paneRule        = 1
	filterNameWidth = 10

	// minPaneWidth is where the filter pane folds away: under it there is
	// not enough room for both an eight-row field list and a readable table.
	minPaneWidth = 100

	stateColumn  = 2
	repoColumn   = 16
	numberColumn = 6
	ageColumn    = 8

	// promptCols is the "> " textinput draws in front of what is typed
	// (internal/app/presentation/tui/dialog uses the same figure for the same reason).
	promptCols = 2

	// cursorCol is the extra column textinput reserves after the typed text
	// for its cursor cell, on top of promptCols -- it is there even on an
	// empty value, so a field sized to promptCols alone still overflows by
	// one column once its own SetWidth is added to a row built around it.
	cursorCol = 1

	// queryRowHeight is the query line and the blank line under it;
	// footerHeight is the blank line and the key bar.
	queryRowHeight = 2
	footerHeight   = 2

	// searchCap is what one search asks GitHub for. A page of exactly this
	// many may have been cut short.
	searchCap = 50
)

func (m Model) View() string {
	if m.width <= 0 {
		// The root routes keys to this tab before the first size arrives, so
		// whatever a key has just changed -- a typed query, a picked saved
		// one -- must show without a width to lay the rest of the screen out
		// against.
		if m.mode == modePicker {
			return m.pickerView()
		}
		return m.queryRow()
	}
	if m.mode == modePicker {
		lines := []string{m.pickerView()}
		if m.notice != "" {
			lines = append(lines, theme.Error().Render(layout.Notice(m.notice, m.width)))
		}
		return strings.Join(append(lines, m.keyBar()), "\n")
	}
	lines := []string{m.queryRow(), ""}
	if m.paneCols() > 0 {
		lines = append(lines, layout.JoinPanes(m.filterPane(), m.resultPane(), filterPaneWidth)...)
	} else {
		lines = append(lines, m.resultPane()...)
	}
	lines = append(lines, "")
	if m.notice != "" {
		lines = append(lines, theme.Error().Render(layout.Notice(m.notice, m.width)))
	}
	return strings.Join(append(lines, m.keyBar()), "\n")
}

// paneCols is how much of the terminal the filter pane takes, rule
// included. Zero means it is folded away and the results take the whole
// width.
func (m Model) paneCols() int {
	if m.width < minPaneWidth {
		return 0
	}
	return filterPaneWidth + paneRule
}

// resultWidth is what is left for the result pane once the filter pane has
// taken its share.
func (m Model) resultWidth() int {
	return max(m.width-m.paneCols(), 1)
}

// queryRow is the raw query above the panes, with the count of what it
// found at the right edge. While the raw editor is open it draws the field
// itself instead, with no count: what it will find is not known until enter
// runs it.
func (m Model) queryRow() string {
	switch m.mode {
	case modeRaw:
		line := "q " + m.input.View()
		if m.width <= 0 {
			return line
		}
		return layout.Clip(line, m.width)
	case modeName:
		line := i18n.T("search.save_prompt") + " " + m.input.View()
		if m.width <= 0 {
			return line
		}
		return layout.Clip(line, m.width)
	}
	query := m.query()
	left := "q " + theme.Dim().Render(query)
	if m.width <= 0 {
		return left
	}
	count := m.countText()
	room := max(m.width-ansi.StringWidth(count), 0)
	return layout.Pad(left, room) + count
}

// countText is what the query row says it found: the exact count, or
// search.result_count_capped once a full page may have been cut short
// ("50+ results" is not a real quantity to pluralize on, so it has its own
// message rather than one built from search.result_count's pieces).
func (m Model) countText() string {
	if len(m.items) >= searchCap {
		return i18n.Tf("search.result_count_capped", map[string]any{"Count": searchCap})
	}
	return i18n.Tn("search.result_count", len(m.items))
}

// countBadge is the same count, without the translated words: the result
// pane already names itself "Results", so repeating "results" there would
// read as "Results 2 results". "50+" needs no catalog lookup either, since
// digits and "+" mean the same thing in every language.
func (m Model) countBadge() string {
	if len(m.items) >= searchCap {
		return fmt.Sprintf("%d+", searchCap)
	}
	return strconv.Itoa(len(m.items))
}

func (m Model) keyBar() string {
	return theme.Dim().Render(layout.FitKeyBar(m.Hints(), m.keyBarHelp(), m.width))
}

// keyBarHelp is the help hint, left off while the view takes text: ? would
// type rather than open help.
func (m Model) keyBarHelp() string {
	if m.Capturing() {
		return ""
	}
	return i18n.T("footer.help")
}

// Hints is the key bar for whichever pane has the focus, most
// important first. h/l cross between them, so each side names the other.
//
// While a field or the raw editor is open, every other key types into it
// (.claude/rules/tui.md: mode, not a bool, decides what is drawn), so the
// bar names only the way out and the way to confirm. esc leads because
// FitKeyBar never drops the first hint: it is the only way out.
func (m Model) Hints() []string {
	if m.mode == modePicker {
		return []string{
			i18n.T("footer.search.cancel"),
			i18n.T("footer.search.apply"),
			i18n.T("footer.search.remove"),
			i18n.T("footer.search.move"),
		}
	}
	if m.Capturing() {
		hints := []string{i18n.T("footer.search.cancel"), i18n.T("footer.search.apply")}
		if m.mode == modeField && len(m.candidates()) > 0 {
			hints = append(hints, i18n.T("footer.search.pick"))
		}
		return hints
	}
	if m.pane == paneResults {
		hints := []string{i18n.T("footer.search.move"), i18n.T("footer.search.open")}
		if m.paneCols() > 0 {
			hints = append(hints, i18n.T("footer.search.back"))
		}
		return append(hints,
			i18n.T("footer.search.diff"),
			i18n.T("footer.search.web"),
			i18n.T("footer.search.raw"),
			i18n.T("footer.search.save"),
			i18n.T("footer.search.refresh"),
			i18n.T("footer.search.quit"),
			i18n.T("footer.search.open_saved"))
	}
	hints := []string{
		i18n.T("footer.search.field"),
		i18n.T("footer.search.cycle"),
		i18n.T("footer.search.edit_field"),
	}
	if m.paneCols() > 0 {
		hints = append(hints, i18n.T("footer.search.results"))
	}
	return append(hints,
		i18n.T("footer.search.raw"),
		i18n.T("footer.search.save"),
		i18n.T("footer.search.refresh"),
		i18n.T("footer.search.quit"),
		i18n.T("footer.search.open_saved"))
}

// filterPane draws the eight filters, one per row: its name in a fixed
// field, then its value. The row under the pane's own cursor is reversed,
// and the whole pane is dimmed while the raw editor holds the query instead:
// the filters are not rebuilt from what is typed there. Under them, the
// repository's labels or authors are offered as chips while the cursor sits
// on the filter they belong to.
func (m Model) filterPane() []string {
	lines := []string{theme.Heading().Render(i18n.T("search.filters"))}
	for id := FilterType; id < filterCount; id++ {
		lines = append(lines, m.filterRow(id))
	}
	if chips := m.candidateChips(); chips != "" {
		lines = append(lines, "", theme.Heading().Render(i18n.T("search.candidates")), chips)
	}
	return lines
}

// chip is one candidate under the filter pane. A login has no colour of its
// own; theme.Badge falls back to its muted style for an empty one.
type chip struct{ name, color string }

// candidates is what the filter under the cursor can be picked from. It is
// empty until the named repository's answer arrives, and once repo: has since
// changed or been cleared: "no repo:, no candidates" applies to what is
// offered as much as to what is fetched, so a cached answer for a repository
// that is no longer named must not still be on screen.
func (m Model) candidates() []chip {
	repo := m.filters.Value(FilterRepo)
	var chips []chip
	switch m.cursor {
	case FilterLabel:
		if m.labelCandidatesRepo != repo {
			return nil
		}
		for _, l := range m.labelCandidates {
			chips = append(chips, chip{name: l.Name, color: l.Color})
		}
	case FilterAuthor:
		if m.authorCandidatesRepo != repo {
			return nil
		}
		for _, u := range m.authorCandidates {
			chips = append(chips, chip{name: u})
		}
	}
	return chips
}

// pickedChip is the candidate the open field names, whether it was picked or
// typed, and -1 when it names none.
func (m Model) pickedChip(chips []chip) int {
	if m.mode != modeField {
		return -1
	}
	return slices.IndexFunc(chips, func(c chip) bool { return c.name == m.input.Value() })
}

// candidateChips is the chip row for whichever filter the cursor is on, or
// empty while the raw editor is open or the results have the focus.
func (m Model) candidateChips() string {
	if m.mode == modeRaw || m.pane != paneFilters {
		return ""
	}
	chips := m.candidates()
	return chipRow(chips, m.pickedChip(chips), filterPaneWidth)
}

// chipCols is what a chip takes besides its name: the column in front of it,
// which holds the mark when it is picked, and the space on either side of the
// name.
const chipCols = 3

// chipRow draws the chips that fit in room columns on one row: a wrapped row
// would push the rest of the pane down by an amount that depends on the
// repository. Chips to the left of the picked one make way for it when they
// do not all fit. The first one drawn is cut to room rather than dropped,
// since otherwise one long name would hide that there is anything to pick.
//
// The mark is a character and not a fill: the chip's background is the
// colour GitHub gave the label, and a selection colour would cover it.
func chipRow(chips []chip, picked, room int) string {
	cost := func(c chip) int { return ansi.StringWidth(c.name) + chipCols }

	first := 0
	if picked >= 0 {
		first = picked
		left := room - cost(chips[picked])
		for first > 0 && cost(chips[first-1]) <= left {
			first--
			left -= cost(chips[first])
		}
	}

	var b strings.Builder
	for i := first; i < len(chips); i++ {
		c := chips[i]
		if i == first {
			c.name = layout.Clip(c.name, room-chipCols)
		}
		if cost(c) > room {
			break
		}
		mark := " "
		if i == picked {
			mark = theme.Cursor().Render(">")
		}
		b.WriteString(mark + theme.Badge(c.color).Render(" "+c.name+" "))
		room -= cost(c)
	}
	return b.String()
}

func (m Model) filterRow(id FilterID) string {
	label := layout.Pad(theme.Dim().Render(i18n.T(filterLabelID(id))), filterNameWidth)
	if m.mode == modeField && id == m.cursor {
		return layout.Clip(label+m.input.View(), filterPaneWidth)
	}

	value := m.filters.Value(id)
	if value == "" {
		value = i18n.T("search.unset")
	}
	line := label + value

	if m.mode == modeRaw {
		return theme.Dim().Render(line)
	}
	if m.pane == paneFilters && id == m.cursor {
		return theme.SelectedLine(layout.Fill(line, filterPaneWidth))
	}
	return layout.Clip(line, filterPaneWidth)
}

// filterLabelID names the message ID for one filter's label, which is
// GitHub's own qualifier name and stays the same in every language
// (.claude/rules/tui.md).
func filterLabelID(id FilterID) string {
	return [filterCount]string{
		FilterType:   "search.filter.type",
		FilterState:  "search.filter.state",
		FilterOrg:    "search.filter.org",
		FilterRepo:   "search.filter.repo",
		FilterAuthor: "search.filter.author",
		FilterLabel:  "search.filter.label",
		FilterReview: "search.filter.review",
		FilterSort:   "search.filter.sort",
	}[id]
}

// resultPane draws the heading and the table of items, or what stands in
// for it while there is nothing to show. The pane is padded out to the rows
// its budget allows, however few of them there were to fill: the key bar
// hangs off the bottom of this pane, and an unpadded one would carry the
// hints up the screen with every query that found less.
//
// The padding happens here rather than after JoinPanes so that the rule
// between the panes runs to the bottom of the screen rather than stopping
// where the results ran out.
func (m Model) resultPane() []string {
	width := m.resultWidth()
	heading := theme.Heading().Render(i18n.T("search.results")) + " " + m.countBadge()
	lines := []string{layout.Clip(heading, width)}

	switch {
	case m.loading:
		lines = append(lines, layout.Clip(m.spin.View()+" "+i18n.T("common.loading"), width))
	case len(m.items) == 0:
		lines = append(lines, theme.Dim().Render(layout.Clip(i18n.T("search.no_results"), width)))
	default:
		rows := m.resultRows()
		first := m.resultWindow(rows)
		for i := first; i < min(first+rows, len(m.items)); i++ {
			lines = append(lines, m.resultRow(i, width))
		}
	}

	if m.height <= 0 {
		return lines // no budget yet: nothing to pad out to
	}
	return layout.PadLines(lines, 1+m.resultRows()) // 1: the pane's own heading
}

// resultRows is how many item rows fit under the result pane's heading.
// Search has neither Repos' sub-tabs nor its summary block, so its budget
// is only the query row and the key bar.
func (m Model) resultRows() int {
	if m.height <= 0 {
		return len(m.items)
	}
	rows := m.height - queryRowHeight - footerHeight - 1 // 1: the pane's own heading
	if m.notice != "" {
		rows--
	}
	return max(rows, 1)
}

// resultWindow is the first item drawn, chosen to keep the cursor in view.
func (m Model) resultWindow(rows int) int {
	if m.sel < rows {
		return 0
	}
	return m.sel - rows + 1
}

// resultRow draws one line of the table: state, repository (owner
// dropped), number, title, and relative age.
func (m Model) resultRow(i int, width int) string {
	item := m.items[i]

	state := theme.Issue().Render(icon.Issue())
	if item.Ref.Kind == domain.ItemPR {
		state = theme.Review(item.Review, item.IsDraft).Render(icon.Review(item.Review, item.IsDraft))
	}
	_, name, _ := strings.Cut(item.Ref.Repo, "/")
	number := "#" + strconv.Itoa(item.Ref.Number)
	age := i18n.RelTime(m.fetchedAt, item.UpdatedAt)

	titleWidth := max(width-stateColumn-repoColumn-numberColumn-ageColumn, 1)
	line := layout.Pad(state, stateColumn) +
		layout.Pad(name, repoColumn) +
		layout.Pad(theme.Dim().Render(number), numberColumn) +
		layout.Pad(item.Title, titleWidth) +
		layout.Right(theme.Dim().Render(age), ageColumn)

	if i == m.sel {
		return theme.SelectedLine(layout.Fill(line, width))
	}
	return layout.Clip(line, width)
}
