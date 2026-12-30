package index

import (
	"maps"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/getSafiq/go-log-aggregator/internal/model"
	"github.com/getSafiq/go-log-aggregator/internal/query"
)

// SearchOptions bounds and paginates a search request.
type SearchOptions struct {
	From  time.Time
	To    time.Time
	Limit int
}

// SearchResult contains matching logs and facet aggregations.
type SearchResult struct {
	Total   int              `json:"total"`
	Hits    []model.LogEntry `json:"hits"`
	ByLevel map[string]int   `json:"by_level"`
	BySvc   map[string]int   `json:"by_service"`
}

// Stats summarizes index memory and document counts.
type Stats struct {
	TotalEntries int `json:"total_entries"`
	UniqueTerms  int `json:"unique_terms"`
	MaxEntries   int `json:"max_entries"`
}

// InvertedIndex provides thread-safe full-text inverted indexing with bounded retention.
type InvertedIndex struct {
	mu         sync.RWMutex
	maxEntries int
	nextID     uint64
	order      []uint64
	docs       map[uint64]model.LogEntry
	postings   map[string]map[uint64]struct{}
}

// NewInvertedIndex creates an InvertedIndex retaining up to maxEntries recent logs.
func NewInvertedIndex(maxEntries int) *InvertedIndex {
	if maxEntries <= 0 {
		maxEntries = 100000
	}
	return &InvertedIndex{
		maxEntries: maxEntries,
		docs:       make(map[uint64]model.LogEntry),
		postings:   make(map[string]map[uint64]struct{}),
	}
}

// Add indexes a log entry and evicts the oldest entry if capacity is exceeded.
func (idx *InvertedIndex) Add(entry model.LogEntry) uint64 {
	entry.Normalize()

	idx.mu.Lock()
	defer idx.mu.Unlock()

	idx.nextID++
	entry.ID = idx.nextID
	idx.docs[entry.ID] = entry
	idx.order = append(idx.order, entry.ID)

	for _, tok := range extractTokens(entry) {
		set, ok := idx.postings[tok]
		if !ok {
			set = make(map[uint64]struct{})
			idx.postings[tok] = set
		}
		set[entry.ID] = struct{}{}
	}

	if len(idx.order) > idx.maxEntries {
		evictID := idx.order[0]
		idx.order = idx.order[1:]
		if old, ok := idx.docs[evictID]; ok {
			for _, tok := range extractTokens(old) {
				if set, exists := idx.postings[tok]; exists {
					delete(set, evictID)
					if len(set) == 0 {
						delete(idx.postings, tok)
					}
				}
			}
			delete(idx.docs, evictID)
		}
	}
	return entry.ID
}

// Search evaluates a compiled query Expr against the inverted index.
func (idx *InvertedIndex) Search(expr query.Expr, opts SearchOptions) SearchResult {
	if opts.Limit <= 0 {
		opts.Limit = 50
	}

	idx.mu.RLock()
	defer idx.mu.RUnlock()

	candidates := idx.candidateIDs(expr.RequiredTerms())

	var matched []model.LogEntry
	byLevel := make(map[string]int)
	bySvc := make(map[string]int)

	for _, id := range candidates {
		doc, ok := idx.docs[id]
		if !ok {
			continue
		}
		if !opts.From.IsZero() && doc.Timestamp.Before(opts.From) {
			continue
		}
		if !opts.To.IsZero() && doc.Timestamp.After(opts.To) {
			continue
		}
		if expr.Eval(doc) {
			matched = append(matched, doc)
			byLevel[doc.Level]++
			bySvc[doc.Service]++
		}
	}

	// Sort newest-first (timestamp desc, then ID desc).
	sort.Slice(matched, func(i, j int) bool {
		if !matched[i].Timestamp.Equal(matched[j].Timestamp) {
			return matched[i].Timestamp.After(matched[j].Timestamp)
		}
		return matched[i].ID > matched[j].ID
	})

	total := len(matched)
	if len(matched) > opts.Limit {
		matched = matched[:opts.Limit]
	}
	return SearchResult{
		Total:   total,
		Hits:    matched,
		ByLevel: byLevel,
		BySvc:   bySvc,
	}
}

// Stats returns current index metrics.
func (idx *InvertedIndex) Stats() Stats {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return Stats{
		TotalEntries: len(idx.docs),
		UniqueTerms:  len(idx.postings),
		MaxEntries:   idx.maxEntries,
	}
}

// A required prefix is the union of its matching posting lists. Use a fresh
// set so overlapping matches count once without modifying the exact lists.
func (idx *InvertedIndex) postingsFor(term string) map[uint64]struct{} {
	prefix, wildcard := strings.CutSuffix(term, "*")
	if !wildcard {
		return idx.postings[term]
	}
	ids := make(map[uint64]struct{})
	for token, postings := range idx.postings {
		if strings.HasPrefix(token, prefix) {
			maps.Copy(ids, postings)
		}
	}
	return ids
}

func (idx *InvertedIndex) candidateIDs(requiredTerms []string) []uint64 {
	if len(requiredTerms) == 0 {
		ids := make([]uint64, len(idx.order))
		copy(ids, idx.order)
		return ids
	}

	// Intersect posting lists starting from the smallest posting list.
	var sets []map[uint64]struct{}
	for _, term := range requiredTerms {
		s := idx.postingsFor(term)
		if len(s) == 0 {
			return nil
		}
		sets = append(sets, s)
	}
	sort.Slice(sets, func(i, j int) bool { return len(sets[i]) < len(sets[j]) })

	var ids []uint64
	for id := range sets[0] {
		present := true
		for _, other := range sets[1:] {
			if _, ok := other[id]; !ok {
				present = false
				break
			}
		}
		if present {
			ids = append(ids, id)
		}
	}
	return ids
}

func extractTokens(e model.LogEntry) []string {
	seen := make(map[string]struct{})
	add := func(s string) {
		for _, t := range query.Tokenize(s) {
			seen[t] = struct{}{}
		}
	}
	add(e.Message)
	for _, v := range e.Fields {
		add(v)
	}
	out := make([]string, 0, len(seen))
	for t := range seen {
		out = append(out, t)
	}
	return out
}
