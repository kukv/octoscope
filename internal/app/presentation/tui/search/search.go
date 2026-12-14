package search

import (
	"context"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kukv/octoscope/internal/app/domain"
	"github.com/kukv/octoscope/internal/app/presentation/tui/nav"
	"github.com/kukv/octoscope/internal/browser"
	"github.com/kukv/octoscope/internal/i18n"
)

// searcher runs one GitHub search. The query is built here and means
// nothing to the layer below, which only sends it.
type searcher interface {
	SearchItems(ctx context.Context, query string, after domain.PageCursor) (domain.SearchPage, error)
}

// candidateSource fills the label and author chips under the filter pane:
// GitHub's own listings for one repository. There is no cross-repository
// listing, so these are only asked for once repo: names one.
type candidateSource interface {
	ListLabels(ctx context.Context, repo string) ([]domain.Label, error)
	ListAssignees(ctx context.Context, repo string) ([]string, error)
}

type Source interface {
	searcher
	candidateSource
	queryStore
}

// FatalMsg carries a failure the parent shows on its error screen. Only what
// the user has to act on travels this way; a rejected query stays here as a
// notice (see domain.IsFatal).
type FatalMsg struct{ Err error }

type itemsMsg struct {
	gen   int
	items []domain.WorkItem
	total int
	next  domain.PageCursor
}

type errMsg struct {
	gen int
	err error
}

// moreMsg and moreErrMsg answer a request for the page after the ones shown.
// A failure there is not errMsg's: the rows already shown stay.
type moreMsg struct {
	gen  int
	page domain.SearchPage
}

type moreErrMsg struct {
	gen int
	err error
}

// webErrMsg carries a failure to open the browser. It is not tied to a
// search generation: the query the item came from may since have changed,
// but the browser call that failed has nothing to do with it.
type webErrMsg struct{ err error }

// labelCandidatesMsg and authorCandidatesMsg carry what a repository offers
// for the label and author chips. repo guards against a stale answer: the
// user may have typed a different repo: by the time it arrives. err is never
// shown; it only ends the fetch so the row can ask again.
type labelCandidatesMsg struct {
	repo   string
	labels []domain.Label
	err    error
}

type authorCandidatesMsg struct {
	repo  string
	users []string
	err   error
}

// pane says which half of the split screen j/k and enter act on.
type pane int

const (
	paneFilters pane = iota
	paneResults
)

// mode says which overlay is up: none, a typed filter's field, the raw
// query editor, the field that names a query before it is saved, or the
// saved-query picker. It does not stack with pane (.claude/rules/tui.md).
type mode int

const (
	modeBrowse mode = iota
	modeField
	modeRaw
	modeName
	modePicker
)

type Model struct {
	src Source

	filters Filters
	// raw is what the user typed into the raw query editor, and what a
	// search uses once it is set. Touching a filter clears it, since the
	// filters are not parsed back out of what was typed. Empty means unset:
	// a raw query committed empty goes back to the filters, since an empty
	// query is not one GitHub runs, so the two never need telling apart.
	raw string
	// cursor is the filter pane's own cursor, drawn as its selected row.
	cursor FilterID

	items []domain.WorkItem
	// sel is the cursor into items, drawn by the result pane.
	sel int
	// total is how many results GitHub counts for the search, and next where
	// the page after items starts (empty once there is none). more says that
	// page has been asked for.
	total int
	next  domain.PageCursor
	more  bool
	// searched is the query the rows on screen came from. A filter changed
	// with space does not search, so query() can differ from it, and next
	// only continues this one.
	searched string

	pane  pane
	mode  mode
	input textinput.Model

	// gen counts the searches started. An answer that names an older one is
	// dropped, which is what a query the user has since changed means.
	gen     int
	loading bool

	// notice is what GitHub said about a query it would not run. The tab
	// keeps its filters and its last results; the user edits and tries again.
	notice string

	// saved is the Search tab's saved queries, in the order they were saved.
	saved []domain.SavedQuery
	// saving says a save is out, and saveAgain that saved changed again
	// while it was (see save).
	saving, saveAgain bool
	// pick is the picker's own cursor, drawn as its selected row.
	pick int

	// labelCandidates and authorCandidates are what the named repository
	// offers for the chips under the filter pane, kept with the repo they
	// were fetched for so the same repository is not asked for twice.
	// labelFetching and authorFetching name the repository whose answer is
	// still out, so passing over the row again does not ask a second time.
	labelCandidates      []domain.Label
	labelCandidatesRepo  string
	labelFetching        string
	authorCandidates     []string
	authorCandidatesRepo string
	authorFetching       string

	spin          spinner.Model
	width, height int

	// fetchedAt is when items last arrived, for the rows' relative ages:
	// View must not read the clock itself (.claude/rules/tui.md).
	fetchedAt time.Time

	// open shows a URL. It is browser.Open outside tests: opening a page is
	// not a GitHub call, so it does not go through the backend.
	open func(url string) error
}

