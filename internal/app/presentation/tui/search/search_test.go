package search

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/text/language"

	tea "charm.land/bubbletea/v2"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/app/presentation/tui/nav"
	"github.com/kukv/octoscope/internal/i18n"
)

type fakeSource struct {
	query    string
	searches int
	after    domain.PageCursor
	items    []domain.WorkItem
	next     domain.PageCursor
	err      error

	labels    []domain.Label
	labelRepo string
	labelErr  error

	users      []string
	authorRepo string
}

func (f *fakeSource) SearchItems(_ context.Context, query string, after domain.PageCursor) (domain.SearchPage, error) {
	f.query = query
	f.after = after
	f.searches++
	return domain.SearchPage{Items: f.items, Next: f.next}, f.err
}

func (f *fakeSource) ListLabels(_ context.Context, repo string) ([]domain.Label, error) {
	f.labelRepo = repo
	return f.labels, f.labelErr
}

func (f *fakeSource) ListAssignees(_ context.Context, repo string) ([]string, error) {
	f.authorRepo = repo
	return f.users, nil
}

func (f *fakeSource) SaveQueries([]domain.SavedQuery) error { return nil }

// fakeStore is a fakeSource whose SaveQueries records what was saved and can
// be made to fail, for the tests that check what actually reaches the
// store rather than only what the model does.
type fakeStore struct {
	fakeSource
	saved []domain.SavedQuery
	saves int
	err   error
}

func (f *fakeStore) SaveQueries(qs []domain.SavedQuery) error {
	f.saved = qs
	f.saves++
	return f.err
}

// newTestModel builds a model on store the way New(src) does elsewhere in
// this file, run past its first search so it starts from the same steady
// state a real run would.
func newTestModel(t *testing.T, store *fakeStore) Model {
	t.Helper()

	m := New(store)
	return open(t, m)
}

// open is the tab coming on screen: the first search runs and its answer is
// fed back to the model that started it.
func open(t *testing.T, m Model) Model {
	t.Helper()

	m, cmd := m.Open()
	return resolve(t, m, cmd)
}

// resolve runs a command the model handed back and feeds its message in, the
// way Bubble Tea would. A batch is expanded and each of its commands run in
// turn, since Bubble Tea itself never hands Update a tea.BatchMsg.
func resolve(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()

	if cmd == nil {
		t.Fatal("no command to run")
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			m = resolve(t, m, c)
		}
		return m
	}
	next, _ := m.Update(msg)
	return next
}

// press sends one key the way the terminal would. Named keys carry their own
// Code, the way repo_test.go's and detail_test.go's key() do; anything else
// is its own Code and Text.
func press(m Model, key string) (Model, tea.Cmd) {
	switch key {
	case "enter":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	case "esc":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	case "space":
		return m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	case "backspace":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	case "ctrl+o":
		return m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	default:
		return m.Update(tea.KeyPressMsg{Code: []rune(key)[0], Text: key})
	}
}

func TestTheFirstSearchAsksForWhatTheFormMeans(t *testing.T) {
	t.Parallel()

	src := &fakeSource{}
	m := New(src)
	open(t, m)

	if src.query != "is:open" {
		t.Errorf("searched for %q, want %q", src.query, "is:open")
	}
}

// A search spans all of GitHub; a tab nobody has opened must not run one just
// because something elsewhere asked for a refresh.
func TestRefreshBeforeOpenDoesNotSearch(t *testing.T) {
	t.Parallel()

	_, cmd := New(&fakeSource{}).Refresh()
	if cmd != nil {
		t.Error("Refresh searched before the tab was ever opened")
	}
}

func TestOpenSearchesOnce(t *testing.T) {
	t.Parallel()

	src := &fakeSource{}
	m := New(src)
	m, cmd := m.Open()
	if cmd == nil {
		t.Fatal("the first Open started no search")
	}
	m = resolve(t, m, cmd)
	if src.searches != 1 {
		t.Fatalf("searches after the first Open = %d, want 1", src.searches)
	}

	if _, cmd := m.Open(); cmd != nil {
		t.Error("a second Open started another search")
	}
}

func TestTheResultsArriveOnTheModel(t *testing.T) {
	t.Parallel()

	src := &fakeSource{items: []domain.WorkItem{{Title: "fix the thing"}}}
	m := New(src)
	m = open(t, m)

	if len(m.items) != 1 || m.items[0].Title != "fix the thing" {
		t.Errorf("items = %v, want the one the source returned", m.items)
	}
	if m.phase != phaseIdle {
		t.Error("still loading after the answer arrived")
	}
}

