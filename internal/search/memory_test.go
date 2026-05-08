package search

import (
	"context"
	"testing"
	"time"

	"github.com/eval-prompt/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMemorySearcher_Search_BasicSubstring(t *testing.T) {
	searcher := NewMemorySearcher()

	// Index test assets
	assets := []service.Asset{
		{
			ID:          "asset-1",
			Name:        "Calculator Skill",
			Description: "A calculator for math operations",
			AssetType:   "skill",
			Category:    "content",
			Tags:        []string{"math", "tool"},
			State:       "published",
			UpdatedAt:   time.Now(),
		},
		{
			ID:          "asset-2",
			Name:        "Search API",
			Description: "API for searching documents",
			AssetType:   "api",
			Category:    "content",
			Tags:        []string{"search", "query"},
			State:       "published",
			UpdatedAt:   time.Now().Add(-time.Hour),
		},
		{
			ID:          "asset-3",
			Name:        "Code Review Bot",
			Description: "Automated code review assistant",
			AssetType:   "agent",
			Category:    "automation",
			Tags:        []string{"code", "review"},
			State:       "draft",
			UpdatedAt:   time.Now().Add(-2 * time.Hour),
		},
	}

	for _, asset := range assets {
		err := searcher.IndexAsset(asset)
		require.NoError(t, err)
	}

	tests := []struct {
		name     string
		query    string
		expected []string // expected asset IDs in results
	}{
		{
			name:     "search by name",
			query:    "calculator",
			expected: []string{"asset-1"},
		},
		{
			name:     "search by description",
			query:    "math",
			expected: []string{"asset-1"},
		},
		{
			name:     "search by tag",
			query:    "code",
			expected: []string{"asset-3"},
		},
		{
			name:     "search by partial match",
			query:    "calc",
			expected: []string{"asset-1"},
		},
		{
			name:     "search case insensitive",
			query:    "CALCULATOR",
			expected: []string{"asset-1"},
		},
		{
			name:     "search multiple words partial",
			query:    "api",
			expected: []string{"asset-2"},
		},
		{
			name:     "no results",
			query:    "nonexistent",
			expected: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			results, err := searcher.Search(context.Background(), tt.query, service.SearchFilters{})
			require.NoError(t, err)

			resultIDs := make([]string, len(results))
			for i, r := range results {
				resultIDs[i] = r.ID
			}

			assert.Equal(t, tt.expected, resultIDs)
		})
	}
}

func TestMemorySearcher_Search_Filters(t *testing.T) {
	searcher := NewMemorySearcher()

	// Index test assets with different attributes
	assets := []service.Asset{
		{
			ID:        "asset-1",
			Name:      "Published Skill",
			AssetType: "skill",
			Category:  "content",
			Tags:      []string{"math", "tool"},
			State:     "published",
			UpdatedAt: time.Now(),
		},
		{
			ID:        "asset-2",
			Name:      "Draft Agent",
			AssetType: "agent",
			Category:  "automation",
			Tags:      []string{"code", "review"},
			State:     "draft",
			UpdatedAt: time.Now().Add(-time.Hour),
		},
		{
			ID:        "asset-3",
			Name:      "Another Published Skill",
			AssetType: "skill",
			Category:  "education",
			Tags:      []string{"math", "teaching"},
			State:     "published",
			UpdatedAt: time.Now().Add(-2 * time.Hour),
		},
		{
			ID:        "asset-4",
			Name:      "Archived API",
			AssetType: "api",
			Category:  "content",
			Tags:      []string{"deprecated"},
			State:     "archived",
			UpdatedAt: time.Now().Add(-3 * time.Hour),
		},
	}

	for _, asset := range assets {
		err := searcher.IndexAsset(asset)
		require.NoError(t, err)
	}

	tests := []struct {
		name        string
		query       string
		filters     service.SearchFilters
		expectedIDs []string
	}{
		{
			name:        "filter by asset_type",
			query:       "",
			filters:     service.SearchFilters{AssetType: "skill"},
			expectedIDs: []string{"asset-1", "asset-3"},
		},
		{
			name:        "filter by state",
			query:       "",
			filters:     service.SearchFilters{State: "published"},
			expectedIDs: []string{"asset-1", "asset-3"},
		},
		{
			name:        "filter by category",
			query:       "",
			filters:     service.SearchFilters{Category: "content"},
			expectedIDs: []string{"asset-1", "asset-4"},
		},
		{
			name:        "filter by tags",
			query:       "",
			filters:     service.SearchFilters{Tags: []string{"math"}},
			expectedIDs: []string{"asset-1", "asset-3"},
		},
		{
			name:        "filter by tags with multiple matches",
			query:       "",
			filters:     service.SearchFilters{Tags: []string{"tool"}},
			expectedIDs: []string{"asset-1"},
		},
		{
			name:        "query with asset_type filter",
			query:       "skill",
			filters:     service.SearchFilters{AssetType: "skill"},
			expectedIDs: []string{"asset-1", "asset-3"},
		},
		{
			name:        "query with state filter",
			query:       "published",
			filters:     service.SearchFilters{State: "published"},
			expectedIDs: []string{"asset-1", "asset-3"},
		},
		{
			name:        "query with no matching filter",
			query:       "",
			filters:     service.SearchFilters{AssetType: "nonexistent"},
			expectedIDs: []string{},
		},
		{
			name:        "combined filters - asset_type and state",
			query:       "",
			filters:     service.SearchFilters{AssetType: "skill", State: "published"},
			expectedIDs: []string{"asset-1", "asset-3"},
		},
		{
			name:        "combined filters - state and tag",
			query:       "",
			filters:     service.SearchFilters{State: "published", Tags: []string{"math"}},
			expectedIDs: []string{"asset-1", "asset-3"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			results, err := searcher.Search(context.Background(),tt.query, tt.filters)
			require.NoError(t, err)

			resultIDs := make([]string, len(results))
			for i, r := range results {
				resultIDs[i] = r.ID
			}

			assert.Equal(t, tt.expectedIDs, resultIDs)
		})
	}
}