func New(src Source) Model {
	s := spinner.New()
	s.Spinner = spinner.Dot
	return Model{src: src, loading: true, spin: s, open: browser.Open}
}

// Capturing says every key belongs to the field or the raw editor while
// either is open. The root acts on q, 1, 2 and 3 before a tab sees them, and
// typing one of those into a query would quit octoscope or jump tabs
// mid-word.
func (m Model) Capturing() bool { return m.mode != modeBrowse }

// query is what a search runs for: the raw query once the user has edited
// one, otherwise what the filters mean.
func (m Model) query() string {
	if m.raw != "" {
		return m.raw
	}
	return m.filters.Query()
}

// Open runs the first search, the first time the tab comes on screen. Nothing
// searches before that: a search spans all of GitHub, and a tab nobody has
// looked at has no use for the answer. Opening it again does nothing.
func (m Model) Open() (Model, tea.Cmd) {
	if m.gen != 0 {
		return m, nil
	}
	m, cmd := m.startSearch()
	return m, tea.Batch(m.spin.Tick, cmd)
}

// Refresh re-runs the current search. The parent calls it after an event
// elsewhere changes what the results show — a submitted review or a merge,
// say — the same way pressing r does. A tab that has never searched has
// nothing out of date to refresh.
func (m Model) Refresh() (Model, tea.Cmd) {
	if m.gen == 0 {
		return m, nil
	}
	return m.startSearch()
}

func (m Model) startSearch() (Model, tea.Cmd) {
	m.gen++
	m.loading = true
	m.notice = ""
	m.total, m.next, m.more = 0, "", false
	m.searched = m.query()
	return m, runSearch(m.src, m.searched, m.gen)
}

func runSearch(src searcher, query string, gen int) tea.Cmd {
	return func() tea.Msg {
		page, err := src.SearchItems(context.Background(), query, "")
		if err != nil {
			return errMsg{gen: gen, err: err}
		}
		return itemsMsg{gen: gen, items: page.Items, total: page.Total, next: page.Next}
	}
}

func runMore(src searcher, query string, after domain.PageCursor, gen int) tea.Cmd {
	return func() tea.Msg {
		page, err := src.SearchItems(context.Background(), query, after)
		if err != nil {
			return moreErrMsg{gen: gen, err: err}
		}
		return moreMsg{gen: gen, page: page}
	}
}

// maybeMore asks for the next page once the cursor is on the last row, and
// only if there is one and it has not been asked for already.
func (m Model) maybeMore() (Model, tea.Cmd) {
	if m.sel != len(m.items)-1 || m.next == "" || m.more {
		return m, nil
	}
	m.more = true
	m.notice = ""
	return m, runMore(m.src, m.searched, m.next, m.gen)
}

// appendPage adds a page's results after the ones shown, leaving out any
// already there: a search sorted by update time can move a result onto the
// next page between two requests.
func (m Model) appendPage(page domain.SearchPage) Model {
	shown := make(map[domain.ItemRef]bool, len(m.items))
	for _, item := range m.items {
		shown[item.Ref] = true
	}
	for _, item := range page.Items {
		if !shown[item.Ref] {
			m.items = append(m.items, item)
			shown[item.Ref] = true
		}
	}
	m.total = page.Total
	m.next = page.Next
	return m
}

func openWeb(open func(url string) error, url string) tea.Cmd {
	return func() tea.Msg {
		if err := open(url); err != nil {
			return webErrMsg{err: err}
		}
		return nil
	}
}

// fetchLabelCandidates and fetchAuthorCandidates ask for one repository's
// chips. A failure here is not shown: the chips are a convenience, and there
// is nothing the user has to act on, so it is dropped rather than taking the
// notice line (.claude/rules/errors.md).
func fetchLabelCandidates(src candidateSource, repo string) tea.Cmd {
	return func() tea.Msg {
		labels, err := src.ListLabels(context.Background(), repo)
		return labelCandidatesMsg{repo: repo, labels: labels, err: err}
	}
}

func fetchAuthorCandidates(src candidateSource, repo string) tea.Cmd {
	return func() tea.Msg {
		users, err := src.ListAssignees(context.Background(), repo)
		return authorCandidatesMsg{repo: repo, users: users, err: err}
	}
}

