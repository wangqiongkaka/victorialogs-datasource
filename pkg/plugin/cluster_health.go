package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
)

// checkClusterHTTPEndpoint probes VictoriaLogs GET {baseURL}/health using the datasource HTTP client and headers.
func checkClusterHTTPEndpoint(ctx context.Context, di *DatasourceInstance, baseURL string) error {
	u := fmt.Sprintf("%s%s", strings.TrimRight(baseURL, "/"), health)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header = di.grafanaSettings.CustomHeaders.Clone()
	resp, err := di.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// ClusterHealthResource handles GET /cluster-health?target=primary|remote&index=<n> (remote index is 0-based among remote rows only).
func (d *Datasource) ClusterHealthResource(rw http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		http.Error(rw, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx := req.Context()
	pluginCxt := backend.PluginConfigFromContext(ctx)

	di, err := d.getInstance(ctx, pluginCxt)
	if err != nil {
		writeClusterHealthJSON(rw, http.StatusInternalServerError, clusterHealthResponse{Status: "error", Message: err.Error()})
		return
	}

	if len(di.federatedEndpoints) < 1 {
		writeClusterHealthJSON(rw, http.StatusInternalServerError, clusterHealthResponse{Status: "error", Message: "no clusters configured"})
		return
	}

	q := req.URL.Query()
	target := strings.ToLower(strings.TrimSpace(q.Get("target")))
	if target == "" {
		target = "primary"
	}

	var ep clusterEndpoint
	switch target {
	case "primary":
		ep = di.federatedEndpoints[0]
	case "remote":
		idx, convErr := strconv.Atoi(q.Get("index"))
		if convErr != nil || idx < 0 || 1+idx >= len(di.federatedEndpoints) {
			writeClusterHealthJSON(rw, http.StatusBadRequest, clusterHealthResponse{
				Status: "error", Message: "invalid or out-of-range remote index",
			})
			return
		}
		ep = di.federatedEndpoints[1+idx]
	default:
		writeClusterHealthJSON(rw, http.StatusBadRequest, clusterHealthResponse{Status: "error", Message: "target must be primary or remote"})
		return
	}

	if err := checkClusterHTTPEndpoint(ctx, di, ep.URL); err != nil {
		writeClusterHealthJSON(rw, http.StatusOK, clusterHealthResponse{
			Status:  "error",
			Name:    ep.Name,
			URL:     ep.URL,
			Message: err.Error(),
		})
		return
	}
	writeClusterHealthJSON(rw, http.StatusOK, clusterHealthResponse{
		Status: "ok",
		Name:   ep.Name,
		URL:    ep.URL,
	})
}

type clusterHealthResponse struct {
	Status  string `json:"status"`
	Name    string `json:"name,omitempty"`
	URL     string `json:"url,omitempty"`
	Message string `json:"message,omitempty"`
}

func writeClusterHealthJSON(rw http.ResponseWriter, code int, body clusterHealthResponse) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(code)
	_ = json.NewEncoder(rw).Encode(body)
}
