// Package search provides search functionality with dual-mode runtime:
// BlugeMode (full-featured) and MemoryMode (fallback for when Bluge is unavailable).
package search

import (
	"context"

	"github.com/eval-prompt/internal/service"
)

// Searcher is the interface for asset search functionality.
// Implementations can be backed by Bluge (full-text search) or in-memory fallback.
type Searcher interface {
	// Search searches for assets matching the query and filters.
	// Returns a list of asset summaries ordered by relevance.
	Search(ctx context.Context, query string, filters service.SearchFilters) ([]service.AssetSummary, error)

	// IndexAsset adds or updates an asset in the search index.
	IndexAsset(asset service.Asset) error

	// DeleteAsset removes an asset from the search index.
	DeleteAsset(ctx context.Context, id string) error

	// Close releases any resources held by the searcher.
	Close() error

	// RebuildProgress returns the current progress of index rebuilding.
	// Returns current count, total count, and state string.
	RebuildProgress() (current, total int, state string)
}