// maybeFetchCandidates asks for the chips of the filter pane's own cursor,
// once per repository. It is called on every cursor move rather than kept as
// a size-independent effect of the repo filter, since the chips are only
// worth having while the cursor sits on the row they belong to.
func (m Model) maybeFetchCandidates() (Model, tea.Cmd) {
	repo := m.filters.Value(FilterRepo)
	if repo == "" {
		return m, nil
	}
	switch m.cursor {
	case FilterLabel:
		if m.labelCandidatesRepo == repo || m.labelFetching == repo {
			return m, nil
		}
		m.labelFetching = repo
		return m, fetchLabelCandidates(m.src, repo)
	case FilterAuthor:
		if m.authorCandidatesRepo == repo || m.authorFetching == repo {
			return m, nil
		}
		m.authorFetching = repo
		return m, fetchAuthorCandidates(m.src, repo)
	}
	return m, nil
}

func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.paneCols() == 0 {
			m.pane = paneResults
			// A typed filter's field is drawn inside the filter pane, which
			// just folded away; the raw editor draws its own row above the
			// panes regardless of width, so it is left open.
			if m.mode == modeField {
				m.mode = modeBrowse
			}
		}
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case itemsMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		m.items = msg.items
		m.total = msg.total
		m.next = msg.next
		m.loading = false
		m.fetchedAt = time.Now()
		if m.sel >= len(m.items) {
			m.sel = max(len(m.items)-1, 0)
		}
		return m, nil
	case moreMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		m.more = false
		return m.appendPage(msg.page), nil
	case moreErrMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		m.more = false
		if domain.IsFatal(msg.err) {
			return m, func() tea.Msg { return FatalMsg{Err: msg.err} }
		}
		m.notice = msg.err.Error()
		return m, nil
	case errMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		m.loading = false
		if domain.IsFatal(msg.err) {
			return m, func() tea.Msg { return FatalMsg{Err: msg.err} }
		}
		m.notice = msg.err.Error()
		return m, nil
	case webErrMsg:
		m.notice = msg.err.Error()
		return m, nil
	case savedMsg:
		return m.saveDone()
	case saveErrMsg:
		m.notice = i18n.T("search.save_failed") + ": " + msg.err.Error()
		return m.saveDone()
	case labelCandidatesMsg:
		if msg.repo == m.labelFetching {
			m.labelFetching = ""
		}
		if msg.err != nil || msg.repo != m.filters.Value(FilterRepo) {
			return m, nil
		}
		m.labelCandidates = msg.labels
		m.labelCandidatesRepo = msg.repo
		return m, nil
	case authorCandidatesMsg:
		if msg.repo == m.authorFetching {
			m.authorFetching = ""
		}
		if msg.err != nil || msg.repo != m.filters.Value(FilterRepo) {
			return m, nil
		}
		m.authorCandidates = msg.users
		m.authorCandidatesRepo = msg.repo
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch m.mode {
	case modeField:
		return m.handleFieldKey(msg)
	case modeRaw:
		return m.handleRawKey(msg)
	case modeName:
		return m.handleNameKey(msg)
	case modePicker:
		return m.handlePickerKey(msg)
	}
	// ctrl+o is not a per-pane action: either pane opens the same list, so
	// it is handled here rather than inside handleFilterKey or
	// handleResultKey.
	if msg.String() == "ctrl+o" {
		return m.openPicker(), nil
	}
	if m.pane == paneFilters {
		return m.handleFilterKey(msg)
	}
	return m.handleResultKey(msg)
}

// openPicker opens the saved-queries list on its first row.
func (m Model) openPicker() Model {
	m.mode = modePicker
	m.pick = 0
	return m
}

func (m Model) handlePickerKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeBrowse
		return m, nil
	case "j", "down":
		if m.pick < len(m.saved)-1 {
			m.pick++
		}
		return m, nil
	case "k", "up":
		if m.pick > 0 {
			m.pick--
		}
		return m, nil
	case "enter":
		if m.pick < 0 || m.pick >= len(m.saved) {
			return m, nil
		}
		m.raw = m.saved[m.pick].Query
		m.mode = modeBrowse
		return m.startSearch()
	case "x":
		qs, removed := removeSaved(m.saved, m.pick)
		if !removed {
			return m, nil
		}
		m.saved = qs
		m.pick = min(m.pick, len(qs)-1)
		return m.save()
	}
	return m, nil
}

