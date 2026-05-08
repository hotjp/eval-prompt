// Package bluge provides Bluge-based search implementation with gse tokenizer.
package bluge

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/blugelabs/bluge"
	"github.com/blugelabs/bluge/analysis"
	"github.com/blugelabs/bluge/search"
	"github.com/eval-prompt/internal/service"
)

// Indexer implements service.AssetIndexer using Bluge search engine.
type Indexer struct {
	mu           sync.RWMutex
	writer       *bluge.Writer
	reader       *bluge.Reader
	indexPath    string
	analyzer     *analysis.Analyzer
	synonymTable *SynonymTable

	// Three-phase startup state
	phase      int // 0=init, 1=loaded, 2=syncing
	gitBridge  service.GitBridger
	persistDir string

	// Progress tracking (thread-safe)
	progressMu sync.RWMutex
	current    int
	total      int
	state      string // idle, loading, syncing, rebuilding, error

	// Background sync control
	syncCtx    context.Context
	syncCancel context.CancelFunc
	syncDone   chan struct{}
	syncTick   time.Duration
}

// NewIndexer creates a new Bluge indexer.
func NewIndexer(indexPath string) *Indexer {
	idx := &Indexer{
		indexPath:    indexPath,
		analyzer:     NewGSEAnalyzer(),
		synonymTable: DefaultSynonymTable(),
		phase:        0,
		state:        "idle",
		syncTick:     30 * time.Second, // default 30s between syncs
	}
	return idx
}

// Ensure Indexer implements service.AssetIndexer.
var _ service.AssetIndexer = (*Indexer)(nil)

// Init initializes the indexer with three-phase startup.
func (i *Indexer) Init(ctx context.Context) error {
	i.progressMu.Lock()
	i.state = "loading"
	i.progressMu.Unlock()

	// T0: Try to load existing index
	if err := i.loadIndex(ctx); err != nil {
		// Index doesn't exist or is corrupted - create new one
		if err := i.createIndex(ctx); err != nil {
			i.progressMu.Lock()
			i.state = "error"
			i.progressMu.Unlock()
			return fmt.Errorf("create index: %w", err)
		}
	}

	// T1: Load runtime synonyms if persistDir is set
	if i.persistDir != "" {
		runtimeFile := filepath.Join(i.persistDir, "synonyms.json")
		i.synonymTable.SetRuntimeFile(runtimeFile)
		if err := i.synonymTable.LoadRuntime(); err != nil {
			// Log but don't fail - synonyms are optional
			_ = err
		}
	}

	// Mark phase as loaded (T0 complete)
	i.phase = 1

	// Start T1: Background incremental sync
	i.syncCtx, i.syncCancel = context.WithCancel(context.Background())
	i.syncDone = make(chan struct{})
	go i.backgroundSync(i.syncCtx)

	return nil
}

func (i *Indexer) loadIndex(ctx context.Context) error {
	info, err := os.Stat(i.indexPath)
	if os.IsNotExist(err) || !info.IsDir() {
		return fmt.Errorf("index not found: %w", err)
	}

	// Try to open existing index for reading (detects corruption)
	config := bluge.DefaultConfig(i.indexPath)
	reader, err := bluge.OpenReader(config)
	if err != nil {
		// Index is corrupted or incompatible - need full rebuild
		return fmt.Errorf("open reader: %w", err)
	}
	i.reader = reader

	// Also open writer for updates (allows writes even with existing index)
	writer, err := bluge.OpenWriter(config)
	if err != nil {
		reader.Close()
		return fmt.Errorf("open writer: %w", err)
	}
	i.writer = writer

	return nil
}

func (i *Indexer) createIndex(ctx context.Context) error {
	if err := os.MkdirAll(i.indexPath, 0755); err != nil {
		return fmt.Errorf("mkdir: %w", err)
	}

	config := bluge.DefaultConfig(i.indexPath)
	writer, err := bluge.OpenWriter(config)
	if err != nil {
		return fmt.Errorf("create writer: %w", err)
	}
	i.writer = writer

	reader, err := writer.Reader()
	if err != nil {
		return fmt.Errorf("create reader: %w", err)
	}
	i.reader = reader
	return nil
}

