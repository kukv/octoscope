package search

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/kukv/octoscope/internal/app/domain"
)

// numbered is n items numbered from first, each its own issue, so a page
// appended twice or out of order shows up as a repeated or misplaced number.
func numbered(first, n int) []domain.WorkItem {
	items := make([]domain.WorkItem, n)
	for i := range items {
		items[i] = domain.WorkItem{Ref: domain.ItemRef{Kind: domain.ItemIssue, Repo: "kukv/octoscope", Number: first + i}}
	}
	return items
}

// twoPages answers the first page with three items and a cursor, and the
// page at that cursor with the last two: five in all.
func twoPages() *fakeSource {
	return &fakeSource{pages: map[domain.SearchCursor]domain.SearchPage{
		"":       {Items: numbered(1, 3), Total: 5, Next: "page-2"},
		"page-2": {Items: numbered(4, 2), Total: 5},
	}}
}

// onLastRow is the tab opened on src, sized wide, with the result cursor
// moved down onto the last row of the first page -- without running what
// the last j asked for, which it returns.
func onLastRow(t *testing.T, src *fakeSource) (Model, tea.Cmd) {
	t.Helper()

	m := open(t, New(src))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = press(m, "l")
	var cmd tea.Cmd
	for m.sel < len(m.items)-1 {
		m, cmd = press(m, "j")
	}
	return m, cmd
}

func numbers(items []domain.WorkItem) []int {
	n := make([]int, len(items))
	for i, item := range items {
		n[i] = item.Ref.Number
	}
	return n
}

// The complaint this answers: a search stopped at its first page, and what
// matched past it could not be reached at all.
func TestReachingTheLastRowFetchesTheNextPage(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m, cmd := onLastRow(t, src)
	if cmd == nil {
		t.Fatal("reaching the last row asked for nothing")
	}
	m = resolve(t, m, cmd)

	if want := []int{1, 2, 3, 4, 5}; !slices.Equal(numbers(m.items), want) {
		t.Errorf("items = %v, want %v", numbers(m.items), want)
	}
	if want := []domain.SearchCursor{"", "page-2"}; !slices.Equal(src.afters, want) {
		t.Errorf("asked for pages %q, want %q", src.afters, want)
	}
	if m.sel != 2 {
		t.Errorf("the cursor moved to %d while the page came in, want it left on 2", m.sel)
	}
	if m.fetching != fetchIdle {
		t.Error("still fetching after the page arrived")
	}

	// The cursor can now go on past where the first page ended.
	m, _ = press(m, "j")
	if m.sel != 3 {
		t.Errorf("j after the page arrived left the cursor on %d, want 3", m.sel)
	}
}

// Moving through the middle of the list is not asking for more.
func TestARowBeforeTheLastAsksForNothing(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m := open(t, New(src))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = press(m, "l")
	if _, cmd := press(m, "j"); cmd != nil {
		t.Error("j onto the second of three rows asked for the next page")
	}
}

// Every j on the last row while the page is out must not send it again:
// each one would append the same items once more.
func TestTheNextPageIsAskedForOnce(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m, cmd := onLastRow(t, src)
	if cmd == nil {
		t.Fatal("reaching the last row asked for nothing")
	}
	m, again := press(m, "j")
	if again != nil {
		t.Error("a second j sent the page again while it was still out")
	}
	m = resolve(t, m, cmd)
	if want := []int{1, 2, 3, 4, 5}; !slices.Equal(numbers(m.items), want) {
		t.Errorf("items = %v, want %v", numbers(m.items), want)
	}
}

// On the last page GitHub has no more to give.
func TestTheLastPageAsksForNothingMore(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m, cmd := onLastRow(t, src)
	m = resolve(t, m, cmd)
	for m.sel < len(m.items)-1 {
		m, _ = press(m, "j")
	}
	if _, cmd := press(m, "j"); cmd != nil {
		t.Error("j on the last row of the last page asked for more")
	}
	if len(src.afters) != 2 {
		t.Errorf("asked for %d pages, want 2", len(src.afters))
	}
}

// space changes a filter without running it. The next page belongs to the
// search the rows came from: paging the new filters from the old cursor would
// splice two searches' results into one list.
func TestTheNextPageIsOfTheSearchOnScreen(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m := open(t, New(src))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = press(m, " ") // type: all -> pr, not run
	if m.query() == "is:open" {
		t.Fatal("space did not change what the filters mean")
	}
	m, _ = press(m, "l")
	var cmd tea.Cmd
	for m.sel < len(m.items)-1 {
		m, cmd = press(m, "j")
	}
	if cmd == nil {
		t.Fatal("reaching the last row asked for nothing")
	}
	resolve(t, m, cmd)
	if src.query != "is:open" {
		t.Errorf("the next page was asked of %q, want the search on screen (is:open)", src.query)
	}
}

// A search run while the page is out replaces the list. The page that
// lands afterwards is of the list that is gone and must not be appended to
// the new one.
func TestAPageOfAnOlderSearchIsDropped(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m, more := onLastRow(t, src)
	if more == nil {
		t.Fatal("reaching the last row asked for nothing")
	}
	m, search := press(m, "r")
	if search == nil {
		t.Fatal("r started no search")
	}
	m = resolve(t, m, search)
	m = resolve(t, m, more)

	if want := []int{1, 2, 3}; !slices.Equal(numbers(m.items), want) {
		t.Errorf("items = %v, want only the new search's first page %v", numbers(m.items), want)
	}
	if m.next != "page-2" {
		t.Errorf("next = %q, want the new search's own cursor", m.next)
	}
}