// A query GitHub rejects is the user's to fix, so what it said has to reach
// the screen -- and the tab must keep working.
func TestARejectedQueryIsReportedOnTheTab(t *testing.T) {
	t.Parallel()

	src := &fakeSource{err: errors.New("gh api: Invalid search query")}
	m := New(src)
	m = open(t, m)

	if m.notice == "" {
		t.Fatal("nothing to show the user about a rejected query")
	}
	if !strings.Contains(m.notice, "Invalid search query") {
		t.Errorf("notice = %q, want what GitHub said", m.notice)
	}
	if m.phase != phaseIdle {
		t.Error("still loading after the failure arrived")
	}
}

// gh missing or a signed-out user is not something the tab can carry on
// past: the root shows its own screen for those.
func TestAFatalFailureGoesToTheRoot(t *testing.T) {
	t.Parallel()

	m := New(&fakeSource{})
	_, cmd := m.Update(errMsg{gen: m.gen, err: domain.ErrBackendUnavailable})
	if cmd == nil {
		t.Fatal("no message went to the root")
	}
	if _, ok := cmd().(FatalMsg); !ok {
		t.Errorf("sent %T, want FatalMsg", cmd())
	}
}

// An answer to a search the user has already typed past must not land.
func TestAnOldAnswerIsDropped(t *testing.T) {
	t.Parallel()

	src := &fakeSource{}
	m := New(src)
	m.gen = 2
	m.items = []domain.WorkItem{{Title: "current"}}
	next, _ := m.Update(itemsMsg{gen: 1, page: domain.SearchPage{Items: []domain.WorkItem{{Title: "stale"}}}})
	if next.items[0].Title != "current" {
		t.Errorf("items = %v, want the stale answer dropped", next.items)
	}
}

func TestSpaceChangesAFilterWithoutSearching(t *testing.T) {
	t.Parallel()

	src := &fakeSource{}
	m := New(src)
	m = open(t, m) // the first search
	src.query = ""

	m, cmd := press(m, " ")
	if m.filters.Value(FilterType) == "all" {
		t.Error("space did not move the filter")
	}
	if cmd != nil {
		t.Error("space started a search; the user is still choosing")
	}
}

func TestEnterOnAFilterRunsTheSearchItBuilt(t *testing.T) {
	t.Parallel()

	src := &fakeSource{}
	m := New(src)
	m = open(t, m)

	m, _ = press(m, " ") // type: all -> pr
	m, cmd := press(m, "enter")
	_ = resolve(t, m, cmd)

	if src.query != "is:open is:pr" {
		t.Errorf("searched for %q, want the filters' query", src.query)
	}
}

// A typed filter takes a value the way the add dialog does: the field opens,
// what is typed lands in it, and enter commits.
func TestTypingIntoAFilterReachesTheQuery(t *testing.T) {
	t.Parallel()

	src := &fakeSource{}
	m := New(src)
	m = open(t, m)

	m, _ = press(m, "j") // type -> state
	m, _ = press(m, "j") // state -> org
	m, _ = press(m, "enter")
	if !m.Capturing() {
		t.Fatal("the field is not open, so the root would act on q and 1")
	}
	for _, r := range "kukv" {
		m, _ = press(m, string(r))
	}
	m, cmd := press(m, "enter")
	m = resolve(t, m, cmd)

	if src.query != "is:open org:kukv" {
		t.Errorf("searched for %q, want the typed org in it", src.query)
	}
	if m.Capturing() {
		t.Error("the field is still open after enter")
	}
}

// The keys the root acts on before the tabs see them must reach the field.
func TestTypingAQuitKeyIntoAFieldTypesIt(t *testing.T) {
	t.Parallel()

	m := New(&fakeSource{})
	m, _ = press(m, "e") // the raw query editor
	for _, r := range "q1q23" {
		m, _ = press(m, string(r))
	}
	if !strings.Contains(m.View(), "q1q23") {
		t.Errorf("the typed query is not on screen:\n%s", m.View())
	}
}

// e edits the query the filters built; the filters are not parsed back out
// of what the user writes.
func TestTheEditedQueryIsWhatIsSearchedFor(t *testing.T) {
	t.Parallel()

	src := &fakeSource{}
	m := New(src)
	m = open(t, m)

	m, _ = press(m, "e")
	for _, r := range " draft:false" {
		m, _ = press(m, string(r))
	}
	m, cmd := press(m, "enter")
	_ = resolve(t, m, cmd)

	if src.query != "is:open draft:false" {
		t.Errorf("searched for %q, want what the user edited", src.query)
	}
}