// backgroundSync implements T1: background incremental sync.
// It periodically checks Git status and updates the index with changes.
func (i *Indexer) backgroundSync(ctx context.Context) {
	defer close(i.syncDone)
	i.phase = 2

	i.progressMu.Lock()
	i.state = "syncing"
	i.progressMu.Unlock()

	// Run initial sync immediately on startup
	i.runIncrementalSync(ctx)

	ticker := time.NewTicker(i.syncTick)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			i.runIncrementalSync(ctx)
		}
	}
}

// runIncrementalSync checks for changes and updates the index.
// This is the core T1 sync logic.
func (i *Indexer) runIncrementalSync(ctx context.Context) {
	if i.gitBridge == nil {
		return
	}

	// Get current Git status
	added, modified, deleted, err := i.gitBridge.Status(ctx)
	if err != nil {
		// Log error but continue - git status can fail temporarily
		return
	}

	// Process deleted assets first
	for _, id := range deleted {
		if err := i.DeleteAsset(ctx, id); err != nil {
			// Log but continue
			continue
		}
	}

	// For added and modified, we need to read the YAML files
	// and re-index them. This is done through Reconcile.
	if len(added) > 0 || len(modified) > 0 {
		// Run full reconcile to catch all changes
		// In production, we'd want more targeted updates
		_, _ = i.Reconcile(ctx)
	}
}

// SetSyncInterval sets how often the background sync runs.
func (i *Indexer) SetSyncInterval(d time.Duration) {
	i.syncTick = d
}

func (i *Indexer) SetGitBridge(bridge service.GitBridger) {
	i.gitBridge = bridge
}

func (i *Indexer) SetPersistDir(dir string) {
	i.persistDir = dir
}

// IndexAsset adds or updates a document in the index.
func (i *Indexer) IndexAsset(asset service.Asset) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	doc := bluge.NewDocument(asset.ID)

	if asset.Name != "" {
		nameField := bluge.NewTextField("name", asset.Name).
			WithAnalyzer(i.analyzer)
		doc.AddField(nameField)
	}

	if len(asset.Tags) > 0 {
		keywordsField := bluge.NewTextField("keywords", strings.Join(asset.Tags, " ")).
			WithAnalyzer(i.analyzer)
		doc.AddField(keywordsField)
	}

	if asset.Description != "" {
		descField := bluge.NewTextField("description", asset.Description).
			WithAnalyzer(i.analyzer)
		doc.AddField(descField)
	}

	if len(asset.Tags) > 0 {
		for _, tag := range asset.Tags {
			doc.AddField(bluge.NewKeywordField("tags", tag))
		}
	}

	if asset.AssetType != "" {
		doc.AddField(bluge.NewKeywordField("asset_type", asset.AssetType))
	}

	if asset.Category != "" {
		doc.AddField(bluge.NewKeywordField("category", asset.Category))
	}

	if asset.State != "" {
		doc.AddField(bluge.NewKeywordField("state", asset.State))
	}

	if err := i.writer.Update(doc.ID(), doc); err != nil {
		return fmt.Errorf("update document: %w", err)
	}

	reader, err := i.writer.Reader()
	if err == nil {
		if i.reader != nil {
			i.reader.Close()
		}
		i.reader = reader
	}

	return nil
}

// DeleteAsset removes a document from the index.
func (i *Indexer) DeleteAsset(ctx context.Context, id string) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	batch := bluge.NewBatch()
	batch.Delete(bluge.Identifier(id))

	if err := i.writer.Batch(batch); err != nil {
		return fmt.Errorf("delete document: %w", err)
	}

	reader, err := i.writer.Reader()
	if err == nil {
		if i.reader != nil {
			i.reader.Close()
		}
		i.reader = reader
	}

	return nil
}

