package search

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/app/presentation/tui/layout"
	"github.com/kukv/octoscope/internal/app/presentation/tui/theme"
	"github.com/kukv/octoscope/internal/i18n"
)

// pickerBorderRows and pickerFooterRows are what stands between the
// terminal's height and the rows left for saved queries: theme.Popup's own
// top and bottom border, and the key bar View draws under the popup.
const (
	pickerBorderRows = 2
	pickerFooterRows = 1
)

// savedNameColumn caps the name column, gap included: no length limit is put
// on a saved name, and one long name would otherwise push every query out of
// the box.
const savedNameColumn = 20

// pickerView draws the saved queries as a popup box, the width theme.Popup
// and layout.PopupWidth give the add-repository dialog. It holds no input
// field of its own -- it is picked from, not typed into.
func (m Model) pickerView() string {
	box := layout.PopupWidth(m.width)
	content := layout.PopupContentWidth(box)

	if len(m.saved) == 0 {
		return theme.Popup().Width(box).Render(theme.Dim().Render(i18n.T("search.no_saved_queries")))
	}

	rows := m.pickerRows()
	first := m.pickerWindow(rows)
	last := min(first+rows, len(m.saved))
	nameCol := m.savedNameWidth(content)
	lines := make([]string, 0, last-first)
	for i := first; i < last; i++ {
		lines = append(lines, m.savedRow(m.saved[i], i, nameCol, content))
	}
	return theme.Popup().Width(box).Render(strings.Join(lines, "\n"))
}

// pickerRows is how many saved-query rows fit once the border, key bar and
// (while one is up) the notice line have taken their share. Unset
// (m.height <= 0), it draws them all, the way the rest of this tab behaves
// before its first size arrives.
func (m Model) pickerRows() int {
	if m.height <= 0 {
		return len(m.saved)
	}
	rows := m.height - pickerBorderRows - pickerFooterRows
	if m.notice != "" {
		rows--
	}
	return max(rows, 1)
}

// pickerWindow is the first row drawn, chosen to keep the cursor in view --
// the same top-anchored scroll resultWindow uses for the result pane.
func (m Model) pickerWindow(rows int) int {
	if m.pick < rows {
		return 0
	}
	return m.pick - rows + 1
}

// savedNameWidth is the name column, one column of gap included: the
// longest name across every saved query, not only the rows in view, so the
// queries do not shift as the list scrolls. It is capped at savedNameColumn,
// or half the box when the box is narrower, to leave the query some room.
func (m Model) savedNameWidth(content int) int {
	longest := 0
	for _, q := range m.saved {
		longest = max(longest, ansi.StringWidth(q.Name))
	}
	return min(longest+1, savedNameColumn, max(content/2, 1))
}

// savedRow draws one entry: its name padded to nameCol, and its query beside
// it in a dimmer colour if there is room. layout.Clip cuts it to the box
// instead of leaving lipgloss to wrap it, which would split the row across
// two lines.
func (m Model) savedRow(q domain.SavedQuery, i, nameCol, width int) string {
	line := layout.Pad(q.Name, nameCol)
	if rest := width - nameCol; rest > 0 {
		line += theme.Dim().Render(layout.Clip(q.Query, rest))
	}
	if i == m.pick {
		return theme.SelectedLine(layout.Fill(line, width))
	}
	return layout.Clip(line, width)
}
