package rms

import (
	"context"
	"iter"
)

// DefaultPageSize is the page size the All methods ask for when their params set no
// Limit.
const DefaultPageSize = 100

// Page is one page of a list.
type Page[T any] struct {
	// Items are the entries on this page.
	Items []T
	// Total counts the matching entries across all pages.
	Total int64
	// Offset is the position of the first entry of this page among all of them.
	Offset int64
	// Limit is the page size asked for, or 0 when RMS chose it (10 by default).
	Limit int64
}

// HasMore reports whether entries follow this page.
func (p *Page[T]) HasMore() bool {
	return p.Offset+int64(len(p.Items)) < p.Total
}

// all walks a list page by page. Offset paging can skip or repeat an entry when the
// list changes during the walk. fetch returns the page that starts at offset and holds
// at most limit entries.
func all[T any](ctx context.Context, offset, limit int64, fetch func(ctx context.Context, offset, limit int64) (*Page[T], error)) iter.Seq2[T, error] {
	if limit <= 0 {
		limit = DefaultPageSize
	}
	return func(yield func(T, error) bool) {
		for {
			page, err := fetch(ctx, offset, limit)
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}
			for _, item := range page.Items {
				if !yield(item, nil) {
					return
				}
			}
			offset += int64(len(page.Items))
			// With a total, walk to it, since RMS may answer with fewer entries than the
			// limit asked for; without one, a short page is the last. An empty page always
			// ends the walk, so a total that shrinks during the walk cannot loop.
			switch {
			case len(page.Items) == 0:
				return
			case page.Total > 0 && offset >= page.Total:
				return
			case page.Total <= 0 && int64(len(page.Items)) < limit:
				return
			}
		}
	}
}
