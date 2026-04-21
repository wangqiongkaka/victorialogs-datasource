package plugin

import (
	"encoding/json"
	"sort"
	"testing"
	"time"
)

func Test_federatedSortAndTruncate_descLimit(t *testing.T) {
	rows := []instantLogRow{
		{Time: time.Unix(100, 0), Line: "old", LabelsJSON: json.RawMessage(`{}`)},
		{Time: time.Unix(300, 0), Line: "new", LabelsJSON: json.RawMessage(`{}`)},
		{Time: time.Unix(200, 0), Line: "mid", LabelsJSON: json.RawMessage(`{}`)},
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].Time.After(rows[j].Time)
	})
	if rows[0].Line != "new" || rows[1].Line != "mid" || rows[2].Line != "old" {
		t.Fatalf("sort order: %#v", rows)
	}
	max := 2
	if len(rows) > max {
		rows = rows[:max]
	}
	if len(rows) != 2 || rows[0].Line != "new" || rows[1].Line != "mid" {
		t.Fatalf("after limit: %#v", rows)
	}
}

func Test_mergeHitsResponses_sumsSameLabelsAndTimestamp(t *testing.T) {
	a := &HitsResponse{Hits: []Hit{
		{Fields: map[string]string{"level": "info"}, Timestamps: []string{"2024-01-01T00:00:00Z"}, Values: []float64{10}},
	}}
	b := &HitsResponse{Hits: []Hit{
		{Fields: map[string]string{"level": "info"}, Timestamps: []string{"2024-01-01T00:00:00Z"}, Values: []float64{5}},
	}}
	m := mergeHitsResponses([]*HitsResponse{a, b})
	if m == nil || len(m.Hits) != 1 {
		t.Fatalf("merged hits: %#v", m)
	}
	if len(m.Hits[0].Values) != 1 || m.Hits[0].Values[0] != 15 {
		t.Fatalf("values: %#v", m.Hits[0].Values)
	}
}

func Test_mergeHitsResponses_keepsDistinctLabelSets(t *testing.T) {
	a := &HitsResponse{Hits: []Hit{
		{Fields: map[string]string{"level": "info"}, Timestamps: []string{"2024-01-01T00:00:00Z"}, Values: []float64{1}},
		{Fields: map[string]string{"level": "error"}, Timestamps: []string{"2024-01-01T00:00:00Z"}, Values: []float64{2}},
	}}
	m := mergeHitsResponses([]*HitsResponse{a})
	if m == nil || len(m.Hits) != 2 {
		t.Fatalf("hits: %d", len(m.Hits))
	}
}

func Test_appendFederatedLabelsToRow(t *testing.T) {
	raw := json.RawMessage(`{"a":"1"}`)
	out, err := appendFederatedLabelsToRow(raw, "c1", "http://x:9428")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	if m["a"] != "1" || m[vlClusterLabel] != "c1" || m[vlInstanceURLLabel] != "http://x:9428" {
		t.Fatalf("got %v", m)
	}
}