// A query with nothing in it is not one GitHub runs, so committing an empty
// raw query -- or one of spaces -- means leaving the raw query for what the
// filters build. Kept as typed, the spaces would go to GitHub as the query
// and the filter pane would stay dimmed over filters that no longer apply.
func TestAnEmptyRawQueryGoesBackToTheFilters(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		typed string
	}{
		{"cleared", ""},
		{"spaces only", "   "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			src := &fakeSource{}
			m := New(src)
			m = open(t, m)

			m, _ = press(m, "e")
			for _, r := range " draft:false" {
				m, _ = press(m, string(r))
			}
			m, cmd := press(m, "enter")
			m = resolve(t, m, cmd)
			if src.query != "is:open draft:false" {
				t.Fatalf("setup: searched for %q, want the raw query", src.query)
			}

			m, _ = press(m, "e")
			m, _ = press(m, "ctrl+u") // clears what is left of the cursor: all of it
			for _, r := range tt.typed {
				m, _ = press(m, string(r))
			}
			m, cmd = press(m, "enter")
			m = resolve(t, m, cmd)

			if src.query != "is:open" {
				t.Errorf("searched for %q, want the filters' query", src.query)
			}
			if m.raw != "" {
				t.Errorf("raw = %q, want none", m.raw)
			}
		})
	}
}

// enter on a picked filter must drop a raw query the same way space does:
// otherwise committing "a filter" on top of an edited raw query looks like
// it applied the filter but silently keeps running the untouched raw text.
func TestEnterOnAPickedFilterDropsTheRawQuery(t *testing.T) {
	t.Parallel()

	src := &fakeSource{}
	m := New(src)
	m = open(t, m)

	m, _ = press(m, "e")
	for _, r := range " author:kukv" {
		m, _ = press(m, string(r))
	}
	m, cmd := press(m, "enter")
	m = resolve(t, m, cmd)
	if src.query != "is:open author:kukv" {
		t.Fatalf("setup: searched for %q, want the raw query", src.query)
	}

	m, cmd = press(m, "enter") // cursor is still on FilterType, a picked filter
	resolve(t, m, cmd)

	if src.query != "is:open" {
		t.Errorf("searched for %q, want the filters' query with the raw query dropped", src.query)
	}
}

func TestEnterOnAResultOpensIt(t *testing.T) {
	t.Parallel()

	m := sized(t, 120, []domain.WorkItem{{
		Ref: domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/octoscope", Number: 41},
	}})
	m, _ = press(m, "l")
	_, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter on a result did nothing")
	}
	msg, ok := cmd().(nav.OpenDetailMsg)
	if !ok {
		t.Fatalf("sent %T, want nav.OpenDetailMsg", cmd())
	}
	if msg.Ref.Number != 41 {
		t.Errorf("opened #%d, want #41", msg.Ref.Number)
	}
}

// s names the query before it is saved: saved_queries holds a name and a
// query, and a list of bare query strings is not one a user can pick from.
func TestSavingAsksForANameFirst(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	m := newTestModel(t, store)
	m, _ = press(m, "s")
	if !m.Capturing() {
		t.Fatal("s did not open a field")
	}
	if len(store.saved) != 0 {
		t.Fatalf("s saved before a name was typed: %+v", store.saved)
	}
	m = typeInto(m, "mine")
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter did not start the save")
	}
	resolve(t, m, cmd)
	if len(store.saved) != 1 || store.saved[0].Name != "mine" {
		t.Fatalf("saved = %+v", store.saved)
	}
	if store.saved[0].Query == "" {
		t.Error("the saved entry carries no query")
	}
}

// An empty name would put a blank row in the picker that nothing can
// identify.
func TestAnEmptyNameSavesNothing(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	m := newTestModel(t, store)
	m, _ = press(m, "s")
	m, cmd := press(m, "enter")
	if cmd != nil {
		resolve(t, m, cmd)
	}
	if len(store.saved) != 0 {
		t.Fatalf("an empty name was saved: %+v", store.saved)
	}
}

// esc must leave the tab as it was: a half-typed name is not a query.
func TestEscapeAbandonsTheName(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	m := newTestModel(t, store)
	m, _ = press(m, "s")
	m = typeInto(m, "mine")
	m, _ = press(m, "esc")
	if m.Capturing() {
		t.Error("esc left the field open")
	}
	if len(store.saved) != 0 {
		t.Fatalf("esc saved anyway: %+v", store.saved)
	}
}

// Saving the same name twice replaces it: two rows with one name is a list
// nobody can choose from.
func TestSavingTheSameNameReplacesIt(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	m := newTestModel(t, store)
	m = m.SetSavedQueries([]domain.SavedQuery{{Name: "mine", Query: "is:draft"}})
	m, _ = press(m, "s")
	m = typeInto(m, "mine")
	m, cmd := press(m, "enter")
	resolve(t, m, cmd)
	if len(store.saved) != 1 {
		t.Fatalf("saved = %+v, want one entry", store.saved)
	}
	if store.saved[0].Query != "is:open" {
		t.Errorf("saved[0].Query = %q, want the new query to have replaced the old one", store.saved[0].Query)
	}
}

// A write that fails has to say so: the model keeps the new entry while the
// settings file does not, and the user is the only one who can tell.
func TestAFailedSaveIsReported(t *testing.T) {
	t.Parallel()

	store := &fakeStore{err: errors.New("disk is full")}
	m := newTestModel(t, store)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = press(m, "s")
	m = typeInto(m, "mine")
	m, cmd := press(m, "enter")
	m = resolve(t, m, cmd)
	if !strings.Contains(m.View(), i18n.T("search.save_failed")) {
		t.Errorf("the failure is not on screen:\n%s", m.View())
	}
}

