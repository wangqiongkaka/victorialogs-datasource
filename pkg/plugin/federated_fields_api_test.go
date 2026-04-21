package plugin

import (
	"testing"
)

func Test_mergeAndSortFieldHitEntries_streamFieldSumsHits(t *testing.T) {
	rows := []fieldHitEntry{
		{Value: "a", Hits: 10},
		{Value: "b", Hits: 5},
		{Value: "a", Hits: 3},
	}
	got := mergeAndSortFieldHitEntries(rows, "", "/select/logsql/stream_field_values")
	if len(got.Values) != 2 {
		t.Fatalf("len %d", len(got.Values))
	}
	if got.Values[0].Value != "a" || got.Values[0].Hits != 13 {
		t.Fatalf("first: %#v", got.Values[0])
	}
	if got.Values[1].Value != "b" || got.Values[1].Hits != 5 {
		t.Fatalf("second: %#v", got.Values[1])
	}
}

func Test_mergeAndSortFieldHitEntries_respectsLimit(t *testing.T) {
	rows := []fieldHitEntry{
		{Value: "a", Hits: 1},
		{Value: "b", Hits: 10},
		{Value: "c", Hits: 5},
	}
	got := mergeAndSortFieldHitEntries(rows, "2", "/select/logsql/stream_field_values")
	if len(got.Values) != 2 {
		t.Fatalf("len %d", len(got.Values))
	}
	if got.Values[0].Value != "b" {
		t.Fatalf("want top hits first, got %#v", got.Values[0])
	}
}

func Test_shouldFederateVLAPIPath(t *testing.T) {
	di := &DatasourceInstance{
		federatedEndpoints: []clusterEndpoint{
			{Name: "a", URL: "http://a:9428"},
			{Name: "b", URL: "http://b:9428"},
		},
	}
	if !di.shouldFederateVLAPIPath("/select/logsql/stream_field_values") {
		t.Fatal("expected federate")
	}
	if di.shouldFederateVLAPIPath("/select/logsql/streams") {
		t.Fatal("streams should not federate with this handler shape")
	}
	di2 := &DatasourceInstance{federatedEndpoints: []clusterEndpoint{{Name: "a", URL: "http://a:9428"}}}
	if di2.shouldFederateVLAPIPath("/select/logsql/stream_field_values") {
		t.Fatal("single endpoint should not federate")
	}
}
