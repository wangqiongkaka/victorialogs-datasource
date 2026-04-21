package plugin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
)

func TestClusterHealthResource_primaryAndRemote(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer okSrv.Close()

	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer badSrv.Close()

	jsonData, err := json.Marshal(map[string]interface{}{
		"httpMethod": "GET",
		"remoteClusters": []map[string]string{
			{"name": "r1", "url": badSrv.URL},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	ds := NewDatasource()
	pluginCtx := backend.PluginContext{
		DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{
			URL:      okSrv.URL,
			JSONData: jsonData,
		},
	}
	ctx := backend.WithPluginContext(context.Background(), pluginCtx)

	t.Run("primary ok", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/cluster-health?target=primary", nil)
		req = req.WithContext(ctx)
		rr := httptest.NewRecorder()
		ds.ClusterHealthResource(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("code %d: %s", rr.Code, rr.Body.String())
		}
		var body clusterHealthResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Status != "ok" {
			t.Fatalf("%#v", body)
		}
	})

	t.Run("remote fails", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/cluster-health?target=remote&index=0", nil)
		req = req.WithContext(ctx)
		rr := httptest.NewRecorder()
		ds.ClusterHealthResource(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("code %d", rr.Code)
		}
		var body clusterHealthResponse
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Status != "error" || body.Message == "" {
			t.Fatalf("%#v", body)
		}
	})
}

func TestClusterHealthResource_badRemoteIndex(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer okSrv.Close()

	ds := NewDatasource()
	pluginCtx := backend.PluginContext{
		DataSourceInstanceSettings: &backend.DataSourceInstanceSettings{
			URL:      okSrv.URL,
			JSONData: []byte(`{"httpMethod":"GET"}`),
		},
	}
	ctx := backend.WithPluginContext(context.Background(), pluginCtx)

	req := httptest.NewRequest(http.MethodGet, "/cluster-health?target=remote&index=0", nil)
	req = req.WithContext(ctx)
	rr := httptest.NewRecorder()
	ds.ClusterHealthResource(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rr.Code, rr.Body.String())
	}
}
