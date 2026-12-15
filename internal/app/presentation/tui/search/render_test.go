package search

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/text/language"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/i18n"
)

// sized is a model with results in it, at the width the test cares about.
func sized(t *testing.T, width int, items []domain.WorkItem) Model {
	t.Helper()

	return sizedPage(t, width, domain.SearchPage{Items: items})
}

func sizedPage(t *testing.T, width int, page domain.SearchPage) Model {
	t.Helper()

	m := New(&fakeSource{items: page.Items, next: page.Next})
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
	m = next
	next, _ = m.Update(itemsMsg{gen: m.gen, page: page})
	return next
}

func TestTheQueryIsOnShowAboveTheFilters(t *testing.T) {
	t.Parallel()

	m := sized(t, 120, nil)
	if !strings.Contains(m.View(), "is:open") {
		t.Errorf("the query the filters mean is not on screen:\n%s", m.View())
	}
}

func TestAResultRowShowsItsRepositoryAndNumber(t *testing.T) {
	t.Parallel()

	m := sized(t, 120, []domain.WorkItem{{
		Ref:   domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/octoscope", Number: 41},
		Title: "chore(deps): golangci-lint",
	}})
	view := m.View()
	// The repository column carries the name without its owner: every row
	// can come from a different one, and the owner is usually the same.
	for _, want := range []string{"octoscope", "#41", "chore(deps)"} {
		if !strings.Contains(view, want) {
			t.Errorf("the row does not carry %q:\n%s", want, view)
		}
	}
}

func TestEveryLineFitsTheTerminal(t *testing.T) {
	t.Parallel()

	items := make([]domain.WorkItem, 60)
	for i := range items {
		items[i] = domain.WorkItem{
			Ref:   domain.ItemRef{Repo: "kukv/a-repository-with-a-long-name", Number: i},
			Title: strings.Repeat("long title ", 20),
		}
	}
	for _, w := range []int{80, 120, 160} {
		m := sized(t, w, items)
		for i, line := range strings.Split(m.View(), "\n") {
			if got := ansi.StringWidth(line); got > w {
				t.Errorf("width %d: line %d is %d columns:\n%s", w, i, got, line)
			}
		}
	}
}

// The terminal is 40 rows; the view must not draw more than that.
func TestTheViewFitsTheHeight(t *testing.T) {
	t.Parallel()

	items := make([]domain.WorkItem, 60)
	m := sized(t, 120, items)
	if got := len(strings.Split(m.View(), "\n")); got > 40 {
		t.Errorf("the view is %d rows, want at most 40", got)
	}
}

// TestTheKeyBarSitsOnTheLastRow is the complaint this change answers: the bar
// used to ride up with the results, so the hints moved every time a query
// found a different number of things. The board's bar has always been pinned.
func TestTheKeyBarSitsOnTheLastRow(t *testing.T) {
	t.Parallel()

	for _, n := range []int{0, 1, 3, 60} {
		m := sized(t, 120, make([]domain.WorkItem, n))
		if got := len(strings.Split(m.View(), "\n")); got != 40 {
			t.Errorf("%d results: the view is %d rows, want 40", n, got)
		}
	}
}

// The plus comes from GitHub saying there is more, not from a number this
// package keeps: fifty results can be all there is, and a page can be any
// size.
func TestThePlusMeansGitHubHasMore(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		items int
		next  string
		query string
		badge string
	}{
		{"a full page that is all there is", 50, "", "50 results", "Results 50"},
		{"a full page with more behind it", 50, "P2", "50+ results", "Results 50+"},
		{"a short page with more behind it", 3, "P2", "3+ results", "Results 3+"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := sizedPage(t, 120, domain.SearchPage{Items: make([]domain.WorkItem, tt.items), Next: tt.next})
			lines := strings.Split(ansi.Strip(m.View()), "\n")
			if !strings.HasSuffix(lines[0], " "+tt.query) {
				t.Errorf("the query row ends %q, want %q", lines[0], tt.query)
			}
			if got := strings.TrimSpace(lines[2]); !strings.HasSuffix(got, tt.badge) {
				t.Errorf("the result heading is %q, want it to end %q", got, tt.badge)
			}
		})
	}
}