// While a new search is out, the cursor on screen is the old search's: it
// must not be paged on behalf of the one that has not answered yet.
func TestNoPageIsAskedForWhileASearchIsOut(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m := open(t, New(src))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = press(m, "l")
	m, search := press(m, "r")
	if search == nil {
		t.Fatal("r started no search")
	}
	for range len(m.items) {
		var cmd tea.Cmd
		if m, cmd = press(m, "j"); cmd != nil {
			t.Fatalf("j onto row %d asked for a page while a new search was out", m.sel)
		}
	}
}

// A page that fails leaves what is on screen alone, says why, and can be
// asked for again.
func TestAFailedPageKeepsTheListAndCanBeRetried(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m, cmd := onLastRow(t, src)
	src.err = errors.New("gh api: something went wrong")
	m = resolve(t, m, cmd)

	if want := []int{1, 2, 3}; !slices.Equal(numbers(m.items), want) {
		t.Errorf("items = %v, want the first page kept %v", numbers(m.items), want)
	}
	if !strings.Contains(m.notice, "something went wrong") {
		t.Errorf("notice = %q, want what GitHub said", m.notice)
	}
	if m.fetching != fetchIdle {
		t.Error("still fetching after the page failed")
	}

	src.err = nil
	m, cmd = press(m, "j")
	if cmd == nil {
		t.Fatal("j on the last row did not ask for the page again")
	}
	m = resolve(t, m, cmd)
	if want := []int{1, 2, 3, 4, 5}; !slices.Equal(numbers(m.items), want) {
		t.Errorf("items = %v, want %v", numbers(m.items), want)
	}
	if m.notice != "" {
		t.Errorf("the failure %q is still on screen after the retry worked", m.notice)
	}
}

// Results sorted by update shift between pages when something is updated
// in between: an item from the first page can come back on the second. It
// is one item, so it is one row.
func TestAnItemOnTwoPagesIsListedOnce(t *testing.T) {
	t.Parallel()

	src := &fakeSource{pages: map[domain.SearchCursor]domain.SearchPage{
		"":       {Items: numbered(1, 3), Total: 5, Next: "page-2"},
		"page-2": {Items: numbered(3, 3), Total: 5},
	}}
	m, cmd := onLastRow(t, src)
	m = resolve(t, m, cmd)
	if want := []int{1, 2, 3, 4, 5}; !slices.Equal(numbers(m.items), want) {
		t.Errorf("items = %v, want %v", numbers(m.items), want)
	}
}

// The count is GitHub's, not the number of rows loaded: the first page of
// a big search must not read as all there is.
func TestTheCountIsEveryMatchAndTheBadgeWhatIsLoaded(t *testing.T) {
	t.Parallel()

	src := &fakeSource{pages: map[domain.SearchCursor]domain.SearchPage{
		"": {Items: numbered(1, 50), Total: 1234, Next: "page-2"},
	}}
	m := open(t, New(src))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	view := m.View()
	if !strings.Contains(view, "1234 results") {
		t.Errorf("the query row does not carry GitHub's count:\n%s", view)
	}
	if !strings.Contains(view, "50/1234") {
		t.Errorf("the result heading does not say how many of them are loaded:\n%s", view)
	}
}

// Exactly fifty matches is fifty, not "50+": the count comes from the answer,
// not from comparing the rows with the size of a page.
func TestAPageOfExactlyEveryMatchIsAnExactCount(t *testing.T) {
	t.Parallel()

	src := &fakeSource{pages: map[domain.SearchCursor]domain.SearchPage{
		"": {Items: numbered(1, 50), Total: 50},
	}}
	m := open(t, New(src))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	view := m.View()
	if !strings.Contains(view, "50 results") {
		t.Errorf("the query row does not say 50 results:\n%s", view)
	}
	if strings.Contains(view, "50+") || strings.Contains(view, "50/") {
		t.Errorf("a complete list reads as cut short:\n%s", view)
	}
}

// GitHub stops paging a search after its first thousand results, whatever
// the total. The badge keeps saying how many of them are loaded rather than
// pretending the list is complete.
func TestAListGitHubWillNotPageFurtherKeepsItsTotal(t *testing.T) {
	t.Parallel()

	src := &fakeSource{pages: map[domain.SearchCursor]domain.SearchPage{
		"": {Items: numbered(1, 3), Total: 5000},
	}}
	m, cmd := onLastRow(t, src)
	if cmd != nil {
		t.Error("asked for a page GitHub said it would not give")
	}
	if view := m.View(); !strings.Contains(view, "3/5000") {
		t.Errorf("the heading does not say 3 of 5000 are loaded:\n%s", view)
	}
}

// A search that fails leaves the old rows on screen, and with them the old
// search's cursor. Paging them has to go on asking the old search: the
// failed one never had a first page for the cursor to follow.
func TestAFailedSearchKeepsPagingTheRowsOnScreen(t *testing.T) {
	t.Parallel()

	src := twoPages()
	m := open(t, New(src))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = press(m, " ") // type: all -> pr
	src.err = errors.New("gh api: Invalid search query")
	m, cmd := press(m, "enter")
	m = resolve(t, m, cmd)
	src.err = nil

	m, _ = press(m, "l")
	for m.sel < len(m.items)-1 {
		m, cmd = press(m, "j")
	}
	if cmd == nil {
		t.Fatal("reaching the last row asked for nothing")
	}
	resolve(t, m, cmd)
	if src.query != "is:open" {
		t.Errorf("the next page was asked of %q, want the search on screen (is:open)", src.query)
	}
	if got := src.afters[len(src.afters)-1]; got != "page-2" {
		t.Errorf("asked for the page after %q, want page-2", got)
	}
}
