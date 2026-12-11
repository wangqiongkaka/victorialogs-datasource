package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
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

func Test_federatedStatsQuery_keepsSeriesPerCluster(t *testing.T) {
	statsHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, statsQueryRangePath) {
			_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"level":"error"},"values":[[1700000000,"3"],[1700000060,"4"]]}]}}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"metric":{"level":"error"},"value":[1700000000,"7"]}]}}`))
	})
	primary := httptest.NewServer(statsHandler)
	defer primary.Close()
	withData := httptest.NewServer(statsHandler)
	defer withData.Close()
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
	}))
	defer empty.Close()

	jsonData, _ := json.Marshal(map[string]interface{}{
		"httpMethod":     "GET",
		"remoteClusters": []map[string]string{{"name": "r1", "url": withData.URL}, {"name": "r2", "url": empty.URL}},
	})
	d := NewDatasource()
	pluginCtx := backend.PluginContext{DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{URL: primary.URL, JSONData: jsonData}}

	for _, qt := range []string{"stats", "statsRange"} {
		t.Run(qt, func(t *testing.T) {
			rsp, err := d.QueryData(context.Background(), &backend.QueryDataRequest{
				PluginContext: pluginCtx,
				Queries: []backend.DataQuery{{
					RefID:     "A",
					TimeRange: backend.TimeRange{From: time.Unix(1700000000, 0), To: time.Unix(1700000600, 0)},
					JSON:      []byte(`{"expr":"* | stats by (level) count()","queryType":"` + qt + `","intervalMs":60000,"refId":"A"}`),
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			res := rsp.Responses["A"]
			if res.Error != nil {
				t.Fatalf("unexpected error: %v", res.Error)
			}
			// Same series from primary and r1 stays as two frames (not summed); empty r2 adds none.
			if len(res.Frames) != 2 {
				t.Fatalf("want 2 frames (primary + r1), got %d", len(res.Frames))
			}
			got := map[string]string{}
			for _, f := range res.Frames {
				l := f.Fields[1].Labels
				if l["level"] != "error" {
					t.Fatalf("labels: %v", l)
				}
				got[l[vlClusterLabel]] = l[vlInstanceURLLabel]
			}
			if got["primary"] != primary.URL || got["r1"] != withData.URL {
				t.Fatalf("clusters: %v", got)
			}
		})
	}
}
