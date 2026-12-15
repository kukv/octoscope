package search

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/kukv/octoscope/internal/app/domain"
)

func titled(titles ...string) []domain.WorkItem {
	items := make([]domain.WorkItem, len(titles))
	for i, title := range titles {
		items[i].Title = title
	}
	return items
}

func titles(items []domain.WorkItem) []string {
	got := make([]string, len(items))
	for i, item := range items {
		got[i] = item.Title
	}
	return got
}

// twoPages answers its first search with two items and a cursor, and the
// page after it with two more and no cursor.
func twoPages() *fakeSource {
	return &fakeSource{
		items: titled("one", "two"),
		next:  "c2",
		more:  domain.SearchPage{Items: titled("three", "four")},
	}
}

// atResults is a tab that has run its first search, with the keys on the
// result pane.
func atResults(t *testing.T, src *fakeSource) Model {
	t.Helper()

	m := open(t, New(src))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = press(m, "l")
	return m
}

func TestReachingTheLastRowFetchesTheNextPage(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m := atResults(t, src)
	m, cmd := press(m, "j")
	m = resolve(t, m, cmd)

	if want := []domain.SearchCursor{"", "c2"}; !slices.Equal(src.after, want) {
		t.Errorf("asked for the pages after %q, want %q", src.after, want)
	}
	if got, want := titles(m.items), []string{"one", "two", "three", "four"}; !slices.Equal(got, want) {
		t.Errorf("items = %q, want %q", got, want)
	}
	if m.sel != 1 {
		t.Errorf("the cursor moved to row %d when the page landed, want it left on 1", m.sel)
	}

	m, cmd = press(m, "j")
	if cmd != nil {
		t.Error("a page was fetched from a row with more under it")
	}
	if _, cmd = press(m, "j"); cmd != nil {
		t.Error("a page was fetched past the last one")
	}
}

func TestMovingShortOfTheLastRowFetchesNothing(t *testing.T) {
	t.Parallel()

	src := twoPages()
	src.items = titled("one", "two", "three")
	if _, cmd := press(atResults(t, src), "j"); cmd != nil {
		t.Error("a page was fetched before the cursor reached the end")
	}
}

// Holding j repeats faster than GitHub answers. Each repeat asking again
// would append the same page several times over.
func TestOneNextPageAtATime(t *testing.T) {
	t.Parallel()

	m := atResults(t, twoPages())
	m, cmd := press(m, "j")
	if cmd == nil {
		t.Fatal("the last row fetched nothing")
	}
	if _, cmd = press(m, "j"); cmd != nil {
		t.Error("a second fetch started while the first was out")
	}
}

// space changes a filter without searching, so the form can already mean
// something other than the rows on screen.
func TestTheNextPageBelongsToTheQueryOnShow(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m := atResults(t, src)
	shown := src.query

	m, _ = press(m, "h")
	m, _ = press(m, "space")
	if m.query() == shown {
		t.Fatal("space left the query as it was; the test needs the two to differ")
	}
	m, _ = press(m, "l")
	m, cmd := press(m, "j")
	resolve(t, m, cmd)

	if src.query != shown {
		t.Errorf("the next page was fetched for %q, want %q", src.query, shown)
	}
}

func TestANextPageOfAnOldSearchIsDropped(t *testing.T) {
	t.Parallel()

	m := atResults(t, twoPages())
	m, more := press(m, "j")
	m, again := press(m, "r")
	m = resolve(t, m, again)
	m = resolve(t, m, more)

	if got, want := titles(m.items), []string{"one", "two"}; !slices.Equal(got, want) {
		t.Errorf("items = %q, want only the new search's %q", got, want)
	}
}

// The rows of the old search stay in the model while a new one is out. The
// end of them is not the end of what is being asked for.
func TestNoNextPageWhileASearchIsOut(t *testing.T) {
	t.Parallel()

	m := atResults(t, twoPages())
	m, _ = press(m, "r")
	if _, cmd := press(m, "j"); cmd != nil {
		t.Error("the old search's next page was fetched while a new search was out")
	}
}

func TestAFailedNextPageKeepsTheResultsAndCanBeRetried(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m := atResults(t, src)
	src.err = errors.New("gh api: HTTP 502")
	m, cmd := press(m, "j")
	m = resolve(t, m, cmd)

	if !strings.Contains(m.notice, "HTTP 502") {
		t.Errorf("notice = %q, want what GitHub said", m.notice)
	}
	if got, want := titles(m.items), []string{"one", "two"}; !slices.Equal(got, want) {
		t.Errorf("items = %q, want the first page kept: %q", got, want)
	}

	src.err = nil
	m, cmd = press(m, "j")
	if cmd == nil {
		t.Fatal("j on the last row did not ask again")
	}
	m = resolve(t, m, cmd)
	if len(m.items) != 4 {
		t.Errorf("%d items after the retry, want 4", len(m.items))
	}
	if m.notice != "" {
		t.Errorf("notice = %q after a retry that worked, want none", m.notice)
	}
}

// A rejected query leaves the last results up. Their end still leads to their
// own next page, not to the rejected query's.
func TestARejectedQueryLeavesTheOldResultsPageable(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m := atResults(t, src)
	shown := src.query

	src.err = errors.New("gh api: Invalid search query")
	m, _ = press(m, "e")
	m, _ = press(m, "x")
	m, cmd := press(m, "enter")
	m = resolve(t, m, cmd)

	src.err = nil
	m, cmd = press(m, "j")
	m = resolve(t, m, cmd)
	if src.query != shown {
		t.Errorf("the next page was fetched for %q, want %q", src.query, shown)
	}
	if len(m.items) != 4 {
		t.Errorf("%d items, want the next page appended to the 2 on show", len(m.items))
	}
}