// Nothing else on screen says that j does more than move there. Eighty
// columns is where the bar starts dropping hints.
func TestTheLastRowOffersMore(t *testing.T) {
	for _, lang := range goldenLanguages {
		t.Run(lang.name, func(t *testing.T) {
			i18n.SetLanguage(lang.tag)
			t.Cleanup(func() { i18n.SetLanguage(language.English) })

			more := i18n.T("footer.search.more")
			m := sizedPage(t, 80, domain.SearchPage{Items: prs(1, 2), Next: "P2"})
			if strings.Contains(m.View(), more) {
				t.Errorf("offered above the last row, where j only moves:\n%s", m.View())
			}
			m, _ = press(m, "j")
			if !strings.Contains(m.View(), more) {
				t.Errorf("not offered on the last row:\n%s", m.View())
			}

			last := sized(t, 80, prs(1))
			if strings.Contains(last.View(), more) {
				t.Errorf("offered with nothing more to load:\n%s", last.View())
			}
		})
	}
}

// A page takes seconds to arrive, and the rows already loaded are what the
// user is reading.
func TestFetchingMoreKeepsTheRows(t *testing.T) {
	t.Parallel()

	m, _ := press(onLastRow(t, twoPages()), "j")
	view := m.View()
	for _, want := range []string{"#1", "#2", i18n.T("common.loading")} {
		if !strings.Contains(view, want) {
			t.Errorf("%q is not on screen while more is fetched:\n%s", want, view)
		}
	}
	if strings.Contains(view, i18n.T("footer.search.more")) {
		t.Errorf("more is offered while it is being fetched:\n%s", view)
	}
	if got := len(strings.Split(view, "\n")); got != 40 {
		t.Errorf("the view is %d rows, want 40", got)
	}
}

// Under a hundred columns the filter pane folds away and the query and the
// results take the whole width.
func TestTheFilterPaneFoldsAwayWhenNarrow(t *testing.T) {
	t.Parallel()

	wide := sized(t, 120, nil).View()
	narrow := sized(t, 80, nil).View()
	if !strings.Contains(wide, "│") {
		t.Error("the wide view has no rule between the panes")
	}
	if strings.Contains(narrow, "│") {
		t.Errorf("the narrow view still draws two panes:\n%s", narrow)
	}
	if !strings.Contains(narrow, "is:open") {
		t.Errorf("the narrow view lost the query:\n%s", narrow)
	}
}

// The raw editor's own width follows the terminal, unlike the rest of the
// query row which is fixed to what was typed: a long query must not push it
// past the edge.
func TestTheRawEditorFitsTheTerminal(t *testing.T) {
	t.Parallel()

	for _, w := range []int{80, 120, 160} {
		m := sized(t, w, nil)
		m, _ = press(m, "e")
		if row, _, _ := strings.Cut(m.View(), "\n"); strings.Contains(row, "…") {
			t.Errorf("width %d: the raw editor's row is truncated before anything was typed:\n%s", w, row)
		}
		for _, r := range strings.Repeat("x", 200) {
			m, _ = press(m, string(r))
		}
		row, _, _ := strings.Cut(m.View(), "\n")
		if got := ansi.StringWidth(row); got > w {
			t.Errorf("width %d: the raw editor's row is %d columns:\n%s", w, got, row)
		}
	}
}

// The name prompt's row is the prompt text, a separating space, and the
// input field. The width given to the input field must leave room for that
// space, or the field claims a column past the edge and the row is clipped
// with a truncation mark even though nothing typed was too long to show.
func TestTheSaveNamePromptFitsTheTerminal(t *testing.T) {
	t.Parallel()

	for _, w := range []int{80, 120, 160} {
		m := sized(t, w, nil)
		m, _ = press(m, "s")
		row, _, _ := strings.Cut(m.View(), "\n")
		if got := ansi.StringWidth(row); got > w {
			t.Errorf("width %d: the name prompt row is %d columns:\n%s", w, got, row)
		}
		if strings.Contains(row, "…") {
			t.Errorf("width %d: the name prompt row is truncated with nothing typed:\n%s", w, row)
		}
	}
}

