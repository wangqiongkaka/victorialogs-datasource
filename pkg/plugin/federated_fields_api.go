package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Paths that return {"values":[{"value":"...","hits":...},...]} and should merge across federated clusters.
var federatedVLAPIPaths = map[string]struct{}{
	"/select/logsql/stream_field_names":  {},
	"/select/logsql/stream_field_values": {},
	"/select/logsql/field_names":         {},
	"/select/logsql/field_values":        {},
}

func normalizeVLAPIPath(p string) string {
	if p == "" {
		return p
	}
	if !strings.HasPrefix(p, "/") {
		return "/" + p
	}
	return p
}

func (di *DatasourceInstance) shouldFederateVLAPIPath(apiPath string) bool {
	if len(di.federatedEndpoints) < 2 {
		return false
	}
	_, ok := federatedVLAPIPaths[normalizeVLAPIPath(apiPath)]
	return ok
}

type fieldHitEntry struct {
	Value string  `json:"value"`
	Hits  float64 `json:"hits"`
}

type fieldValuesEnvelope struct {
	Values []fieldHitEntry `json:"values"`
}

func (d *Datasource) federatedVLAPIQuery(
	ctx context.Context,
	rw http.ResponseWriter,
	req *http.Request,
	di *DatasourceInstance,
	fieldsQuery *FieldsQuery,
	apiPath string,
) {
	rawQuery := fieldsQuery.queryParams().Encode()
	nPath := normalizeVLAPIPath(apiPath)

	type fetchResult struct {
		body            []byte
		contentEncoding string
		status          int
		err             error
		name            string
	}

	results := make([]fetchResult, len(di.federatedEndpoints))
	var wg sync.WaitGroup
	for i, ep := range di.federatedEndpoints {
		wg.Add(1)
		go func(idx int, endpoint clusterEndpoint) {
			defer wg.Done()
			u, err := url.Parse(endpoint.URL)
			if err != nil {
				results[idx] = fetchResult{err: err, name: endpoint.Name}
				return
			}
			u.Path = path.Join(u.Path, nPath)
			u.RawQuery = rawQuery

			httpReq, err := http.NewRequestWithContext(ctx, req.Method, u.String(), nil)
			if err != nil {
				results[idx] = fetchResult{err: err, name: endpoint.Name}
				return
			}
			httpReq.Header = di.grafanaSettings.CustomHeaders.Clone()

			resp, err := di.httpClient.Do(httpReq)
			if err != nil {
				if !isTrivialError(err) {
					results[idx] = fetchResult{err: err, name: endpoint.Name}
					return
				}
				httpReq2, err2 := http.NewRequestWithContext(ctx, req.Method, u.String(), nil)
				if err2 != nil {
					results[idx] = fetchResult{err: err2, name: endpoint.Name}
					return
				}
				httpReq2.Header = di.grafanaSettings.CustomHeaders.Clone()
				resp, err = di.httpClient.Do(httpReq2)
				if err != nil {
					results[idx] = fetchResult{err: err, name: endpoint.Name}
					return
				}
			}
			defer resp.Body.Close()
			body, rerr := io.ReadAll(resp.Body)
			if rerr != nil {
				results[idx] = fetchResult{err: rerr, name: endpoint.Name}
				return
			}
			results[idx] = fetchResult{
				body:            body,
				contentEncoding: resp.Header.Get("Content-Encoding"),
				status:          resp.StatusCode,
				name:            endpoint.Name,
			}
		}(i, ep)
	}
	wg.Wait()

	var mergedRows []fieldHitEntry
	var errs []error
	okClusters := 0

	for _, res := range results {
		if res.err != nil {
			errs = append(errs, fmt.Errorf("cluster %q: %w", res.name, res.err))
			continue
		}
		if res.status != http.StatusOK {
			errs = append(errs, fmt.Errorf("cluster %q: HTTP %d", res.name, res.status))
			continue
		}
		decoded, decErr := decodeVictoriaLogsJSONBody(res.contentEncoding, res.body)
		if decErr != nil {
			errs = append(errs, fmt.Errorf("cluster %q: %w", res.name, decErr))
			continue
		}
		var env fieldValuesEnvelope
		if err := json.Unmarshal(decoded, &env); err != nil {
			errs = append(errs, fmt.Errorf("cluster %q: %w", res.name, err))
			continue
		}
		okClusters++
		mergedRows = append(mergedRows, env.Values...)
	}

	if okClusters == 0 && len(errs) > 0 {
		writeError(rw, http.StatusBadRequest, fmt.Errorf("federated field API: %v", errs))
		return
	}

	out := mergeAndSortFieldHitEntries(mergedRows, fieldsQuery.Limit, nPath)
	outBytes, err := json.Marshal(out)
	if err != nil {
		writeError(rw, http.StatusInternalServerError, err)
		return
	}

	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(http.StatusOK)
	if _, err := rw.Write(outBytes); err != nil {
		d.logger.Error("federatedVLAPIQuery: write response", "error", err)
	}
}

func mergeAndSortFieldHitEntries(rows []fieldHitEntry, limitStr, apiPath string) fieldValuesEnvelope {
	acc := make(map[string]float64)
	for _, r := range rows {
		if r.Value == "" {
			continue
		}
		acc[r.Value] += r.Hits
	}
	out := make([]fieldHitEntry, 0, len(acc))
	for v, h := range acc {
		out = append(out, fieldHitEntry{Value: v, Hits: h})
	}

	if strings.Contains(apiPath, "stream_field") {
		sort.Slice(out, func(i, j int) bool {
			if out[i].Hits != out[j].Hits {
				return out[i].Hits > out[j].Hits
			}
			return out[i].Value < out[j].Value
		})
	} else {
		sort.Slice(out, func(i, j int) bool {
			return compareFieldValueStrings(out[i].Value, out[j].Value) < 0
		})
	}

	if limitStr != "" {
		if n, err := strconv.Atoi(limitStr); err == nil && n > 0 && len(out) > n {
			out = out[:n]
		}
	}
	return fieldValuesEnvelope{Values: out}
}

func compareFieldValueStrings(a, b string) int {
	if na, err1 := strconv.ParseFloat(a, 64); err1 == nil {
		if nb, err2 := strconv.ParseFloat(b, 64); err2 == nil {
			switch {
			case na < nb:
				return -1
			case na > nb:
				return 1
			default:
				return 0
			}
		}
	}
	if ta, err1 := time.Parse(time.RFC3339Nano, a); err1 == nil {
		if tb, err2 := time.Parse(time.RFC3339Nano, b); err2 == nil {
			return ta.Compare(tb)
		}
	}
	return strings.Compare(a, b)
}
