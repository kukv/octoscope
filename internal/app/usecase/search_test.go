package usecase

import (
	"context"
	"slices"
	"testing"

	"github.com/kukv/octoscope/internal/app/domain"
)

type fakeSearcher struct {
	searchQuery string
	after       domain.PageCursor
	err         error
}

func (f *fakeSearcher) SearchItems(_ context.Context, query string, after domain.PageCursor) (domain.SearchPage, error) {
	f.searchQuery = query
	f.after = after
	return domain.SearchPage{}, f.err
}

func TestSearchItemsReachesTheGitHubLayer(t *testing.T) {
	t.Parallel()

	f := &fakeSearcher{}
	u := &Usecase{search: f}
	if _, err := u.SearchItems(t.Context(), "is:open is:pr", "p2"); err != nil {
		t.Fatalf("SearchItems: %v", err)
	}
	if f.searchQuery != "is:open is:pr" || f.after != "p2" {
		t.Errorf("the search reached the layer as (%q, %q)", f.searchQuery, f.after)
	}
}

type fakeQueryStore struct {
	saved []domain.SavedQuery
	err   error
}

func (f *fakeQueryStore) SaveQueries(queries []domain.SavedQuery) error {
	f.saved = queries
	return f.err
}

func TestSaveQueriesReachesTheStore(t *testing.T) {
	t.Parallel()

	store := &fakeQueryStore{}
	u := &Usecase{queryStore: store}
	want := []domain.SavedQuery{{Name: "mine", Query: "is:open author:@me"}}
	if err := u.SaveQueries(want); err != nil {
		t.Fatalf("SaveQueries: %v", err)
	}
	if !slices.Equal(store.saved, want) {
		t.Errorf("store holds %+v, want %+v", store.saved, want)
	}
}