func TestMemorySearcher_Search_EdgeCases(t *testing.T) {
	searcher := NewMemorySearcher()

	// Index one asset
	assets := []service.Asset{
		{
			ID:          "asset-1",
			Name:        "Test Asset",
			Description: "A test asset",
			AssetType:   "skill",
			State:       "published",
			UpdatedAt:   time.Now(),
		},
	}
	for _, asset := range assets {
		err := searcher.IndexAsset(asset)
		require.NoError(t, err)
	}

	t.Run("empty query returns all assets", func(t *testing.T) {
		results, err := searcher.Search(context.Background(),"", service.SearchFilters{})
		require.NoError(t, err)
		assert.Len(t, results, 1)
	})

	t.Run("empty query with filter", func(t *testing.T) {
		results, err := searcher.Search(context.Background(),"", service.SearchFilters{AssetType: "skill"})
		require.NoError(t, err)
		assert.Len(t, results, 1)
	})

	t.Run("empty query with non-matching filter", func(t *testing.T) {
		results, err := searcher.Search(context.Background(),"", service.SearchFilters{AssetType: "nonexistent"})
		require.NoError(t, err)
		assert.Len(t, results, 0)
	})

	t.Run("search with no indexed assets", func(t *testing.T) {
		emptySearcher := NewMemorySearcher()
		results, err := emptySearcher.Search(context.Background(),"anything", service.SearchFilters{})
		require.NoError(t, err)
		assert.Len(t, results, 0)
	})

	t.Run("search with empty name asset", func(t *testing.T) {
		emptySearcher := NewMemorySearcher()
		err := emptySearcher.IndexAsset(service.Asset{
			ID:        "asset-empty",
			Name:      "",
			AssetType: "skill",
			State:     "published",
			UpdatedAt: time.Now(),
		})
		require.NoError(t, err)
		results, err := emptySearcher.Search(context.Background(),"test", service.SearchFilters{})
		require.NoError(t, err)
		assert.Len(t, results, 0)
	})

	t.Run("delete removes asset from search", func(t *testing.T) {
		searcher := NewMemorySearcher()
		err := searcher.IndexAsset(service.Asset{
			ID:        "to-delete",
			Name:      "Will be deleted",
			AssetType: "skill",
			State:     "published",
			UpdatedAt: time.Now(),
		})
		require.NoError(t, err)

		results, err := searcher.Search(context.Background(),"deleted", service.SearchFilters{})
		require.NoError(t, err)
		assert.Len(t, results, 1)

		err = searcher.DeleteAsset(context.Background(), "to-delete")
		require.NoError(t, err)

		results, err = searcher.Search(context.Background(),"deleted", service.SearchFilters{})
		require.NoError(t, err)
		assert.Len(t, results, 0)
	})
}

func TestMemorySearcher_IndexAsset(t *testing.T) {
	searcher := NewMemorySearcher()

	asset := service.Asset{
		ID:          "test-asset",
		Name:        "Test Asset",
		Description: "Test description",
		AssetType:   "skill",
		Category:    "content",
		Tags:        []string{"test", "unit"},
		State:       "published",
		UpdatedAt:   time.Now(),
	}

	err := searcher.IndexAsset(asset)
	require.NoError(t, err)

	results, err := searcher.Search(context.Background(),"test", service.SearchFilters{})
	require.NoError(t, err)
	require.Len(t, results, 1)
	assert.Equal(t, "test-asset", results[0].ID)
	assert.Equal(t, "Test Asset", results[0].Name)
	assert.Equal(t, "skill", results[0].AssetType)
}