// The filter row is the filter's name in a fixed column and the field after
// it, clipped to the pane. The width given to the field must leave room for
// the cursor cell textinput draws past it, or the row is clipped with a
// truncation mark even though nothing typed was too long to show.
func TestATypedFilterIsNotTruncatedBeforeAnythingIsTyped(t *testing.T) {
	t.Parallel()

	for _, w := range []int{120, 160} {
		m := sized(t, w, nil)
		m, _ = press(m, "j") // type -> state
		m, _ = press(m, "j") // state -> org
		m, _ = press(m, "enter")
		for i, line := range strings.Split(m.View(), "\n") {
			if strings.Contains(line, "…") {
				t.Errorf("width %d: line %d is truncated with nothing typed:\n%s", w, i, line)
			}
		}
	}
}

// A typed filter's field is sized to the value column, so a long name
// scrolls inside it rather than pushing the result pane's rule out of line.
func TestATypedFilterFitsThePane(t *testing.T) {
	t.Parallel()

	for _, w := range []int{120, 160} {
		m := sized(t, w, nil)
		m, _ = press(m, "j") // type -> state
		m, _ = press(m, "j") // state -> org
		m, _ = press(m, "enter")
		for _, r := range strings.Repeat("x", 200) {
			m, _ = press(m, string(r))
		}
		for i, line := range strings.Split(m.View(), "\n") {
			if got := ansi.StringWidth(line); got > w {
				t.Errorf("width %d: line %d is %d columns:\n%s", w, i, got, m.View())
			}
		}
	}
}

// A long filter value must be clipped to the pane whether or not the row is
// the one the cursor sits on: moving the cursor off must not un-clip it and
// let it overrun the divider between the panes.
func TestAFilterRowIsClippedWhetherOrNotItIsSelected(t *testing.T) {
	t.Parallel()

	m := sized(t, 120, nil)
	m, _ = press(m, "j") // type -> state
	m, _ = press(m, "j") // state -> org
	m, _ = press(m, "enter")
	for _, r := range strings.Repeat("x", 30) {
		m, _ = press(m, string(r))
	}
	m, _ = press(m, "enter")

	if got := ansi.StringWidth(m.filterRow(FilterOrg)); got > filterPaneWidth {
		t.Errorf("selected filter row is %d columns, want at most %d:\n%s", got, filterPaneWidth, m.filterRow(FilterOrg))
	}

	m, _ = press(m, "j") // org -> repo, leaving org unselected
	if got := ansi.StringWidth(m.filterRow(FilterOrg)); got > filterPaneWidth {
		t.Errorf("unselected filter row is %d columns, want at most %d:\n%s", got, filterPaneWidth, m.filterRow(FilterOrg))
	}
}

// The popup draws one row per saved query. Nothing caps them, so a list
// grown over months pushes the box's top edge and the key bar off the
// screen -- the whole popup becomes unusable.
func TestThePickerFitsTheHeight(t *testing.T) {
	t.Parallel()

	m := sized(t, 120, nil)
	qs := make([]domain.SavedQuery, 60)
	for i := range qs {
		qs[i] = domain.SavedQuery{Name: fmt.Sprintf("q%d", i), Query: "is:open"}
	}
	m = m.SetSavedQueries(qs)
	m, _ = press(m, "ctrl+o")
	if got := len(strings.Split(m.View(), "\n")); got > 40 {
		t.Errorf("the picker drew %d lines into a 40-row terminal", got)
	}
}

// The window that TestThePickerFitsTheHeight cuts to must still follow the
// cursor, or scrolling past the top of a long list would hide the entry the
// user is on.
func TestThePickerWindowFollowsTheCursor(t *testing.T) {
	t.Parallel()

	m := sized(t, 120, nil)
	qs := make([]domain.SavedQuery, 60)
	for i := range qs {
		qs[i] = domain.SavedQuery{Name: fmt.Sprintf("q%d", i), Query: "is:open"}
	}
	m = m.SetSavedQueries(qs)
	m, _ = press(m, "ctrl+o")
	for range 59 {
		m, _ = press(m, "j")
	}
	if !strings.Contains(m.View(), "q59") {
		t.Errorf("the selected row scrolled out of view:\n%s", m.View())
	}
}
