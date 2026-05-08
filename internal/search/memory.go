// Package search provides search functionality with dual-mode runtime:
// BlugeMode (full-featured) and MemoryMode (fallback for when Bluge is unavailable).
package search

import (
	"context"
	"sort"
	"strings"
	"sync"

	"github.com/eval-prompt/internal/service"
)

// MemorySearcher implements Searcher interface using in-memory substring matching.
// It serves as a fallback when Bluge mode is unavailable or disabled.
// Limitations: no tokenization, no synonyms, no field weights, O(n) time complexity.
type MemorySearcher struct {
	mu      sync.RWMutex
	assets  map[string]*memoryAsset
	current int
	total   int
	state   string
}

type memoryAsset struct {
	asset  service.Asset
	detail *service.AssetDetail
}

// NewMemorySearcher creates a new in-memory searcher.
func NewMemorySearcher() *MemorySearcher {
	return &MemorySearcher{
		assets: make(map[string]*memoryAsset),
		state:  "idle",
	}
}

// Ensure MemorySearcher implements Searcher.
var _ Searcher = (*MemorySearcher)(nil)

// Search searches for assets matching the query and filters.
// Uses simple substring matching on name, description, and keywords.
func (s *MemorySearcher) Search(ctx context.Context, query string, filters service.SearchFilters) ([]service.AssetSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var results []service.AssetSummary
	for _, entry := range s.assets {
		if matchAsset(entry.detail, query, filters) {
			var latestScore *float64
			if len(entry.detail.Snapshots) > 0 {
				latestScore = entry.detail.Snapshots[0].EvalScore
			}
			results = append(results, service.AssetSummary{
				ID:          entry.asset.ID,
				Name:        entry.asset.Name,
				Description: entry.asset.Description,
				AssetType:   entry.asset.AssetType,
				Category:    entry.asset.Category,
				Tags:        entry.asset.Tags,
				State:       entry.asset.State,
				LatestScore: latestScore,
				Keywords:    entry.detail.Keywords,
				UpdatedAt:   entry.asset.UpdatedAt,
			})
		}
	}

	// Sort by UpdatedAt descending (most recent first), then by ID ascending for stability
	sort.Slice(results, func(i, j int) bool {
		if results[i].UpdatedAt.Equal(results[j].UpdatedAt) {
			return results[i].ID < results[j].ID
		}
		return results[i].UpdatedAt.After(results[j].UpdatedAt)
	})

	return results, nil
}

// IndexAsset adds or updates an asset in the search index.
func (s *MemorySearcher) IndexAsset(asset service.Asset) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.assets[asset.ID] = &memoryAsset{
		asset: asset,
		detail: &service.AssetDetail{
			ID:          asset.ID,
			Name:        asset.Name,
			Description: asset.Description,
			AssetType:   asset.AssetType,
			Category:    asset.Category,
			Tags:        asset.Tags,
			State:       asset.State,
			AssetPath:   asset.AssetPath,
			Snapshots:   []service.SnapshotSummary{},
			Labels:      []service.LabelInfo{},
		},
	}
	return nil
}

// DeleteAsset removes an asset from the search index.
func (s *MemorySearcher) DeleteAsset(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.assets, id)
	return nil
}

// Close is a no-op for MemorySearcher as it holds no external resources.
func (s *MemorySearcher) Close() error {
	return nil
}

// RebuildProgress returns the current state of the index.
// For MemorySearcher, state is always "idle" as indexing is synchronous.
func (s *MemorySearcher) RebuildProgress() (current, total int, state string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current, s.total, s.state
}

// matchAsset returns true if the asset matches the query and filters.
// Uses pure substring matching (case-insensitive) on name, description, tags, and keywords.
func matchAsset(detail *service.AssetDetail, query string, filters service.SearchFilters) bool {
	// Query match: substring in name, description, tags, or keywords
	if query != "" {
		q := strings.ToLower(query)
		match := false
		if strings.Contains(strings.ToLower(detail.Name), q) {
			match = true
		}
		if strings.Contains(strings.ToLower(detail.Description), q) {
			match = true
		}
		// Search in tags
		for _, tag := range detail.Tags {
			if strings.Contains(strings.ToLower(tag), q) {
				match = true
				break
			}
		}
		// Search in keywords (LLM-generated)
		for _, kw := range detail.Keywords {
			if strings.Contains(strings.ToLower(kw), q) {
				match = true
				break
			}
		}
		if !match {
			return false
		}
	}

	// AssetType filter: exact match
	if filters.AssetType != "" && filters.AssetType != detail.AssetType {
		return false
	}

	// State filter: exact match
	if filters.State != "" && filters.State != detail.State {
		return false
	}

	// Category filter: exact match
	if filters.Category != "" && filters.Category != detail.Category {
		return false
	}

	// Tags filter: asset must have at least one of the specified tags
	if len(filters.Tags) > 0 {
		hasTag := false
		for _, filterTag := range filters.Tags {
			for _, assetTag := range detail.Tags {
				if filterTag == assetTag {
					hasTag = true
					break
				}
			}
			if hasTag {
				break
			}
		}
		if !hasTag {
			return false
		}
	}

	// Label filter is not applicable to in-memory implementation
	_ = filters.Label

	return true
}

// SetProgress updates the rebuild progress counters.
// This is used by the controller to track rebuild state.
func (s *MemorySearcher) SetProgress(current, total int, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current = current
	s.total = total
	s.state = state
}

// SetState updates the current state string.
func (s *MemorySearcher) SetState(state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = state
}