// Search searches for assets matching the query and filters.
func (i *Indexer) Search(ctx context.Context, queryStr string, filters service.SearchFilters) ([]service.AssetSummary, error) {
	if queryStr == "" && !hasFilters(filters) {
		return i.getAllAssets(ctx)
	}

	q := i.buildQuery(ctx, queryStr, filters)

	i.mu.RLock()
	defer i.mu.RUnlock()

	if i.reader == nil {
		return nil, fmt.Errorf("index not initialized")
	}

	request := bluge.NewTopNSearch(100, q)
	documentIterator, err := i.reader.Search(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}

	var results []service.AssetSummary
	match, err := documentIterator.Next()
	for match != nil && err == nil {
		summary := i.matchToSummary(match)
		if summary.ID != "" {
			results = append(results, summary)
		}
		match, err = documentIterator.Next()
	}

	return results, nil
}

func (i *Indexer) buildQuery(ctx context.Context, queryStr string, filters service.SearchFilters) bluge.Query {
	boolQuery := bluge.NewBooleanQuery()

	if queryStr != "" {
		shouldClause := bluge.NewBooleanQuery()

		tokens := i.tokenizeQuery(queryStr)
		for _, token := range tokens {
			tokenStr := string(token)

			// Name field
			nameQuery := bluge.NewMatchQuery(tokenStr)
			nameQuery.SetField("name")
			nameQuery.SetBoost(3.0)
			shouldClause.AddShould(nameQuery)

			// Keywords field
			kwQuery := bluge.NewMatchQuery(tokenStr)
			kwQuery.SetField("keywords")
			kwQuery.SetBoost(2.0)
			shouldClause.AddShould(kwQuery)

			// Description field
			descQuery := bluge.NewMatchQuery(tokenStr)
			descQuery.SetField("description")
			descQuery.SetBoost(1.5)
			shouldClause.AddShould(descQuery)

			// Synonym expansion
			synonyms := i.synonymTable.Get(tokenStr)
			for _, syn := range synonyms {
				synQuery := bluge.NewMatchQuery(syn)
				synQuery.SetField("name")
				synQuery.SetBoost(2.0)
				shouldClause.AddShould(synQuery)
			}
		}

		boolQuery.AddMust(shouldClause)
	}

	if filters.AssetType != "" {
		tq := bluge.NewTermQuery(filters.AssetType)
		tq.SetField("asset_type")
		boolQuery.AddMust(tq)
	}

	if filters.State != "" {
		tq := bluge.NewTermQuery(filters.State)
		tq.SetField("state")
		boolQuery.AddMust(tq)
	}

	if filters.Category != "" {
		tq := bluge.NewTermQuery(filters.Category)
		tq.SetField("category")
		boolQuery.AddMust(tq)
	}

	if len(filters.Tags) > 0 {
		for _, tag := range filters.Tags {
			tq := bluge.NewTermQuery(tag)
			tq.SetField("tags")
			boolQuery.AddMust(tq)
		}
	}

	return boolQuery
}

func (i *Indexer) tokenizeQuery(queryStr string) [][]byte {
	if i.analyzer == nil || i.analyzer.Tokenizer == nil {
		return [][]byte{[]byte(queryStr)}
	}

	tokens := i.analyzer.Tokenizer.Tokenize([]byte(queryStr))
	result := make([][]byte, 0, len(tokens))
	for _, token := range tokens {
		if len(token.Term) > 0 {
			result = append(result, token.Term)
		}
	}
	return result
}

func (i *Indexer) matchToSummary(match *search.DocumentMatch) service.AssetSummary {
	summary := service.AssetSummary{}

	match.VisitStoredFields(func(field string, value []byte) bool {
		switch field {
		case "_id":
			summary.ID = string(value)
		case "name":
			summary.Name = string(value)
		case "description":
			summary.Description = string(value)
		case "tags":
			summary.Tags = append(summary.Tags, string(value))
		case "asset_type":
			summary.AssetType = string(value)
		case "category":
			summary.Category = string(value)
		case "state":
			summary.State = string(value)
		}
		return true
	})

	return summary
}

func (i *Indexer) getAllAssets(ctx context.Context) ([]service.AssetSummary, error) {
	i.mu.RLock()
	defer i.mu.RUnlock()

	if i.reader == nil {
		return nil, fmt.Errorf("index not initialized")
	}

	matchAllQuery := bluge.NewMatchAllQuery()
	request := bluge.NewTopNSearch(1000, matchAllQuery)
	documentIterator, err := i.reader.Search(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}

	var results []service.AssetSummary
	match, err := documentIterator.Next()
	for match != nil && err == nil {
		summary := i.matchToSummary(match)
		if summary.ID != "" {
			results = append(results, summary)
		}
		match, err = documentIterator.Next()
	}

	return results, nil
}

