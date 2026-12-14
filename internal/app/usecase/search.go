package usecase

import (
	"context"

	"github.com/kukv/octoscope/internal/app/domain"
)

// itemSearcher runs a query that names no repository: the Search tab's
// results can come from anywhere the viewer can see.
type itemSearcher interface {
	SearchPage(ctx context.Context, query, after string) (domain.WorkPage, error)
}

type queryStore interface {
	SaveQueries(queries []domain.SavedQuery) error
}

func (u *Usecase) SearchPage(ctx context.Context, query, after string) (domain.WorkPage, error) {
	return u.search.SearchPage(ctx, query, after)
}

func (u *Usecase) SaveQueries(queries []domain.SavedQuery) error {
	return u.queryStore.SaveQueries(queries)
}
