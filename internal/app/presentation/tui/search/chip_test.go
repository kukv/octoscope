package search

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/i18n"
)

// withChips is the state every chip test starts from: repo: names the
// golden repository and the cursor sits on id with that repository's
// candidates drawn under the pane.
func withChips(t *testing.T, src *fakeSource, id FilterID) Model {
	t.Helper()

	m := New(src)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m = withRepo(t, m)
	return resolveCandidates(t, m, id)
}

// commit presses enter and runs the search it starts, failing when it starts
// none: picking a chip is committing the filter, which always searches.
func commit(t *testing.T, m Model) Model {
	t.Helper()

	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter started no search")
	}
	return resolve(t, m, cmd)
}

// The chips used to be drawn and nothing more. Picking one has to put its
// value into the filter it belongs to, and run the search that filter now
// means, the same as typing the value in would.
func TestPickingAChipPutsItIntoItsFilter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		src       *fakeSource
		id        FilterID
		tabs      int
		want      string
		wantQuery string
	}{
		{
			name:      "the second label",
			src:       &fakeSource{labels: []domain.Label{{Name: "bug"}, {Name: "good first issue"}}},
			id:        FilterLabel,
			tabs:      2,
			want:      "good first issue",
			wantQuery: `label:"good first issue"`,
		},
		{
			name:      "the first author",
			src:       &fakeSource{users: []string{"octocat", "hubot"}},
			id:        FilterAuthor,
			tabs:      1,
			want:      "octocat",
			wantQuery: "author:octocat",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			m := withChips(t, tc.src, tc.id)
			m, _ = press(m, "enter")
			for range tc.tabs {
				m, _ = press(m, "tab")
			}
			m = commit(t, m)

			if got := m.filters.Value(tc.id); got != tc.want {
				t.Errorf("%s: filter = %q, want %q", tc.name, got, tc.want)
			}
			if !strings.Contains(tc.src.query, tc.wantQuery) {
				t.Errorf("%s: searched for %q, want it to carry %q", tc.name, tc.src.query, tc.wantQuery)
			}
			if m.Capturing() {
				t.Errorf("%s: the field stayed open after a chip was picked", tc.name)
			}
		})
	}
}

// Picking a chip is touching a filter, and touching a filter drops the raw
// query: otherwise the search would still run what was typed there, and the
// picked chip would change nothing on screen.
func TestPickingAChipDropsTheRawQuery(t *testing.T) {
	t.Parallel()

	m := withChips(t, &fakeSource{labels: []domain.Label{{Name: "bug"}}}, FilterLabel)
	m.raw = "is:closed author:someone"
	m, _ = press(m, "enter")
	m, _ = press(m, "tab")
	m = commit(t, m)

	if m.raw != "" {
		t.Errorf("raw = %q, want it dropped", m.raw)
	}
	if got := m.query(); !strings.Contains(got, "label:bug") {
		t.Errorf("query = %q, want the picked chip in it", got)
	}
}

// Typing after landing on a chip means the user went back to the field:
// enter must take what was typed, not the chip that happened to be lit.
func TestTypingAfterAChipCommitsWhatWasTyped(t *testing.T) {
	t.Parallel()

	m := withChips(t, &fakeSource{labels: []domain.Label{{Name: "bug"}}}, FilterLabel)
	m, _ = press(m, "enter")
	m, _ = press(m, "tab")
	m = typeInto(m, "docs")
	m = commit(t, m)

	if got := m.filters.Value(FilterLabel); got != "docs" {
		t.Errorf("label = %q, want what was typed", got)
	}
}

// shift+tab walks back off the first chip onto the field, and tab stops at
// the last chip rather than wrapping: the dialog's suggestions move the same
// way.
func TestTabAndShiftTabStayInsideTheChips(t *testing.T) {
	t.Parallel()

	m := withChips(t, &fakeSource{labels: []domain.Label{{Name: "bug"}, {Name: "docs"}}}, FilterLabel)
	m, _ = press(m, "enter")
	for range 5 {
		m, _ = press(m, "tab")
	}
	if m.chip != 1 {
		t.Errorf("after tabbing past the end: chip = %d, want the last one (1)", m.chip)
	}
	for range 5 {
		m, _ = press(m, "shift+tab")
	}
	m = typeInto(m, "x")
	m = commit(t, m)
	if got := m.filters.Value(FilterLabel); got != "x" {
		t.Errorf("after shift+tab back to the field: label = %q, want %q", got, "x")
	}
}

// esc on a lit chip changes nothing, and the field opens on itself next
// time: a chip left lit from before would make a plain enter commit it.
func TestEscapeFromAChipChangesNothing(t *testing.T) {
	t.Parallel()

	m := withChips(t, &fakeSource{labels: []domain.Label{{Name: "bug"}}}, FilterLabel)
	m, _ = press(m, "enter")
	m, _ = press(m, "tab")
	m, _ = press(m, "esc")
	if got := m.filters.Value(FilterLabel); got != "" {
		t.Errorf("esc set the label to %q", got)
	}

	m, _ = press(m, "enter")
	m = commit(t, m)
	if got := m.filters.Value(FilterLabel); got != "" {
		t.Errorf("enter on the reopened field committed %q, want the field's own (empty) value", got)
	}
}