func hasFilters(filters service.SearchFilters) bool {
	return filters.AssetType != "" ||
		filters.State != "" ||
		filters.Category != "" ||
		len(filters.Tags) > 0 ||
		filters.Label != ""
}

// Reconcile synchronizes the index with the Git repository.
// It detects changes and applies them. If the index is corrupted, it triggers a full rebuild.
func (i *Indexer) Reconcile(ctx context.Context) (service.ReconcileReport, error) {
	// If we don't have a gitBridge, we can't reconcile
	if i.gitBridge == nil {
		return service.ReconcileReport{}, nil
	}

	repoPath := i.gitBridge.RepoPath()
	if repoPath == "" {
		return service.ReconcileReport{}, nil
	}

	i.progressMu.Lock()
	i.state = "rebuilding"
	i.progressMu.Unlock()

	report := service.ReconcileReport{}
	assetTypes := []string{"prompt", "skill", "agent", "mcp", "workflow", "knowledge"}

	i.progressMu.Lock()
	i.total = 0
	i.current = 0
	i.progressMu.Unlock()

	// Count total assets to process
	for _, assetType := range assetTypes {
		assetsDir := filepath.Join(repoPath, "assets", assetType+"s")
		entries, err := os.ReadDir(assetsDir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".yaml") {
				i.progressMu.Lock()
				i.total++
				i.progressMu.Unlock()
			}
		}
	}

	// Process each asset type directory
	for _, assetType := range assetTypes {
		assetsDir := filepath.Join(repoPath, "assets", assetType+"s")
		if err := i.reconcileDir(ctx, assetsDir, assetType, repoPath, &report); err != nil {
			report.Errors = append(report.Errors, err.Error())
		}
	}

	i.progressMu.Lock()
	i.state = "syncing"
	i.progressMu.Unlock()

	return report, nil
}

// reconcileDir processes a single asset type directory during reconciliation.
func (i *Indexer) reconcileDir(ctx context.Context, assetsDir, assetType, repoPath string, report *service.ReconcileReport) error {
	entries, err := os.ReadDir(assetsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read dir: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}

		assetID := strings.TrimSuffix(entry.Name(), ".yaml")
		assetPath := filepath.Join("assets", assetType+"s", entry.Name())

		i.progressMu.Lock()
		i.current++
		i.progressMu.Unlock()

		if err := i.reconcileAssetFile(ctx, assetPath, assetID, repoPath, report); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("%s: %v", assetID, err))
		}
	}

	return nil
}

// reconcileAssetFile reads and indexes a single asset.yaml file.
func (i *Indexer) reconcileAssetFile(ctx context.Context, assetPath, assetID, repoPath string, report *service.ReconcileReport) error {
	absPath := filepath.Join(repoPath, assetPath)

	content, err := os.ReadFile(absPath)
	if err != nil {
		return fmt.Errorf("read file: %w", err)
	}

	// Parse asset.yaml
	ay, err := parseAssetYAML(string(content))
	if err != nil {
		return fmt.Errorf("parse yaml: %w", err)
	}

	// Build asset for indexing
	asset := service.Asset{
		ID:        assetID,
		Name:      ay.Name,
		AssetType: ay.AssetType,
		Category:  ay.Category,
		Tags:      ay.Tags,
		State:     ay.State,
		AssetPath: assetPath,
	}

	// Index the asset
	if err := i.IndexAsset(asset); err != nil {
		return fmt.Errorf("index asset: %w", err)
	}

	report.Added++
	return nil
}

// assetYAMLInfo is a minimal struct for parsing asset.yaml files.
type assetYAMLInfo struct {
	Name        string
	Description string
	AssetType   string
	Category    string
	Tags        []string
	State       string
	Main        string
}

