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
	items    []domain.WorkItem
	err      error

	labels    []domain.Label
	labelRepo string
	labelErr  error

	users      []string
	authorRepo string
}

func (f *fakeSource) SearchItems(_ context.Context, query string) ([]domain.WorkItem, error) {
	f.query = query
	f.searches++
	return f.items, f.err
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
	case "tab":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	case "shift+tab":
		return m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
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
	if m.loading {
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
	if m.loading {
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
	next, _ := m.Update(itemsMsg{gen: 1, items: []domain.WorkItem{{Title: "stale"}}})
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

// fieldWithCandidates is the field of id left open on a 120-column screen,
// with what src offers for the named repository already there.
func fieldWithCandidates(t *testing.T, src *fakeSource, id FilterID) Model {
	t.Helper()

	m := New(src)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m = withRepo(t, m)
	m = resolveCandidates(t, m, id)
	m, _ = press(m, "enter")
	if m.mode != modeField {
		t.Fatalf("setup: mode = %v, want modeField", m.mode)
	}
	return m
}

func TestPickingAChipFillsTheFilter(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name      string
		id        FilterID
		value     string
		qualifier string
	}{
		{"label", FilterLabel, "good first issue", `label:"good first issue"`},
		{"author", FilterAuthor, "hubot", "author:hubot"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			src := &fakeSource{
				labels: []domain.Label{{Name: "bug"}, {Name: "good first issue"}},
				users:  []string{"octocat", "hubot"},
			}
			m := fieldWithCandidates(t, src, tt.id)
			m, _ = press(m, "tab")
			m, _ = press(m, "tab")
			m, cmd := press(m, "enter")
			m = resolve(t, m, cmd)

			if got := m.filters.Value(tt.id); got != tt.value {
				t.Errorf("the filter holds %q, want %q", got, tt.value)
			}
			if !strings.Contains(src.query, tt.qualifier) {
				t.Errorf("searched for %q, want it to carry %q", src.query, tt.qualifier)
			}
		})
	}
}

func TestPickingWrapsAround(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name string
		keys []string
		want string
	}{
		{"tab past the last", []string{"tab", "tab", "tab", "tab"}, "bug"},
		{"shift+tab before the first", []string{"tab", "shift+tab"}, "wontfix"},
		{"shift+tab with nothing picked", []string{"shift+tab"}, "wontfix"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			src := &fakeSource{labels: []domain.Label{{Name: "bug"}, {Name: "docs"}, {Name: "wontfix"}}}
			m := fieldWithCandidates(t, src, FilterLabel)
			for _, k := range tt.keys {
				m, _ = press(m, k)
			}
			if got := m.input.Value(); got != tt.want {
				t.Errorf("the field holds %q, want %q", got, tt.want)
			}
		})
	}
}

// What is picked can be typed onto, so the field's cursor has to follow the
// name it was just given rather than stay where the old text left it.
func TestTypingAfterPickingGoesOnTheEnd(t *testing.T) {
	t.Parallel()

	src := &fakeSource{labels: []domain.Label{{Name: "bug"}, {Name: "documentation"}}}
	m := fieldWithCandidates(t, src, FilterLabel)
	m, _ = press(m, "tab")
	m, _ = press(m, "tab")
	m, _ = press(m, "x")
	if got := m.input.Value(); got != "documentationx" {
		t.Errorf("the field holds %q, want %q", got, "documentationx")
	}
}

func TestEscapeAfterPickingKeepsTheFilter(t *testing.T) {
	t.Parallel()

	src := &fakeSource{labels: []domain.Label{{Name: "bug"}}}
	m := fieldWithCandidates(t, src, FilterLabel)
	m, _ = press(m, "tab")
	if got := m.input.Value(); got != "bug" {
		t.Fatalf("setup: the field holds %q, so esc has nothing to undo", got)
	}
	m, cmd := press(m, "esc")
	if got := m.filters.Value(FilterLabel); got != "" {
		t.Errorf("esc left %q in the filter", got)
	}
	if cmd != nil {
		t.Error("esc started a search")
	}
}

// tab with nothing to pick from must not throw away what was typed, and the
// key bar must not offer it.
func TestTabWithoutCandidatesChangesNothing(t *testing.T) {
	t.Parallel()

	for _, id := range []FilterID{FilterOrg, FilterLabel, FilterAuthor} {
		m := New(&fakeSource{labels: []domain.Label{{Name: "bug"}}, users: []string{"octocat"}})
		m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		m = open(t, m)
		m = onFilter(t, m, id)
		m, _ = press(m, "enter")
		m = typeInto(m, "ku")
		for _, k := range []string{"tab", "shift+tab"} {
			m, _ = press(m, k)
			if got := m.input.Value(); got != "ku" {
				t.Errorf("filter %d: %s turned the field into %q", id, k, got)
			}
		}
		if bar := ansi.Strip(m.keyBar()); strings.Contains(bar, i18n.T("footer.search.pick")) {
			t.Errorf("filter %d: the key bar offers candidates there are none of: %q", id, bar)
		}
	}
}

// The field can be opened faster than GitHub answers.
func TestCandidatesArrivingWhileTheFieldIsOpenCanBePicked(t *testing.T) {
	t.Parallel()

	m := New(&fakeSource{labels: []domain.Label{{Name: "bug"}}})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = open(t, m)
	m = withRepo(t, m)
	m, fetch := onFilterCmd(t, m, FilterLabel)
	m, _ = press(m, "enter")
	m = resolve(t, m, fetch)
	m, _ = press(m, "tab")
	if got := m.input.Value(); got != "bug" {
		t.Errorf("the field holds %q, want %q", got, "bug")
	}
}

// The field opens no help, so its bar is the only place the candidate keys
// are written. A hundred columns is the narrowest the field is drawn at.
func TestTheFieldsBarNamesTheCandidateKeys(t *testing.T) {
	i18n.SetLanguage(language.Japanese)
	t.Cleanup(func() { i18n.SetLanguage(language.English) })

	m := fieldWithCandidates(t, &fakeSource{labels: []domain.Label{{Name: "bug"}}}, FilterLabel)
	m, _ = m.Update(tea.WindowSizeMsg{Width: minPaneWidth, Height: 40})
	bar := ansi.Strip(m.keyBar())
	for _, want := range []string{"tab/shift+tab:", i18n.T("footer.search.cancel"), i18n.T("footer.search.apply")} {
		if !strings.Contains(bar, want) {
			t.Errorf("the field's bar %q lacks %q", bar, want)
		}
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
