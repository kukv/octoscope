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
	lines := make([]string, 0, last-first)
	// Half the box at most, so a long name cannot take the room the queries
	// need on a narrow terminal. Computed once for all rows.
	nameCol := min(m.nameColumn(), content/2)
	for i := first; i < last; i++ {
		lines = append(lines, m.savedRow(m.saved[i], i, content, nameCol))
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

// maxNameColumn caps the name column so one long name cannot push every query
// out of the box.
const maxNameColumn = 24

// nameColumn is the display width of the name column: the widest saved name,
// up to maxNameColumn. Japanese counts two columns per character.
func (m Model) nameColumn() int {
	w := 0
	for _, q := range m.saved {
		w = max(w, ansi.StringWidth(q.Name))
	}
	return min(w, maxNameColumn)
}

// savedRow draws one entry: its name, and its query beside it in a dimmer
// colour if there is room. layout.Clip cuts it to the box instead of
// leaving lipgloss to wrap it, which would split the row across two lines.
func (m Model) savedRow(q domain.SavedQuery, i int, width, nameCol int) string {
	line := layout.Clip(q.Name, nameCol)
	if rest := width - nameCol - 1; rest > 0 {
		line = layout.Pad(line, nameCol+1) + theme.Dim().Render(layout.Clip(q.Query, rest))
	}
	if i == m.pick {
		return theme.SelectedLine(layout.Fill(line, width))
	}
	return layout.Clip(line, width)
}
