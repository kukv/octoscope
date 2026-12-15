package search

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/kukv/octoscope/internal/app/domain"
)

// maybeMore asks for the page after the rows on screen once the result
// cursor sits on the last of them. It asks nothing while a request is
// already out: a search is about to replace these rows, and a second ask for
// the same page would append it twice.
func (m Model) maybeMore() (Model, tea.Cmd) {
	if m.next == "" || m.fetching != fetchIdle || m.sel < len(m.items)-1 {
		return m, nil
	}
	m.fetching = fetchMore
	m.notice = ""
	return m, runMore(m.src, m.searched, m.next, m.gen)
}

func runMore(src searcher, query string, after domain.SearchCursor, gen int) tea.Cmd {
	return func() tea.Msg {
		page, err := src.SearchItems(context.Background(), query, after)
		if err != nil {
			return errMsg{gen: gen, err: err}
		}
		return moreMsg{gen: gen, page: page}
	}
}

// appendPage puts a page under the rows already shown. A search sorted by
// update reshuffles when something is updated between two pages, so an item
// already listed can come back on the next one; it is left where it was.
// The cursor stays on the row it was on.
func (m Model) appendPage(page domain.SearchPage) Model {
	seen := make(map[domain.ItemRef]bool, len(m.items))
	for _, item := range m.items {
		seen[item.Ref] = true
	}
	items := m.items[:len(m.items):len(m.items)]
	for _, item := range page.Items {
		if !seen[item.Ref] {
			seen[item.Ref] = true
			items = append(items, item)
		}
	}
	m.items = items
	m.total = page.Total
	m.next = page.Next
	m.fetching = fetchIdle
	return m
}
