package root

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/kukv/octoscope/internal/app/presentation/tui/layout"
	"github.com/kukv/octoscope/internal/app/presentation/tui/theme"
	"github.com/kukv/octoscope/internal/i18n"
)

// helpIndent is the columns in front of every row of keys.
const helpIndent = 2

// helpGap is the columns between the widest key and the next column.
const helpGap = 4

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

// helpView draws hints in columns as wide as the widest of them, left to
// right and then down, under a heading that says how to close it.
func helpView(hints []string, width, height int) string {
	title := theme.Heading().Render(i18n.T("help.title"))
	closeKeys := theme.Dim().Render(i18n.T("help.close"))
	pad := max(width-ansi.StringWidth(title)-ansi.StringWidth(closeKeys), helpIndent)
	lines := []string{title + strings.Repeat(" ", pad) + closeKeys, ""}

	colWidth := 0
	for _, h := range hints {
		colWidth = max(colWidth, ansi.StringWidth(h))
	}
	colWidth += helpGap
	cols := 1
	if width > 0 {
		cols = max((width-helpIndent)/colWidth, 1)
	}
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
		lines = append(lines, b.String())
	}

	if height > 0 && len(lines) > height {
		lines = lines[:height]
	}
	return layout.ClipLines(strings.Join(lines, "\n"), width)
}
