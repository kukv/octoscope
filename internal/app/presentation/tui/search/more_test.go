package search

import (
	"errors"
	"strings"
	"testing"

	"github.com/kukv/octoscope/internal/app/domain"
)

func numbered(numbers ...int) []domain.WorkItem {
	items := make([]domain.WorkItem, len(numbers))
	for i, n := range numbers {
		items[i].Ref = domain.ItemRef{Repo: "kukv/octoscope", Number: n}
	}
	return items
}

func wantNumbers(t *testing.T, m Model, want ...int) {
	t.Helper()

	got := make([]int, len(m.items))
	for i, it := range m.items {
		got[i] = it.Ref.Number
	}
	if len(got) != len(want) {
		t.Fatalf("items = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("items = %v, want %v", got, want)
		}
	}
}

// pagedSource answers a search of four items in two pages.
func pagedSource() *fakeSource {
	return &fakeSource{
		items: numbered(1, 2), next: "p2", total: 4,
		pages: map[domain.SearchHandle]domain.SearchPage{"p2": {Items: numbered(3, 4), Total: 4}},
	}
}

// The next page goes under what is listed, and the row the user is on stays
// the row they are on.
func TestMoreAddsTheNextPageUnderTheList(t *testing.T) {
	t.Parallel()

	m := open(t, New(pagedSource()))
	m, _ = m.Update(windowSize(120))
	m, _ = press(m, "l") // filters -> results
	m, _ = press(m, "j")
	m, cmd := press(m, "m")
	m = resolve(t, m, cmd)

	wantNumbers(t, m, 1, 2, 3, 4)
	if m.sel != 1 {
		t.Errorf("sel = %d, want the cursor left on 1", m.sel)
	}
	if m.partial() {
		t.Error("the list still claims there is more after the last page")
	}
	if _, cmd := press(m, "m"); cmd != nil {
		t.Error("m asked for a page after the last one")
	}
}

// The rows already fetched stay readable for the seconds the next page takes.
func TestTheListStaysWhileMoreIsFetched(t *testing.T) {
	t.Parallel()

	m := open(t, New(pagedSource()))
	m, _ = m.Update(windowSize(120))
	m, _ = press(m, "m")
	if !strings.Contains(m.View(), "#2") {
		t.Errorf("the list went away while the next page was out:\n%s", m.View())
	}
	if !strings.Contains(m.View(), "oading") {
		t.Errorf("nothing says the next page is on its way:\n%s", m.View())
	}
}

func TestMoreIsAskedForOnce(t *testing.T) {
	t.Parallel()

	m := open(t, New(pagedSource()))
	m, cmd := press(m, "m")
	if cmd == nil {
		t.Fatal("m asked for nothing")
	}
	if _, cmd := press(m, "m"); cmd != nil {
		t.Error("a second m asked for the same page again")
	}
}

// A handle belongs to the query it came from. Moving a filter changes what
// the next search will be, not what the list on screen is.
func TestMoreContinuesTheQueryOnScreen(t *testing.T) {
	t.Parallel()

	src := pagedSource()
	m := open(t, New(src))
	m, _ = press(m, "space") // type: all -> pr, not searched for yet
	if m.query() == "is:open" {
		t.Fatal("precondition: space did not change the query")
	}
	m, cmd := press(m, "m")
	m = resolve(t, m, cmd)
	if src.query != "is:open" {
		t.Errorf("the next page was asked of %q, want the query the list came from", src.query)
	}
	wantNumbers(t, m, 1, 2, 3, 4)
}

func TestALatePageDoesNotJoinANewSearch(t *testing.T) {
	t.Parallel()

	src := pagedSource()
	m := open(t, New(src))
	m, late := press(m, "m")
	m, search := press(m, "r")
	src.items, src.next, src.total = numbered(9), "", 1
	m = resolve(t, m, search)
	m = resolve(t, m, late)
	wantNumbers(t, m, 9)
}

// A rejected query leaves the last results on screen, and their rest is
// still theirs to fetch.
func TestMoreAfterARejectedQueryContinuesTheListOnScreen(t *testing.T) {
	t.Parallel()

	src := pagedSource()
	m := open(t, New(src))
	m, _ = press(m, "space")
	src.err = errors.New("gh api: Invalid search query")
	m, cmd := press(m, "enter")
	m = resolve(t, m, cmd)
	if m.notice == "" {
		t.Fatal("precondition: the query was not rejected")
	}

	src.err = nil
	m, cmd = press(m, "m")
	m = resolve(t, m, cmd)
	if src.query != "is:open" {
		t.Errorf("the next page was asked of %q, want the query the list came from", src.query)
	}
	wantNumbers(t, m, 1, 2, 3, 4)
}

func TestAFailedPageCanBeAskedForAgain(t *testing.T) {
	t.Parallel()

	src := pagedSource()
	m := open(t, New(src))
	src.err = errors.New("gh api: gh: HTTP 502")
	m, cmd := press(m, "m")
	m = resolve(t, m, cmd)
	if !strings.Contains(m.notice, "502") {
		t.Errorf("notice = %q, want what GitHub said", m.notice)
	}
	wantNumbers(t, m, 1, 2)

	src.err = nil
	m, cmd = press(m, "m")
	m = resolve(t, m, cmd)
	wantNumbers(t, m, 1, 2, 3, 4)
	if m.notice != "" {
		t.Errorf("notice = %q, want it gone once the page arrived", m.notice)
	}
}

// An item updated between two pages moves to the top of the results and
// pushes the last one listed onto the next page.
func TestAnItemOnTwoPagesIsListedOnce(t *testing.T) {
	t.Parallel()

	src := pagedSource()
	src.pages["p2"] = domain.SearchPage{Items: numbered(2, 3), Total: 4}
	m := open(t, New(src))
	m, cmd := press(m, "m")
	m = resolve(t, m, cmd)
	wantNumbers(t, m, 1, 2, 3)
}