// A failed removal is reported the same way, and it must be visible while
// the popup is still open: esc is the only way out of it, so a notice that
// only shows up after esc arrives too late for the user to connect it to
// the x they just pressed.
func TestTheNoticeShowsWhileThePickerIsOpen(t *testing.T) {
	t.Parallel()

	store := &fakeStore{err: errors.New("disk is full")}
	m := newTestModel(t, store)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = m.SetSavedQueries([]domain.SavedQuery{{Name: "mine", Query: "is:open"}})
	m, _ = press(m, "ctrl+o")
	m, cmd := press(m, "x")
	m = resolve(t, m, cmd)
	if m.mode != modePicker {
		t.Fatal("setup: x closed the popup")
	}
	if !strings.Contains(m.View(), i18n.T("search.save_failed")) {
		t.Errorf("the failure is not on screen while the popup is open:\n%s", m.View())
	}
}

// Under 100 columns the filter pane is not drawn, so a cursor left on it is
// a cursor nothing on screen answers to. j, k, space and enter must not
// silently land on an invisible pane.
func TestNarrowWidthKeepsTheCursorOnWhatIsDrawn(t *testing.T) {
	t.Parallel()

	m := sized(t, 80, []domain.WorkItem{{
		Ref: domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/octoscope", Number: 1},
	}})
	_, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter did nothing; the cursor is stuck on the folded filter pane")
	}
	if _, ok := cmd().(nav.OpenDetailMsg); !ok {
		t.Errorf("sent %T, want nav.OpenDetailMsg", cmd())
	}
}

// Narrowing below the fold takes the filter pane off screen, and a typed
// filter's field is drawn inside it. If mode stayed modeField, every key
// after that would vanish into a field nothing on screen still shows.
func TestNarrowingWhileATypedFieldIsOpenClosesIt(t *testing.T) {
	t.Parallel()

	m := sized(t, 120, nil)
	m, _ = press(m, "j") // type -> state
	m, _ = press(m, "j") // state -> org
	m, _ = press(m, "enter")
	if !m.Capturing() {
		t.Fatal("setup: the field did not open")
	}

	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	if m.Capturing() {
		t.Error("a field left open after the filter pane folded away eats every key silently")
	}
}

// onFilter moves the filter pane's cursor onto id with j/k, the way the user
// would, discarding whatever a landing along the way started.
func onFilter(t *testing.T, m Model, id FilterID) Model {
	t.Helper()

	m, _ = onFilterCmd(t, m, id)
	return m
}

// onFilterCmd is onFilter, but also hands back the tea.Cmd the landing step
// on id produced (nil if id was already the cursor, or if that filter
// already had its candidates), so a caller can check whether a fetch was
// actually started.
func onFilterCmd(t *testing.T, m Model, id FilterID) (Model, tea.Cmd) {
	t.Helper()

	var cmd tea.Cmd
	for m.cursor != id {
		if m.cursor < id {
			m, cmd = press(m, "j")
		} else {
			m, cmd = press(m, "k")
		}
	}
	return m, cmd
}

// withRepo types the golden repository into the repo filter's field, the
// way the user would, and resolves the search that committing a filter
// always starts. Every test that needs a named repository needs this one:
// it is the repository the candidate fixtures below belong to.
func withRepo(t *testing.T, m Model) Model {
	t.Helper()

	m = onFilter(t, m, FilterRepo)
	m, _ = press(m, "enter")
	for _, r := range "kukv/octoscope" {
		m, _ = press(m, string(r))
	}
	m, cmd := press(m, "enter")
	return resolve(t, m, cmd)
}

// resolveCandidates lands on id (FilterLabel or FilterAuthor) and feeds the
// answer of the candidate fetch that landing starts back into Update, the
// way it arrives once repo: names a repository.
func resolveCandidates(t *testing.T, m Model, id FilterID) Model {
	t.Helper()

	m, cmd := onFilterCmd(t, m, id)
	if cmd == nil {
		t.Fatal("no candidate fetch to resolve")
	}
	return resolve(t, m, cmd)
}

// GitHub has no cross-repository list of labels, so there is nothing to
// offer until the search names one repository.
func TestNoCandidatesUntilARepositoryIsNamed(t *testing.T) {
	t.Parallel()

	src := &fakeSource{labels: []domain.Label{{Name: "bug"}}}
	m := New(src)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m = onFilter(t, m, FilterLabel)

	if strings.Contains(m.View(), "bug") {
		t.Errorf("candidates were offered with no repo: in the query:\n%s", m.View())
	}
	if src.labelRepo != "" {
		t.Errorf("asked for the labels of %q", src.labelRepo)
	}
}

