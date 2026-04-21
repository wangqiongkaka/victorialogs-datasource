package plugin

import (
	"fmt"
	"net/url"
	"strings"
)

// RemoteCluster is an additional VictoriaLogs HTTP endpoint (jsonData.remoteClusters).
type RemoteCluster struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type clusterEndpoint struct {
	Name string
	URL  string
}

const federatedPrimaryClusterName = "primary"

// buildFederatedEndpoints returns ordered unique endpoints: Grafana primary URL plus remoteClusters (deduped by URL).
// primaryDisplayName is the label for the main datasource URL in federated results (e.g. vl_cluster); empty uses "primary".
func buildFederatedEndpoints(primaryURL string, primaryDisplayName string, remotes []RemoteCluster) ([]clusterEndpoint, error) {
	primaryURL = strings.TrimSpace(primaryURL)
	if primaryURL == "" {
		return nil, fmt.Errorf("datasource URL is empty")
	}

	normPrimary, err := normalizeClusterURL(primaryURL)
	if err != nil {
		return nil, fmt.Errorf("primary URL: %w", err)
	}

	primaryName := strings.TrimSpace(primaryDisplayName)
	if primaryName == "" {
		primaryName = federatedPrimaryClusterName
	}

	seen := map[string]struct{}{normPrimary: {}}
	out := []clusterEndpoint{{Name: primaryName, URL: normPrimary}}

	for _, rc := range remotes {
		u := strings.TrimSpace(rc.URL)
		if u == "" {
			continue
		}
		norm, err := normalizeClusterURL(u)
		if err != nil {
			return nil, fmt.Errorf("remote cluster %q: %w", rc.Name, err)
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		name := strings.TrimSpace(rc.Name)
		if name == "" {
			name = norm
		}
		out = append(out, clusterEndpoint{Name: name, URL: norm})
	}

	return out, nil
}

func normalizeClusterURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	if u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("invalid URL (need scheme and host): %q", raw)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}