func TestMemorySearcher_RebuildProgress(t *testing.T) {
	searcher := NewMemorySearcher()

	current, total, state := searcher.RebuildProgress()
	assert.Equal(t, 0, current)
	assert.Equal(t, 0, total)
	assert.Equal(t, "idle", state)

	searcher.SetProgress(5, 10, "rebuilding")
	current, total, state = searcher.RebuildProgress()
	assert.Equal(t, 5, current)
	assert.Equal(t, 10, total)
	assert.Equal(t, "rebuilding", state)
}

func TestMemorySearcher_Close(t *testing.T) {
	searcher := NewMemorySearcher()
	err := searcher.Close()
	require.NoError(t, err)
}

func TestMatchAsset_Keywords(t *testing.T) {
	searcher := NewMemorySearcher()

	// Asset with keywords (via AssetDetail)
	err := searcher.IndexAsset(service.Asset{
		ID:        "kw-asset",
		Name:      "Test Asset",
		AssetType: "skill",
		State:     "published",
		UpdatedAt: time.Now(),
	})
	require.NoError(t, err)

	// Search in keywords - MemorySearcher uses AssetDetail.Keywords
	// Currently keywords are initialized as empty in IndexAsset
	results, err := searcher.Search(context.Background(),"nonexistent", service.SearchFilters{})
	require.NoError(t, err)
	assert.Len(t, results, 0)
}

// DualModeSwitch tests the dual-mode search concept where Bluge is tried first
// and MemorySearcher serves as fallback when Bluge is unavailable or fails.
// This test demonstrates the fallback mechanism using MemorySearcher.
func TestDualModeSwitch(t *testing.T) {
	// This test demonstrates the dual-mode concept:
	// 1. When Bluge (full-featured search) is unavailable, MemorySearcher is used as fallback
	// 2. Both implement the same Searcher interface
	// 3. The system can switch between them based on availability

	// Create and populate a MemorySearcher (simulating fallback mode)
	fallbackSearcher := NewMemorySearcher()

	assets := []service.Asset{
		{
			ID:          "fallback-1",
			Name:        "Fallback Asset",
			Description: "This asset is found via fallback memory search",
			AssetType:   "skill",
			State:       "published",
			UpdatedAt:   time.Now(),
		},
	}
	for _, asset := range assets {
		err := fallbackSearcher.IndexAsset(asset)
		require.NoError(t, err)
	}

	// Verify MemorySearcher implements Searcher interface
	var _ Searcher = fallbackSearcher

	// Verify fallback searcher works
	results, err := fallbackSearcher.Search(context.Background(),"fallback", service.SearchFilters{})
	require.NoError(t, err)
	assert.Len(t, results, 1)
	assert.Equal(t, "fallback-1", results[0].ID)

	// Verify Close is safe to call (no-op for MemorySearcher)
	err = fallbackSearcher.Close()
	require.NoError(t, err)

	// Verify RebuildProgress returns valid state
	current, total, state := fallbackSearcher.RebuildProgress()
	assert.Equal(t, 0, current)
	assert.Equal(t, 0, total)
	assert.Equal(t, "idle", state)
}

// TestMemorySearcher_Search_Sorting tests that results are sorted correctly
func TestMemorySearcher_Search_Sorting(t *testing.T) {
	searcher := NewMemorySearcher()

	// Index assets with different UpdatedAt times
	now := time.Now()
	assets := []service.Asset{
		{
			ID:        "oldest",
			Name:      "Oldest Asset",
			AssetType: "skill",
			State:     "published",
			UpdatedAt: now.Add(-3 * time.Hour),
		},
		{
			ID:        "newest",
			Name:      "Newest Asset",
			AssetType: "skill",
			State:     "published",
			UpdatedAt: now,
		},
		{
			ID:        "middle",
			Name:      "Middle Asset",
			AssetType: "skill",
			State:     "published",
			UpdatedAt: now.Add(-1 * time.Hour),
		},
	}

	for _, asset := range assets {
		err := searcher.IndexAsset(asset)
		require.NoError(t, err)
	}

	// Search without query should return all, sorted by UpdatedAt descending
	results, err := searcher.Search(context.Background(),"", service.SearchFilters{})
	require.NoError(t, err)
	require.Len(t, results, 3)

	// Verify ordering: newest first
	assert.Equal(t, "newest", results[0].ID)
	assert.Equal(t, "middle", results[1].ID)
	assert.Equal(t, "oldest", results[2].ID)
}
