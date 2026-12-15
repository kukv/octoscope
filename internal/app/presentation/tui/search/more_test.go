package search

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/kukv/octoscope/internal/app/domain"
)

func prs(numbers ...int) []domain.WorkItem {
	items := make([]domain.WorkItem, len(numbers))
	for i, n := range numbers {
		items[i].Ref = domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/octoscope", Number: n}
	}
	return items
}

func numbers(items []domain.WorkItem) []int {
	ns := make([]int, len(items))
	for i, it := range items {
		ns[i] = it.Ref.Number
	}
	return ns
}

// twoPages answers a search with #1 and #2, and #3 and #4 on the page after.
func twoPages() *fakeSource {
	return &fakeSource{
		items: prs(1, 2),
		next:  "P2",
		pages: map[string]domain.SearchPage{"P2": {Items: prs(3, 4)}},
	}
}

// onLastRow is the first page on screen with the result cursor on its last
// row, reached with the keys a user has.
func onLastRow(t *testing.T, src Source) Model {
	t.Helper()

	m, _ := New(src).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m, _ = press(m, "l")
	for m.sel < len(m.items)-1 {
		m, _ = press(m, "j")
	}
	return m
}

// Results past the first page used to be out of reach: the list ended at the
// fiftieth row whatever GitHub still had.
func TestJOnTheLastRowBringsTheNextPage(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m := onLastRow(t, src)
	m, cmd := press(m, "j")
	m = resolve(t, m, cmd)

	if src.after != "P2" {
		t.Errorf("asked for the page after %q, want P2", src.after)
	}
	if got := numbers(m.items); !slices.Equal(got, []int{1, 2, 3, 4}) {
		t.Errorf("items = %v, want the second page under the first", got)
	}
	if ref, _ := m.selectedRef(); ref.Number != 2 {
		t.Errorf("the cursor moved to #%d by itself, want it left on #2", ref.Number)
	}
	m, _ = press(m, "j")
	if ref, _ := m.selectedRef(); ref.Number != 3 {
		t.Errorf("j after the page arrived went to #%d, want #3", ref.Number)
	}
}

// A page that kept the old position would bring itself again, every row of it
// already listed, and the list would never grow past the second page.
func TestPagesFollowOneAnotherToTheEnd(t *testing.T) {
	t.Parallel()

	src := twoPages()
	src.pages["P2"] = domain.SearchPage{Items: prs(3, 4), Next: "P3"}
	src.pages["P3"] = domain.SearchPage{Items: prs(5)}
	m := onLastRow(t, src)
	for _, page := range []string{"P2", "P3"} {
		for m.sel < len(m.items)-1 {
			m, _ = press(m, "j")
		}
		var cmd tea.Cmd
		m, cmd = press(m, "j")
		m = resolve(t, m, cmd)
		if src.after != page {
			t.Fatalf("asked for the page after %q, want %s", src.after, page)
		}
	}

	if got := numbers(m.items); !slices.Equal(got, []int{1, 2, 3, 4, 5}) {
		t.Errorf("items = %v, want all three pages", got)
	}
	if got := m.countBadge(); got != "5" {
		t.Errorf("the count reads %q with everything loaded, want 5", got)
	}
}

func TestJOnTheLastRowOfTheLastPageAsksForNothing(t *testing.T) {
	t.Parallel()

	src := twoPages()
	src.next = ""
	if _, cmd := press(onLastRow(t, src), "j"); cmd != nil {
		t.Error("j asked for a page after the last one")
	}
}

func TestJAboveTheLastRowOnlyMoves(t *testing.T) {
	t.Parallel()

	m, _ := press(onLastRow(t, twoPages()), "k")
	m, cmd := press(m, "j")
	if cmd != nil {
		t.Error("j asked for a page while there were rows left to move to")
	}
	if m.sel != 1 {
		t.Errorf("sel = %d, want 1", m.sel)
	}
}