// With no chips on screen -- repo: unset here -- tab has nothing to land on
// and must not leave enter committing something invisible.
func TestTabWithoutChipsStaysInTheField(t *testing.T) {
	t.Parallel()

	m := New(&fakeSource{labels: []domain.Label{{Name: "bug"}}})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m = onFilter(t, m, FilterLabel)
	m, _ = press(m, "enter")
	m, _ = press(m, "tab")
	m = typeInto(m, "docs")
	m = commit(t, m)

	if got := m.filters.Value(FilterLabel); got != "docs" {
		t.Errorf("label = %q, want what was typed", got)
	}
}

// The chip row drops what does not fit. Walking onto a chip past the edge
// must bring it into view: otherwise enter commits a value the user could
// not see.
func TestALitChipPastTheEdgeIsScrolledIntoView(t *testing.T) {
	t.Parallel()

	var labels []domain.Label
	for _, name := range []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel"} {
		labels = append(labels, domain.Label{Name: name})
	}
	m := withChips(t, &fakeSource{labels: labels}, FilterLabel)
	if strings.Contains(ansi.Strip(m.View()), "hotel") {
		t.Fatal("setup: every chip fits, so there is no edge to scroll past")
	}

	m, _ = press(m, "enter")
	for range labels {
		m, _ = press(m, "tab")
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "hotel") {
		t.Errorf("the lit chip is off screen:\n%s", view)
	}
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "hotel") && ansi.StringWidth(strings.SplitN(line, "│", 2)[0]) > filterPaneWidth {
			t.Errorf("the scrolled chip row overflows the pane: %q", line)
		}
	}
}

func TestALitChipIsDrawnDifferently(t *testing.T) {
	t.Parallel()

	m := withChips(t, &fakeSource{labels: []domain.Label{{Name: "bug", Color: "d73a4a"}}}, FilterLabel)
	m, _ = press(m, "enter")
	before := m.candidateChips()
	m, _ = press(m, "tab")
	after := m.candidateChips()

	if before == after {
		t.Errorf("landing on the chip did not change how it is drawn: %q", after)
	}
	if ansi.Strip(before) != ansi.Strip(after) {
		t.Errorf("landing on the chip changed its text: %q -> %q", ansi.Strip(before), ansi.Strip(after))
	}
}

// The key bar is the only place that says tab reaches the chips, and only
// while there are chips for it to reach.
func TestTheFieldNamesTabOnlyWhileThereAreChips(t *testing.T) {
	t.Parallel()

	hint := i18n.T("footer.search.candidates")

	m := withChips(t, &fakeSource{labels: []domain.Label{{Name: "bug"}}}, FilterLabel)
	m, _ = press(m, "enter")
	if bar := ansi.Strip(m.keyBar()); !strings.Contains(bar, hint) {
		t.Errorf("with chips: the key bar %q does not name %q", bar, hint)
	}

	m, _ = press(m, "esc")
	m = onFilter(t, m, FilterOrg)
	m, _ = press(m, "enter")
	if bar := ansi.Strip(m.keyBar()); strings.Contains(bar, hint) {
		t.Errorf("without chips: the key bar %q names %q", bar, hint)
	}
}

// A chip wider than the whole row is left out while it is only offered, but
// once it is lit enter is about to commit it, so it is cut to fit instead.
// Full-width text takes two columns, so cutting by runes or bytes would
// still overflow the pane.
func TestALitChipWiderThanTheRowIsCutToFit(t *testing.T) {
	t.Parallel()

	const long = "とても長いラベルの名前がここに入ってしまう"
	m := withChips(t, &fakeSource{labels: []domain.Label{{Name: long, Color: "d73a4a"}}}, FilterLabel)
	m, _ = press(m, "enter")
	if got := ansi.Strip(m.candidateChips()); got != "" {
		t.Fatalf("setup: the chip fits unlit (%q), so there is nothing to cut", got)
	}

	m, _ = press(m, "tab")
	row := ansi.Strip(m.candidateChips())
	if !strings.HasPrefix(row, "  とても") || !strings.HasSuffix(row, "…") {
		t.Errorf("the lit chip is not drawn cut: %q", row)
	}
	if w := ansi.StringWidth(row); w > filterPaneWidth {
		t.Errorf("the cut chip takes %d columns, more than the pane's %d", w, filterPaneWidth)
	}

	m = commit(t, m)
	if got := m.filters.Value(FilterLabel); got != long {
		t.Errorf("label = %q, want the whole name, not what was drawn", got)
	}
}
