package root

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kukv/octoscope/internal/app/presentation/tui/layout"
	"github.com/kukv/octoscope/internal/app/presentation/tui/theme"
	"github.com/kukv/octoscope/internal/i18n"
)

// helpIndent is the columns in front of every row of keys.
const helpIndent = 2

// helpGap is the columns between the widest key and the next column.
const helpGap = 4

// helpMaxColumns is the most columns of keys in the box. More would stretch
// it into a strip across a wide terminal.
const helpMaxColumns = 3

// helpHeadingGap is the fewest columns between the heading and how to close.
const helpHeadingGap = 2

// helpFrame is the columns the box's border and padding take, both sides.
const helpFrame = 4

// helpFrameRows is the rows the box's border takes, top and bottom.
const helpFrameRows = 2

// helpMargin is the columns of the screen left showing on either side of the
// box, when the terminal is wide enough for its heading.
const helpMargin = 2

// activeHints is what the key bar on screen offers: the error screen's, the
// view on top of the stack's, or the tab's.
func (m Model) activeHints() []string {
	if m.errText != "" {
		return m.errorHints()
	}
	if top, ok := m.top(); ok {
		switch top {
		case overlayDiff:
			return m.diff.Hints()
		case overlayChecks:
			return m.checks.Hints()
		default:
			return m.detail.Hints()
		}
	}
	switch m.tab {
	case tabRepos:
		return m.repo.Hints()
	case tabSearch:
		return m.search.Hints()
	}
	return m.work.Hints()
}

// activeCapturing says the screen on top is taking text, so ? is a character
// typed into it. The checks view and the error screen have no field.
func (m Model) activeCapturing() bool {
	if m.errText != "" {
		return false
	}
	if top, ok := m.top(); ok {
		switch top {
		case overlayDiff:
			return m.diff.Capturing()
		case overlayChecks:
			return false
		default:
			return m.detail.Capturing()
		}
	}
	return m.capturing()
}

// helpPopup draws hints in a framed box, in columns as wide as the widest of
// them, left to right and then down, under a heading that says how to close
// it. The box is as wide as what it holds, in at most helpMaxColumns columns;
// past maxWidth it drops columns, and a hint too wide for even one column is
// cut. Rows past maxHeight are cut. A limit of zero or less means there is
// none.
func helpPopup(hints []string, maxWidth, maxHeight int) string {
	title := theme.Heading().Render(i18n.T("help.title"))
	closeKeys := theme.Dim().Render(i18n.T("help.close"))
	inner := 0
	if maxWidth > 0 {
		inner = max(maxWidth-helpFrame, 1)
	}

	colWidth := 0
	for _, h := range hints {
		colWidth = max(colWidth, ansi.StringWidth(h))
	}
	colWidth += helpGap
	cols := max(min(len(hints), helpMaxColumns), 1)
	if inner > 0 {
		cols = min(cols, max((inner-helpIndent+helpGap)/colWidth, 1))
	}
	width := ansi.StringWidth(title) + helpHeadingGap + ansi.StringWidth(closeKeys)
	var rows []string
	for start := 0; start < len(hints); start += cols {
		row := hints[start:min(start+cols, len(hints))]
		var b strings.Builder
		b.WriteString(strings.Repeat(" ", helpIndent))
		for i, h := range row {
			b.WriteString(h)
			if i < len(row)-1 {
				b.WriteString(strings.Repeat(" ", colWidth-ansi.StringWidth(h)))
			}
		}
		rows = append(rows, b.String())
		width = max(width, ansi.StringWidth(b.String()))
	}
	if inner > 0 {
		width = min(width, inner)
	}

	pad := max(width-ansi.StringWidth(title)-ansi.StringWidth(closeKeys), helpHeadingGap)
	lines := append([]string{title + strings.Repeat(" ", pad) + closeKeys, ""}, rows...)
	if maxHeight > 0 {
		lines = lines[:min(len(lines), max(maxHeight-helpFrameRows, 0))]
	}
	return theme.Popup().Render(layout.ClipLines(strings.Join(lines, "\n"), width))
}

// overlayCentre draws box over the middle of base, a screen of width by
// height cells. Without a size there is no middle, so only the box is drawn.
//
// The box is spliced into the lines it covers rather than composed on a
// lipgloss canvas: a canvas renders every cell again and trims the trailing
// spaces even of lines the box never touches.
func overlayCentre(base, box string, width, height int) string {
	if width <= 0 || height <= 0 {
		return box
	}
	boxLines := strings.Split(box, "\n")
	boxWidth := lipgloss.Width(box)
	x := max((width-boxWidth)/2, 0)
	y := max((height-len(boxLines))/2, 0)

	lines := strings.Split(base, "\n")
	for len(lines) < y+len(boxLines) {
		lines = append(lines, "")
	}
	for i, b := range boxLines {
		lines[y+i] = splice(lines[y+i], b, x, boxWidth)
	}
	return strings.Join(lines, "\n")
}

// splice puts b over line from column x for w columns. Half of a wide
// character left outside on either side becomes a space, so nothing beyond
// the box moves; a line shorter than x is padded out to it.
func splice(line, b string, x, w int) string {
	left := ansi.Truncate(line, x, "")
	left += strings.Repeat(" ", x-ansi.StringWidth(left))
	right := ansi.TruncateLeft(line, x+w, "")
	// TruncateLeft keeps a wide character it cuts through, where Truncate
	// drops it; cut one column further and stand a space in for its half.
	if rest := ansi.StringWidth(line) - x - w; rest > 0 && ansi.StringWidth(right) > rest {
		right = " " + ansi.TruncateLeft(line, x+w+1, "")
	}
	// A style left open by the line would otherwise colour the box.
	return left + ansi.ResetStyle + b + right
}