// What the filters say can differ from what is on screen: space changes one
// without searching, and a search that failed leaves the old results up. A
// page of the other query would be mixed into the list without a trace.
func TestTheNextPageIsOfTheSearchOnScreen(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		drift func(t *testing.T, src *fakeSource, m Model) Model
	}{
		{"a filter changed and not searched for", func(_ *testing.T, _ *fakeSource, m Model) Model {
			m, _ = press(m, "h")
			m, _ = press(m, "space")
			m, _ = press(m, "l")
			return m
		}},
		{"a new search failed", func(t *testing.T, src *fakeSource, m Model) Model {
			t.Helper()
			m, _ = press(m, "e")
			m = typeInto(m, " nonsense:")
			src.err = errors.New("gh api: Invalid search query")
			m, cmd := press(m, "enter")
			m = resolve(t, m, cmd)
			src.err = nil
			return m
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			src := twoPages()
			m := tt.drift(t, src, onLastRow(t, src))
			if m.query() == "is:open" {
				t.Fatal("setup: the query did not move away from the one on screen")
			}
			m, cmd := press(m, "j")
			m = resolve(t, m, cmd)
			if src.query != "is:open" || src.after != "P2" {
				t.Errorf("asked for %q after %q, want the search on screen (is:open after P2)", src.query, src.after)
			}
			if got := numbers(m.items); !slices.Equal(got, []int{1, 2, 3, 4}) {
				t.Errorf("items = %v, want the second page under the first", got)
			}
		})
	}
}

// GitHub's search answers 502 often enough that losing fifty rows to one
// would make paging worse than not having it.
func TestAFailedNextPageKeepsTheRows(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m := onLastRow(t, src)
	src.err = errors.New("gh api: HTTP 502")
	m, cmd := press(m, "j")
	m = resolve(t, m, cmd)

	if got := numbers(m.items); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("items = %v, want the first page kept", got)
	}
	if !strings.Contains(m.View(), "HTTP 502") {
		t.Errorf("the failure is not on screen:\n%s", m.View())
	}

	src.err = nil
	m, cmd = press(m, "j")
	if m.notice != "" {
		t.Errorf("notice = %q while the page is asked for again, want none", m.notice)
	}
	m = resolve(t, m, cmd)
	if got := numbers(m.items); !slices.Equal(got, []int{1, 2, 3, 4}) {
		t.Errorf("items = %v after trying again, want both pages", got)
	}
}

// r starts the list over. A page of the list it replaced must not land on
// the new one.
func TestALatePageIsDropped(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m, late := press(onLastRow(t, src), "j")
	m, cmd := press(m, "r")
	m = resolve(t, m, cmd)
	m = resolve(t, m, late)

	if got := numbers(m.items); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("items = %v, want the late page dropped", got)
	}
}

func TestOnlyOnePageIsAskedForAtATime(t *testing.T) {
	t.Parallel()

	m, _ := press(onLastRow(t, twoPages()), "j")
	if _, cmd := press(m, "j"); cmd != nil {
		t.Error("a second j asked for the same page again while it was out")
	}
}

// The results move between two requests: an item updated in the meantime
// pushes the rest down, and the last row of one page comes back as the first
// of the next.
func TestARepeatedItemIsListedOnce(t *testing.T) {
	t.Parallel()

	src := twoPages()
	src.pages["P2"] = domain.SearchPage{Items: prs(2, 3)}
	m, cmd := press(onLastRow(t, src), "j")
	m = resolve(t, m, cmd)

	if got := numbers(m.items); !slices.Equal(got, []int{1, 2, 3}) {
		t.Errorf("items = %v, want #2 once", got)
	}
}

func TestRefreshGoesBackToTheFirstPage(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m, cmd := press(onLastRow(t, src), "j")
	m = resolve(t, m, cmd)
	m, _ = press(m, "j")
	m, _ = press(m, "j") // #4, the last row of the second page

	m, cmd = m.Refresh()
	m = resolve(t, m, cmd)
	if src.after != "" {
		t.Errorf("refreshed from the page after %q, want the first", src.after)
	}
	if got := numbers(m.items); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("items = %v, want the first page alone", got)
	}
	if _, ok := m.selectedRef(); !ok {
		t.Errorf("the cursor is on row %d of %d", m.sel, len(m.items))
	}
}