func TestTheLabelsOfTheNamedRepositoryAreOffered(t *testing.T) {
	t.Parallel()

	src := &fakeSource{labels: []domain.Label{{Name: "bug"}, {Name: "enhancement"}}}
	m := New(src)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m = withRepo(t, m)
	m = resolveCandidates(t, m, FilterLabel)

	if !strings.Contains(m.View(), "bug") {
		t.Errorf("the repository's labels are not offered:\n%s", m.View())
	}
}

// The same repository is not asked for a second time: the first landing on
// FilterLabel must start a fetch, and a later landing on the same repository
// must not start another one.
func TestTheSameRepositoryIsNotAskedForTwice(t *testing.T) {
	t.Parallel()

	src := &fakeSource{labels: []domain.Label{{Name: "bug"}}}
	m := New(src)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m = withRepo(t, m)

	m, cmd := onFilterCmd(t, m, FilterLabel)
	if cmd == nil {
		t.Fatal("landing on label with a newly named repo did not start a fetch")
	}
	m = resolve(t, m, cmd)

	m = onFilter(t, m, FilterAuthor)
	if _, cmd = onFilterCmd(t, m, FilterLabel); cmd != nil {
		t.Error("asked for the same repository's labels again")
	}
}

// Passing over the label row while its fetch is still out must not start a
// second one for the same repository: the cache only fills when the answer
// lands, and a cursor is faster than the network.
func TestARepositoryBeingFetchedIsNotAskedForAgain(t *testing.T) {
	t.Parallel()

	src := &fakeSource{labels: []domain.Label{{Name: "bug"}}}
	m := New(src)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m = withRepo(t, m)

	m, cmd := onFilterCmd(t, m, FilterLabel)
	if cmd == nil {
		t.Fatal("landing on label did not start a fetch")
	}
	m = onFilter(t, m, FilterReview)
	if _, cmd = onFilterCmd(t, m, FilterLabel); cmd != nil {
		t.Error("asked for the labels again while the first fetch was still out")
	}
}

// An answer for a repository the filter no longer names is dropped, and it
// must not take the in-flight mark of the repository it does name with it.
func TestAStaleAnswerLeavesTheFetchInFlight(t *testing.T) {
	t.Parallel()

	src := &fakeSource{labels: []domain.Label{{Name: "bug"}}}
	m := New(src)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m = withRepo(t, m)

	m, cmd := onFilterCmd(t, m, FilterLabel)
	if cmd == nil {
		t.Fatal("landing on label did not start a fetch")
	}
	m, _ = m.Update(labelCandidatesMsg{repo: "kukv/elsewhere", labels: []domain.Label{{Name: "stale"}}})
	m = onFilter(t, m, FilterReview)
	if _, cmd = onFilterCmd(t, m, FilterLabel); cmd != nil {
		t.Error("a stale answer cleared the mark of the fetch still out")
	}
}

// A failed fetch is not shown, so the only way to get the chips after one is
// to come back to the row. That must still ask again.
func TestAFailedFetchIsAskedForAgain(t *testing.T) {
	t.Parallel()

	src := &fakeSource{labelErr: errors.New("gh: HTTP 502")}
	m := New(src)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m = withRepo(t, m)

	m, cmd := onFilterCmd(t, m, FilterLabel)
	if cmd == nil {
		t.Fatal("landing on label did not start a fetch")
	}
	if msg := cmd(); msg != nil {
		m, _ = m.Update(msg)
	}
	m = onFilter(t, m, FilterReview)
	if _, cmd = onFilterCmd(t, m, FilterLabel); cmd == nil {
		t.Error("a failed fetch was never asked for again")
	}
}

// author: offers the repository's assignable users the same way label: does.
func TestTheAuthorsOfTheNamedRepositoryAreOffered(t *testing.T) {
	t.Parallel()

	// octocat is not part of the repo name on screen, so a match cannot be
	// the repo: value bleeding through instead of an actual chip.
	src := &fakeSource{users: []string{"octocat"}}
	m := New(src)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m = withRepo(t, m)
	m = resolveCandidates(t, m, FilterAuthor)

	if !strings.Contains(m.View(), "octocat") {
		t.Errorf("the repository's authors are not offered:\n%s", m.View())
	}
}

// ctrl+o opens the list of saved queries, and enter runs the one it lands on.
func TestCtrlOOpensTheSavedQueriesAndEnterRunsOne(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, &fakeStore{})
	m = m.SetSavedQueries([]domain.SavedQuery{
		{Name: "mine", Query: "is:open author:@me"},
		{Name: "reviews", Query: "is:open review-requested:@me"},
	})
	m, _ = press(m, "ctrl+o")
	if !strings.Contains(m.View(), "reviews") {
		t.Fatal("the popup does not list the saved queries")
	}
	m, _ = press(m, "j")
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("enter did not run the query")
	}
	if !strings.Contains(m.View(), "review-requested:@me") {
		t.Error("the raw query row does not show what was picked")
	}
}

