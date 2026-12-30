package index

import (
	"slices"
	"testing"

	"github.com/getSafiq/go-log-aggregator/internal/model"
	"github.com/getSafiq/go-log-aggregator/internal/query"
)

func TestPrefixSearch(t *testing.T) {
	idx := NewInvertedIndex(3)
	idx.Add(model.LogEntry{Message: "time evicted"})
	a := idx.Add(model.LogEntry{Message: "timeout timer slow"})
	b := idx.Add(model.LogEntry{Message: "uptime slow", Fields: map[string]string{"detail": "TimedOut"}})
	c := idx.Add(model.LogEntry{Message: "uptime"})

	for _, tc := range []struct {
		input string
		want  []uint64
	}{
		{"TIME*", []uint64{a, b}},
		{"time* AND slow", []uint64{a, b}},
		{"time* timero*", nil},
		{"time* timer*", []uint64{a}},
		{"time* OR uptime", []uint64{a, b, c}},
		{"NOT time*", []uint64{c}},
		{"time", nil},
		{"unknown*", nil},
	} {
		expr, err := query.Parse(tc.input)
		if err != nil {
			t.Fatalf("Parse(%q): %v", tc.input, err)
		}
		result := idx.Search(expr, SearchOptions{})
		var ids []uint64
		for _, hit := range result.Hits {
			ids = append(ids, hit.ID)
		}
		slices.Sort(ids)
		if !slices.Equal(ids, tc.want) || result.Total != len(tc.want) {
			t.Errorf("Search(%q) IDs = %v, total = %d, want %v", tc.input, ids, result.Total, tc.want)
		}
	}
}