func (m Model) handleFilterKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "j", "down":
		if m.cursor < filterCount-1 {
			m.cursor++
		}
		return m.maybeFetchCandidates()
	case "k", "up":
		if m.cursor > 0 {
			m.cursor--
		}
		return m.maybeFetchCandidates()
	case "space":
		m.filters = m.filters.Cycle(m.cursor)
		m.raw = ""
		return m, nil
	case "enter":
		if m.cursor.Choices() != nil {
			// space (above) clears raw when it moves a picked filter; enter
			// on the same row must mean the same thing, or committing a
			// filter here would silently run the untouched raw query
			// instead of what the filters now mean.
			m.raw = ""
			return m.startSearch()
		}
		return m.openField(), nil
	case "l", "right":
		if m.paneCols() > 0 {
			m.pane = paneResults
		}
		return m, nil
	case "e":
		return m.openRaw(), nil
	case "s":
		return m.openName(), nil
	case "r":
		return m.startSearch()
	}
	return m, nil
}

func (m Model) handleResultKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "j", "down":
		if m.sel < len(m.items)-1 {
			m.sel++
		}
		return m.maybeMore()
	case "k", "up":
		if m.sel > 0 {
			m.sel--
		}
		return m, nil
	case "h", "left":
		if m.paneCols() > 0 {
			m.pane = paneFilters
		}
		return m, nil
	case "enter":
		ref, ok := m.selectedRef()
		if !ok {
			return m, nil
		}
		return m, func() tea.Msg { return nav.OpenDetailMsg{Ref: ref} }
	case "d":
		ref, ok := m.selectedRef()
		// An issue has no diff. Opening an empty diff view would be a worse
		// answer than doing nothing.
		if !ok || ref.Kind != domain.ItemPR {
			return m, nil
		}
		return m, func() tea.Msg { return nav.OpenDiffMsg{Ref: ref} }
	case "o":
		if len(m.items) == 0 {
			return m, nil
		}
		return m, openWeb(m.open, m.items[m.sel].URL)
	case "e":
		return m.openRaw(), nil
	case "s":
		return m.openName(), nil
	case "r":
		return m.startSearch()
	}
	return m, nil
}

// selectedRef names the item under the result cursor. ok is false when
// there is nothing to select.
func (m Model) selectedRef() (domain.ItemRef, bool) {
	if m.sel < 0 || m.sel >= len(m.items) {
		return domain.ItemRef{}, false
	}
	return m.items[m.sel].Ref, true
}

// openField opens the input for the typed filter under the cursor, sized to
// the value column so a long name scrolls inside it rather than pushing the
// result pane's rule out of line.
func (m Model) openField() Model {
	m.mode = modeField
	m.input = textinput.New()
	m.input.SetValue(m.filters.Value(m.cursor))
	m.input.SetWidth(max(filterPaneWidth-filterNameWidth-promptCols-cursorCol, 1))
	m.input.Focus()
	return m
}

// openRaw opens the raw query editor on what the filters currently mean, or
// on what was last typed into it.
func (m Model) openRaw() Model {
	m.mode = modeRaw
	m.input = textinput.New()
	m.input.SetValue(m.query())
	if m.width > 0 {
		m.input.SetWidth(max(m.width-len("q ")-promptCols-cursorCol, 1))
	}
	m.input.Focus()
	return m
}

// openName opens the field that names a query before it is saved: saved
// queries hold a name, and a bare query string is not one a user can pick
// from later.
func (m Model) openName() Model {
	m.mode = modeName
	m.input = textinput.New()
	if m.width > 0 {
		// -1 for the space that separates search.save_prompt from the field
		// in queryRow.
		m.input.SetWidth(max(m.width-ansi.StringWidth(i18n.T("search.save_prompt"))-1-promptCols-cursorCol, 1))
	}
	m.input.Focus()
	return m
}

func (m Model) handleFieldKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeBrowse
		return m, nil
	case "enter":
		m.filters = m.filters.Set(m.cursor, m.input.Value())
		m.raw = ""
		m.mode = modeBrowse
		return m.startSearch()
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) handleRawKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeBrowse
		return m, nil
	case "enter":
		// Spaces alone are no query either: GitHub would be asked for
		// nothing, so they go back to the filters the way an empty one does.
		m.raw = m.input.Value()
		if strings.TrimSpace(m.raw) == "" {
			m.raw = ""
		}
		m.mode = modeBrowse
		return m.startSearch()
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) handleNameKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeBrowse
		return m, nil
	case "enter":
		name := strings.TrimSpace(m.input.Value())
		m.mode = modeBrowse
		if name == "" {
			return m, nil
		}
		m.saved = upsert(m.saved, domain.SavedQuery{Name: name, Query: m.query()})
		return m.save()
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}