// x removes the row and writes the rest back, the way the Repos sidebar's x
// does. Without it the only way to drop a query is to edit config.yaml.
func TestXRemovesASavedQueryAndSavesTheRest(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	m := newTestModel(t, store)
	m = m.SetSavedQueries([]domain.SavedQuery{
		{Name: "mine", Query: "is:open author:@me"},
		{Name: "reviews", Query: "is:open review-requested:@me"},
	})
	m, _ = press(m, "ctrl+o")
	m, cmd := press(m, "x")
	if cmd == nil {
		t.Fatal("x did not write the list back")
	}
	resolve(t, m, cmd)
	if len(store.saved) != 1 || store.saved[0].Name != "reviews" {
		t.Fatalf("saved = %+v, want only reviews", store.saved)
	}
	if strings.Contains(m.View(), "mine") {
		t.Error("the removed row is still drawn")
	}
}

// Two saves in flight together run in whichever order their goroutines
// happen to, and the older list written last puts a removed query back. A
// second x waits for the first save and then writes the list as it stands.
func TestASecondSaveWaitsForTheFirst(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	m := newTestModel(t, store)
	m = m.SetSavedQueries([]domain.SavedQuery{
		{Name: "a", Query: "is:open"},
		{Name: "b", Query: "is:pr"},
		{Name: "c", Query: "is:issue"},
	})
	m, _ = press(m, "ctrl+o")
	m, first := press(m, "x")
	m, second := press(m, "x")
	if second != nil {
		t.Fatal("the second x saved while the first save was still out")
	}

	m, again := m.Update(first())
	if again == nil {
		t.Fatal("the first save answered and nothing wrote the list as it now stands")
	}
	_ = resolve(t, m, again)
	if store.saves != 2 {
		t.Fatalf("saves = %d, want 2: the first, then the list as it stands", store.saves)
	}
	if len(store.saved) != 1 || store.saved[0].Name != "c" {
		t.Errorf("saved last = %+v, want only c", store.saved)
	}
}

// Removing the last row leaves the cursor on something that exists.
func TestRemovingTheLastRowKeepsTheCursorInRange(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	m := newTestModel(t, store)
	m = m.SetSavedQueries([]domain.SavedQuery{
		{Name: "a", Query: "is:open"},
		{Name: "b", Query: "is:pr"},
	})
	m, _ = press(m, "ctrl+o")
	m, _ = press(m, "j")
	m, cmd := press(m, "x")
	resolve(t, m, cmd)
	m, _ = press(m, "enter")
	// A picker whose cursor was left one past the end guards enter and does
	// nothing (handlePickerKey's "m.pick >= len(m.saved)" check), so a
	// leftover popup here is the tell that the cursor was not pulled back.
	if m.mode == modePicker {
		t.Fatal("enter did nothing: the cursor was left out of range")
	}
	if !strings.Contains(m.View(), "is:open") {
		t.Error("enter after the removal did not land on the row that is left")
	}
}

// x on an empty list must not panic or write an empty file for nothing.
func TestXOnAnEmptyListDoesNothing(t *testing.T) {
	t.Parallel()

	store := &fakeStore{}
	m := newTestModel(t, store)
	m, _ = press(m, "ctrl+o")
	m, cmd := press(m, "x")
	if cmd != nil {
		resolve(t, m, cmd)
	}
	if len(store.saved) != 0 {
		t.Error("x wrote to the settings file with nothing to remove")
	}
}

// The root acts on q and 3 before a tab sees them. Typing over an open popup
// would quit octoscope or jump tabs.
func TestThePopupHoldsTheKeys(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, &fakeStore{})
	m = m.SetSavedQueries([]domain.SavedQuery{{Name: "mine", Query: "is:open"}})
	m, _ = press(m, "ctrl+o")
	if !m.Capturing() {
		t.Error("the popup does not capture keys")
	}
}

// Reopening the picker starts back on its first row: leaving the cursor
// where a previous visit left it would pick the wrong entry on a bare enter.
func TestReopeningThePickerResetsTheCursor(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, &fakeStore{})
	m = m.SetSavedQueries([]domain.SavedQuery{
		{Name: "a", Query: "is:open"},
		{Name: "b", Query: "is:closed"},
	})
	m, _ = press(m, "ctrl+o")
	m, _ = press(m, "j")
	m, _ = press(m, "esc")
	m, _ = press(m, "ctrl+o")
	m, cmd := press(m, "enter")
	m = resolve(t, m, cmd)
	if !strings.Contains(m.View(), "is:open") {
		t.Errorf("the cursor was left on the previous visit's row:\n%s", m.View())
	}
}

