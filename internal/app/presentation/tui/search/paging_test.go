package search

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/kukv/octoscope/internal/app/domain"
)

func pagedItem(n int) domain.WorkItem {
	return domain.WorkItem{
		Ref:   domain.ItemRef{Kind: domain.ItemIssue, Repo: "kukv/octoscope", Number: n},
		Title: "item " + strconv.Itoa(n),
	}
}

// twoPages is a search with two results on its first page and one more on
// the second.
func twoPages() *fakeSource {
	return &fakeSource{pages: map[domain.PageCursor]domain.SearchPage{
		"":   {Items: []domain.WorkItem{pagedItem(1), pagedItem(2)}, Total: 3, Next: "p2"},
		"p2": {Items: []domain.WorkItem{pagedItem(3)}, Total: 3},
	}}
}

// onResults opens the tab on src and puts the cursor in the result pane.
func onResults(t *testing.T, src *fakeSource) Model {
	t.Helper()

	m := New(src)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m, _ = press(m, "l")
	return m
}

func TestReachingTheLastRowAsksForTheNextPage(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m := onResults(t, src)
	m, cmd := press(m, "j")
	if cmd == nil {
		t.Fatal("reaching the last row asked for nothing")
	}
	m = resolve(t, m, cmd)

	if got := src.afters[len(src.afters)-1]; got != "p2" {
		t.Errorf("asked for the page after %q, want p2", got)
	}
	if len(m.items) != 3 {
		t.Fatalf("items = %d, want 3", len(m.items))
	}
	if !strings.Contains(m.View(), "item 3") {
		t.Errorf("the second page is not on screen:\n%s", m.View())
	}
}

// j held down at the bottom must not send a request per key repeat.
func TestTheNextPageIsAskedForOnce(t *testing.T) {
	t.Parallel()

	m := onResults(t, twoPages())
	m, first := press(m, "j")
	if first == nil {
		t.Fatal("reaching the last row asked for nothing")
	}
	if _, again := press(m, "j"); again != nil {
		t.Error("a second j asked for the page that is already on its way")
	}
}

// The last page has no next one, and GitHub stops at 1000 results even when
// it counts more.
func TestNoNextPageMeansNoFetch(t *testing.T) {
	t.Parallel()

	src := &fakeSource{pages: map[domain.PageCursor]domain.SearchPage{
		"": {Items: []domain.WorkItem{pagedItem(1), pagedItem(2)}, Total: 5000},
	}}
	m := onResults(t, src)
	m, cmd := press(m, "j")
	if cmd != nil {
		t.Error("the last row asked for a page there is not")
	}
	if _, cmd := press(m, "j"); cmd != nil {
		t.Error("j at the bottom asked for a page there is not")
	}
}

// A page asked for before r was pressed belongs to a search that has since
// been run again: adding it would mix two answers.
func TestAnOldPageIsDropped(t *testing.T) {
	t.Parallel()

	m := onResults(t, twoPages())
	m, more := press(m, "j")
	if more == nil {
		t.Fatal("reaching the last row asked for nothing")
	}
	stale := more()
	m, again := press(m, "r")
	m = resolve(t, m, again)
	m, _ = m.Update(stale)

	if len(m.items) != 2 {
		t.Errorf("items = %d after a stale page arrived, want the fresh first page's 2", len(m.items))
	}
}

// A failed page costs only the page: what was already shown stays, the
// failure is said, and j at the bottom tries again.
func TestAFailedPageKeepsWhatWasShown(t *testing.T) {
	t.Parallel()

	src := twoPages()
	src.moreErr = errors.New("HTTP 502: Bad Gateway")
	m := onResults(t, src)
	m, cmd := press(m, "j")
	m = resolve(t, m, cmd)

	if len(m.items) != 2 {
		t.Errorf("items = %d after a failed page, want the 2 already shown", len(m.items))
	}
	if !strings.Contains(m.View(), "Bad Gateway") {
		t.Errorf("the failure is not on screen:\n%s", m.View())
	}
	if _, retry := press(m, "j"); retry == nil {
		t.Error("j at the bottom does not try the page again")
	}
}

// A result sorted by update time can move between two requests and come back
// on the next page too. Showing it twice would make the list longer than
// GitHub's count.
func TestAnItemOnTwoPagesIsShownOnce(t *testing.T) {
	t.Parallel()

	src := twoPages()
	src.pages["p2"] = domain.SearchPage{Items: []domain.WorkItem{pagedItem(2), pagedItem(3)}, Total: 3}
	m := onResults(t, src)
	m, cmd := press(m, "j")
	m = resolve(t, m, cmd)

	if len(m.items) != 3 {
		t.Errorf("items = %d, want 3 with the repeat dropped", len(m.items))
	}
}

// space changes a filter without searching, so the rows on screen still
// belong to the old query. GitHub's cursor is an offset, so sending it with
// the new query would add the new query's results under the old one's.
func TestTheNextPageContinuesTheSearchOnScreen(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m := onResults(t, src)
	searched := src.query
	m, _ = press(m, "h")
	m = onFilter(t, m, FilterState)
	m, _ = press(m, "space")
	if m.query() == searched {
		t.Fatal("space did not change the query; the test needs a filter that does")
	}
	m, _ = press(m, "l")
	m, cmd := press(m, "j")
	if cmd == nil {
		t.Fatal("reaching the last row asked for nothing")
	}
	resolve(t, m, cmd)

	if src.query != searched {
		t.Errorf("the next page was asked for with %q, want the search on screen, %q", src.query, searched)
	}
}
