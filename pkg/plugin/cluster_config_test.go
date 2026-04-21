package plugin

import (
	"testing"
)

func Test_buildFederatedEndpoints_primaryOnly(t *testing.T) {
	eps, err := buildFederatedEndpoints("http://vl:9428", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 1 || eps[0].Name != federatedPrimaryClusterName || eps[0].URL != "http://vl:9428" {
		t.Fatalf("got %#v", eps)
	}
}

func Test_buildFederatedEndpoints_customPrimaryName(t *testing.T) {
	eps, err := buildFederatedEndpoints("http://vl:9428", "  dc-main  ", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 1 || eps[0].Name != "dc-main" {
		t.Fatalf("got %#v", eps)
	}
}

func Test_buildFederatedEndpoints_dedupByURL(t *testing.T) {
	eps, err := buildFederatedEndpoints("http://vl:9428", "", []RemoteCluster{
		{Name: "dup", URL: "http://vl:9428"},
		{Name: "other", URL: "http://vl2:9428"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 2 {
		t.Fatalf("want 2 endpoints, got %d: %#v", len(eps), eps)
	}
}

func Test_buildFederatedEndpoints_emptyPrimary(t *testing.T) {
	_, err := buildFederatedEndpoints("", "", nil)
	if err == nil {
		t.Fatal("expected error")
	}
}

func Test_normalizeClusterURL_trimsPath(t *testing.T) {
	u, err := normalizeClusterURL("http://example.com:9428/foo/")
	if err != nil {
		t.Fatal(err)
	}
	if u != "http://example.com:9428/foo" {
		t.Fatalf("got %q", u)
	}
}