// Nothing saved yet is a state the popup has to say something about, not an
// empty box.
func TestThePopupSaysWhenNothingIsSaved(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, &fakeStore{})
	m, _ = press(m, "ctrl+o")
	if !strings.Contains(m.View(), i18n.T("search.no_saved_queries")) {
		t.Error("the popup does not say the list is empty")
	}
}

// esc closes it and changes nothing.
func TestEscapeClosesThePopup(t *testing.T) {
	t.Parallel()

	m := newTestModel(t, &fakeStore{})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m = m.SetSavedQueries([]domain.SavedQuery{{Name: "mine", Query: "is:open author:@me"}})
	before := m.View()
	m, _ = press(m, "ctrl+o")
	if !strings.Contains(m.View(), "mine") {
		t.Fatal("setup: the popup did not open, so esc closing it proves nothing")
	}
	m, _ = press(m, "esc")
	if m.Capturing() {
		t.Error("esc left the popup open")
	}
	if m.View() != before {
		t.Error("esc changed the tab")
	}
}

// "repo: not set means no candidates" applies to what is drawn, not only to
// what is fetched: clearing repo: must hide labels fetched for the
// repository it used to name, even though they are still cached.
func TestClearingTheRepoHidesItsStaleCandidates(t *testing.T) {
	t.Parallel()

	src := &fakeSource{labels: []domain.Label{{Name: "bug"}}}
	m := New(src)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m = withRepo(t, m)
	m, cmd := onFilterCmd(t, m, FilterLabel)
	m = resolve(t, m, cmd)
	if !strings.Contains(m.View(), "bug") {
		t.Fatal("candidates never showed up; nothing to test clearing against")
	}

	m = onFilter(t, m, FilterRepo)
	m, _ = press(m, "enter")
	for range "kukv/octoscope" {
		m, _ = press(m, "backspace")
	}
	m, cmd = press(m, "enter")
	m = resolve(t, m, cmd)

	m = onFilter(t, m, FilterLabel)
	if strings.Contains(m.View(), "bug") {
		t.Errorf("a stale chip from the since-cleared repo: is still shown:\n%s", m.View())
	}
}

func TestSearchFieldHasNoHelp(t *testing.T) {
	m := newTestModel(t, &fakeStore{})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	help := i18n.T("footer.help")
	if bar := ansi.Strip(m.keyBar()); !strings.Contains(bar, help) {
		t.Errorf("browsing: the key bar dropped %q: %q", help, bar)
	}

	m, _ = press(m, "j") // type -> state
	m, _ = press(m, "j") // state -> org
	m, _ = press(m, "enter")
	if m.mode != modeField {
		t.Fatalf("setup: mode = %v, want modeField", m.mode)
	}
	if bar := ansi.Strip(m.keyBar()); strings.Contains(bar, help) {
		t.Errorf("typing in the field: the key bar offers %q: %q", help, bar)
	}
}

// TestSavedPickerBarListsEveryKey: the saved-query picker opens no help (it
// holds q and the tab keys back like a field does), so its bar is the only
// place its keys are written, j/k included, and all of them must fit at
// ja/80.
func TestSavedPickerBarListsEveryKey(t *testing.T) {
	i18n.SetLanguage(language.Japanese)
	t.Cleanup(func() { i18n.SetLanguage(language.English) })

	m := newTestModel(t, &fakeStore{})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	m = m.SetSavedQueries([]domain.SavedQuery{{Name: "a", Query: "is:open"}, {Name: "b", Query: "is:closed"}})
	m, _ = press(m, "ctrl+o")
	if m.mode != modePicker {
		t.Fatalf("setup: mode = %v, want the picker", m.mode)
	}
	bar := ansi.Strip(m.keyBar())
	for _, id := range []string{"footer.search.cancel", "footer.search.apply", "footer.search.remove", "footer.search.move"} {
		if want := i18n.T(id); !strings.Contains(bar, want) {
			t.Errorf("the picker's bar %q lacks %q", bar, want)
		}
	}
}

// numbered is n results told apart by their number, the first of them from.
func numbered(from, n int) []domain.WorkItem {
	items := make([]domain.WorkItem, n)
	for i := range items {
		items[i].Ref = domain.ItemRef{Kind: domain.ItemPR, Repo: "kukv/octoscope", Number: from + i}
	}
	return items
}

// onResults is the tab with the first page read and the cursor on the
// results, where m reads on.
func onResults(t *testing.T, src *fakeSource) Model {
	t.Helper()

	m, _ := New(src).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m, _ = press(m, "l")
	return m
}

