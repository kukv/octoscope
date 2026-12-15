package search

import (
	"fmt"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/text/language"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/golden"
	"github.com/kukv/octoscope/internal/i18n"
)

var goldenWidths = []int{160, 120, 80}

var goldenLanguages = []struct {
	name string
	tag  language.Tag
}{
	{"en", language.English},
	{"ja", language.Japanese},
}

// goldenUpdatedAt and goldenFetchedAt are constants, three hours apart, so a
// recording shows a relative age ("3 hours ago") without going stale a
// minute after it was made.
var (
	goldenUpdatedAt = time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)
	goldenFetchedAt = goldenUpdatedAt.Add(3 * time.Hour)
)

// goldenItems mirrors repo's golden fixtures: a title long enough to clip at
// eighty columns, and a repository name that exercises the column's width.
func goldenItems() []domain.WorkItem {
	return []domain.WorkItem{
		{
			Ref:       domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/octoscope", Number: 42},
			Title:     "レンダリングのパイプラインをまるごと置き換える refactor that nobody asked for",
			Review:    domain.ReviewApproved,
			UpdatedAt: goldenUpdatedAt,
		},
		{
			Ref:       domain.ItemRef{Kind: domain.ItemIssue, Repo: "kukv/a-repository-with-a-name-nobody-would-type-twice", Number: 7},
			Title:     "ラベルの一覧が横に伸びつづける問題",
			UpdatedAt: goldenUpdatedAt,
		},
	}
}

// goldenModel reaches the loaded state through Init and its own reply, not
// by assigning fields the search never sets that way itself.
func goldenModel(t *testing.T, width int, items []domain.WorkItem) Model {
	t.Helper()
	m := New(&fakeSource{items: items})
	m = open(t, m)
	m, _ = m.Update(windowSize(width))
	m.fetchedAt = goldenFetchedAt
	return m
}

// goldenLabels is what the candidates golden state's repository offers.
func goldenLabels() []domain.Label {
	return []domain.Label{
		{Name: "bug", Color: "d73a4a"},
		{Name: "enhancement", Color: "a2eeef"},
		{Name: "documentation", Color: "0075ca"},
	}
}

func windowSize(width int) tea.WindowSizeMsg {
	return tea.WindowSizeMsg{Width: width, Height: 40}
}

// typeInto presses each rune of s in turn, the way the raw query editor is
// actually filled in.
func typeInto(m Model, s string) Model {
	for _, r := range s {
		m, _ = press(m, string(r))
	}
	return m
}

func TestGolden(t *testing.T) {
	for _, lang := range goldenLanguages {
		for _, w := range goldenWidths {
			t.Run(fmt.Sprintf("%s_%d", lang.name, w), func(t *testing.T) {
				i18n.SetLanguage(lang.tag)
				t.Cleanup(func() { i18n.SetLanguage(language.English) })
				// A golden records a missing ID as "!id", so re-recording would
				// accept a typo; the guard is what refuses it.
				record := func(name, view string) {
					golden.Assert(t, fmt.Sprintf("%s_%s_%d", name, lang.name, w), view)
					i18n.AssertNoUnresolvedIDs(t, view)
				}

				loaded := goldenModel(t, w, goldenItems())
				record("search", loaded.View())

				editing := loaded
				editing, _ = press(editing, "e")
				editing = typeInto(editing, " author:kukv")
				record("search_editing", editing.View())

				empty := goldenModel(t, w, nil)
				record("search_empty", empty.View())

				// The first page of a search with more to come, with the
				// cursor on its last row and the page after it out: the
				// count is GitHub's, the badge says how much of it is loaded,
				// and the spinner sits beside it rather than over the rows.
				paged := New(&fakeSource{pages: map[domain.SearchCursor]domain.SearchPage{
					"": {Items: goldenItems(), Total: 1234, Next: "page-2"},
				}})
				paged = open(t, paged)
				paged, _ = paged.Update(windowSize(w))
				paged.fetchedAt = goldenFetchedAt
				paged, _ = press(paged, "l")
				paged, _ = press(paged, "j")
				if paged.fetching != fetchMore {
					t.Fatal("the paged state did not ask for the next page")
				}
				record("search_paged", paged.View())

				// The cursor is moved to FilterLabel and the fetch resolved
				// before the window is sized, since a narrow width would
				// otherwise send j/k to the result pane instead of the
				// filter pane (the same fold-away this tab always has).
				candidates := New(&fakeSource{items: goldenItems(), labels: goldenLabels()})
				candidates = open(t, candidates)
				candidates = withRepo(t, candidates)
				candidates = resolveCandidates(t, candidates, FilterLabel)
				candidates, _ = candidates.Update(windowSize(w))
				candidates.fetchedAt = goldenFetchedAt
				record("search_candidates", candidates.View())

				picker := saveQuery(t, loaded, "urgent", "is:open label:urgent")
				picker = saveQuery(t, picker, "自分のPR", "author:kukv")
				picker, _ = press(picker, "ctrl+o")
				record("search_picker", picker.View())

				naming := loaded
				naming, _ = press(naming, "s")
				naming = typeInto(naming, "自分")
				record("search_naming", naming.View())
			})
		}
	}
}

// saveQuery goes through the same keys a user does to save one: e to open
// the raw editor (which starts filled with the current query, so it is
// cleared first rather than typed into on top of), the query, s to name it,
// enter to commit each. It leaves the model in browse mode with the query
// saved, ready for the next one or for ctrl+o to open the picker.
func saveQuery(t *testing.T, m Model, name, query string) Model {
	t.Helper()
	m, _ = press(m, "e") // openRaw never returns a command
	for range []rune(m.input.Value()) {
		m, _ = press(m, "backspace")
	}
	m = typeInto(m, query)
	m, cmd := press(m, "enter")
	m = resolve(t, m, cmd)
	m, _ = press(m, "s")
	m = typeInto(m, name)
	m, cmd = press(m, "enter")
	m = resolve(t, m, cmd)
	return m
}