// parseAssetYAML parses the asset.yaml content.
func parseAssetYAML(content string) (*assetYAMLInfo, error) {
	// Simple key-value parsing for common fields
	// In production, use domain.ParseAssetYAML
	ay := &assetYAMLInfo{
		Name:      "unknown",
		AssetType: "unknown",
		State:     "published",
	}

	// Very simple parsing - just extract basic fields
	lines := strings.Split(content, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "name:") {
			ay.Name = strings.TrimSpace(strings.TrimPrefix(line, "name:"))
		} else if strings.HasPrefix(line, "asset_type:") || strings.HasPrefix(line, "type:") {
			ay.AssetType = strings.TrimSpace(strings.TrimPrefix(line, "asset_type:"))
			if ay.AssetType == "" {
				ay.AssetType = strings.TrimSpace(strings.TrimPrefix(line, "type:"))
			}
		} else if strings.HasPrefix(line, "state:") {
			ay.State = strings.TrimSpace(strings.TrimPrefix(line, "state:"))
		}
	}

	return ay, nil
}

// RebuildProgress returns the current progress of index rebuilding.
// Thread-safe with proper locking.
func (i *Indexer) RebuildProgress() (current, total int, state string) {
	i.progressMu.RLock()
	defer i.progressMu.RUnlock()
	return i.current, i.total, i.state
}

// Close releases resources held by the indexer.
func (i *Indexer) Close() error {
	// Stop background sync
	if i.syncCancel != nil {
		i.syncCancel()
	}
	if i.syncDone != nil {
		<-i.syncDone
	}

	i.mu.Lock()
	defer i.mu.Unlock()

	var errs []error
	if i.writer != nil {
		if err := i.writer.Close(); err != nil {
			errs = append(errs, err)
		}
		i.writer = nil
	}
	if i.reader != nil {
		if err := i.reader.Close(); err != nil {
			errs = append(errs, err)
		}
		i.reader = nil
	}

	if len(errs) > 0 {
		return fmt.Errorf("close errors: %v", errs)
	}
	return nil
}

// TriggerFullRebuild starts a full index rebuild from scratch.
// This is useful when index corruption is detected or after major schema changes.
func (i *Indexer) TriggerFullRebuild(ctx context.Context) error {
	i.mu.Lock()
	if i.writer != nil {
		i.writer.Close()
	}
	if i.reader != nil {
		i.reader.Close()
	}
	i.mu.Unlock()

	// Remove existing index directory
	if err := os.RemoveAll(i.indexPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove index: %w", err)
	}

	// Recreate index
	if err := i.createIndex(ctx); err != nil {
		return fmt.Errorf("recreate index: %w", err)
	}

	// Run full reconcile to repopulate
	_, err := i.Reconcile(ctx)
	return err
}

func (i *Indexer) GetByID(ctx context.Context, id string) (*service.AssetDetail, error) {
	return nil, fmt.Errorf("GetByID not yet implemented")
}

func (i *Indexer) Save(ctx context.Context, asset service.Asset) error {
	return i.IndexAsset(asset)
}

func (i *Indexer) Delete(ctx context.Context, id string) error {
	return i.DeleteAsset(ctx, id)
}

func (i *Indexer) GetMainFileContent(ctx context.Context, assetPath string) (string, string, bool, error) {
	return "", "", false, fmt.Errorf("not implemented")
}

func (i *Indexer) WriteMainFileContent(ctx context.Context, assetPath string, content string) (string, error) {
	return "", fmt.Errorf("not implemented")
}

func (i *Indexer) GetAssetFiles(ctx context.Context, assetPath string) ([]service.FileInfo, []service.FileInfo, error) {
	return nil, nil, fmt.Errorf("not implemented")
}

func (i *Indexer) ReInit(ctx context.Context, path string) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	if i.writer != nil {
		i.writer.Close()
	}
	if i.reader != nil {
		i.reader.Close()
	}

	i.indexPath = filepath.Join(path, "search.idx")
	return i.Init(ctx)
}

func (i *Indexer) CommitFile(ctx context.Context, id string, commitMsg string) (string, error) {
	return "", fmt.Errorf("not implemented")
}

func (i *Indexer) CommitFiles(ctx context.Context, ids []string, commitMsg string) (map[string]string, error) {
	return nil, fmt.Errorf("not implemented")
}