func TestMReadsThePageAfterTheResults(t *testing.T) {
	t.Parallel()

	src := &fakeSource{items: numbered(1, 50), next: "page-2"}
	m := onResults(t, src)
	for range 49 {
		m, _ = press(m, "j")
	}

	src.items, src.next = numbered(51, 3), ""
	m, cmd := press(m, "m")
	m = resolve(t, m, cmd)

	if src.after != "page-2" {
		t.Errorf("asked for the page after %q, want page-2", src.after)
	}
	if len(m.items) != 53 {
		t.Fatalf("%d results, want the first 50 and the 3 after them", len(m.items))
	}
	m, _ = press(m, "j")
	if ref, _ := m.selectedRef(); ref.Number != 51 {
		t.Errorf("the row under the 50th is #%d, want #51", ref.Number)
	}
	if strings.Contains(m.View(), "53+") {
		t.Errorf("the last page still claims there is more:\n%s", m.View())
	}
}

// With nothing after the results, m would fetch the first page again and the
// hint would name a key that does nothing.
func TestMDoesNothingOnTheLastPage(t *testing.T) {
	t.Parallel()

	m := onResults(t, &fakeSource{items: numbered(1, 50)})
	if _, cmd := press(m, "m"); cmd != nil {
		t.Error("m searched with no page left to read")
	}
	if strings.Contains(m.View(), i18n.T("footer.search.more")) {
		t.Errorf("the key bar offers more with no page left:\n%s", m.View())
	}
}

// Both of these would put the same page under the results twice, or a page
// under results about to be replaced.
func TestMDoesNothingWhileAnAnswerIsOut(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"m", "r"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()

			m := onResults(t, &fakeSource{items: numbered(1, 50), next: "page-2"})
			m, _ = press(m, key)
			if _, cmd := press(m, "m"); cmd != nil {
				t.Errorf("m searched while the answer to %s was still out", key)
			}
		})
	}
}

// space changes a filter without searching, so the query the filters mean
// stops being the one the results came from. Reading on with the new one
// would put another search's rows under them.
func TestReadingMoreKeepsToTheQueryTheResultsCameFrom(t *testing.T) {
	t.Parallel()

	src := &fakeSource{items: numbered(1, 50), next: "page-2"}
	m := onResults(t, src)
	m, _ = press(m, "h")
	m, _ = press(m, "space")
	if m.query() == "is:open" {
		t.Fatal("setup: space did not change the query")
	}
	m, _ = press(m, "l")
	m, cmd := press(m, "m")
	resolve(t, m, cmd)

	if src.query != "is:open" {
		t.Errorf("read on with %q, want the query the results came from", src.query)
	}
}

func TestAPageOfAnEarlierSearchIsDropped(t *testing.T) {
	t.Parallel()

	src := &fakeSource{items: numbered(1, 50), next: "page-2"}
	m := onResults(t, src)
	m, more := press(m, "m")
	m, again := press(m, "r")
	src.items = numbered(51, 50)
	late := more()
	src.items = numbered(1, 50)
	m = resolve(t, m, again)
	m, _ = m.Update(late)

	if len(m.items) != 50 {
		t.Errorf("%d results, want only the 50 of the search that ran last", len(m.items))
	}
}

// A failed page costs only itself: what was read stays, and m asks again.
func TestAFailedPageLeavesTheResultsAndCanBeRetried(t *testing.T) {
	t.Parallel()

	src := &fakeSource{items: numbered(1, 50), next: "page-2"}
	m := onResults(t, src)
	src.err = errors.New("gh: HTTP 502")
	m, cmd := press(m, "m")
	m = resolve(t, m, cmd)

	if !strings.Contains(m.View(), "HTTP 502") {
		t.Errorf("the failure is not on screen:\n%s", m.View())
	}
	if len(m.items) != 50 {
		t.Errorf("%d results after the failure, want the 50 already read", len(m.items))
	}

	src.err, src.after = nil, ""
	m, cmd = press(m, "m")
	m = resolve(t, m, cmd)
	if src.after != "page-2" {
		t.Errorf("asked again for the page after %q, want page-2", src.after)
	}
	if m.notice != "" {
		t.Errorf("the notice of the failure is still up: %q", m.notice)
	}
}

// GitHub's cursor counts rows, so an item pushed down between two pages is on
// both of them.
func TestAnItemOnTwoPagesIsListedOnce(t *testing.T) {
	t.Parallel()

	src := &fakeSource{items: numbered(1, 50), next: "page-2"}
	m := onResults(t, src)
	src.items = numbered(50, 50)
	m, cmd := press(m, "m")
	m = resolve(t, m, cmd)

	if len(m.items) != 99 {
		t.Errorf("%d results, want 99: #50 is on both pages", len(m.items))
	}
}

// The rows already read stay on screen, so the heading is what says m did
// anything.
func TestReadingMoreKeepsTheRowsAndSaysSo(t *testing.T) {
	t.Parallel()

	m := onResults(t, &fakeSource{items: numbered(1, 50), next: "page-2"})
	m, _ = press(m, "m")
	view := ansi.Strip(m.View())
	for _, want := range []string{"#1 ", i18n.T("common.loading")} {
		if !strings.Contains(view, want) {
			t.Errorf("%q is not on screen while reading more:\n%s", want, view)
		}
	}
}
