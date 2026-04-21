package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/data"

	"github.com/VictoriaMetrics/victorialogs-datasource/pkg/utils"
)

const (
	vlClusterLabel     = "vl_cluster"
	vlInstanceURLLabel = "vl_instance_url"
)

func (di *DatasourceInstance) federatedInstantQuery(ctx context.Context, q *Query) backend.DataResponse {
	type fetchResult struct {
		rows []instantLogRow
		err  error
		from string
	}

	results := make([]fetchResult, len(di.federatedEndpoints))
	var wg sync.WaitGroup
	for i, ep := range di.federatedEndpoints {
		wg.Add(1)
		go func(idx int, endpoint clusterEndpoint) {
			defer wg.Done()
			// Each goroutine must use its own Query: getQueryURL / queryInstantURL mutate
			// q.url, q.Expr, and q.TimeRange; sharing one pointer causes races and wrong URLs.
			qLocal := *q
			qLocal.url = nil
			rows, err := di.fetchInstantRowsForEndpoint(ctx, &qLocal, endpoint.URL)
			if err != nil {
				results[idx] = fetchResult{err: err, from: endpoint.Name}
				return
			}
			for j := range rows {
				b, err := appendFederatedLabelsToRow(rows[j].LabelsJSON, endpoint.Name, endpoint.URL)
				if err != nil {
					results[idx] = fetchResult{err: err, from: endpoint.Name}
					return
				}
				rows[j].LabelsJSON = b
			}
			results[idx] = fetchResult{rows: rows, from: endpoint.Name}
		}(i, ep)
	}
	wg.Wait()

	var merged []instantLogRow
	var errs []error
	for _, res := range results {
		if res.err != nil {
			errs = append(errs, fmt.Errorf("cluster %q: %w", res.from, res.err))
			continue
		}
		merged = append(merged, res.rows...)
	}

	if len(errs) > 0 && (!di.federatedPartialOk || len(merged) == 0) {
		return newResponseError(fmt.Errorf("federated query: %v", errs), backend.StatusInternal)
	}

	sort.Slice(merged, func(i, j int) bool {
		return merged[i].Time.After(merged[j].Time)
	})

	max := q.MaxLines
	if max <= 0 {
		max = defaultMaxLines
	}
	if len(merged) > max {
		merged = merged[:max]
	}

	resp := dataResponseFromInstantRows(merged)
	if len(errs) > 0 && di.federatedPartialOk {
		warn := fmt.Sprintf("partial federated results: %v", errs)
		if len(resp.Frames) > 0 && resp.Frames[0].Meta == nil {
			resp.Frames[0].Meta = &data.FrameMeta{}
		}
		if len(resp.Frames) > 0 {
			if resp.Frames[0].Meta.Notices == nil {
				resp.Frames[0].Meta.Notices = []data.Notice{}
			}
			resp.Frames[0].Meta.Notices = append(resp.Frames[0].Meta.Notices, data.Notice{
				Severity: data.NoticeSeverityWarning,
				Text:     warn,
			})
		}
	}
	return resp
}

func (di *DatasourceInstance) fetchInstantRowsForEndpoint(ctx context.Context, q *Query, baseURL string) ([]instantLogRow, error) {
	r, err := di.datasourceQueryWithURL(ctx, q, false, baseURL)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, nil
	}
	defer func() { _ = r.Close() }()

	return parseInstantRows(r)
}

func (di *DatasourceInstance) federatedHitsQuery(ctx context.Context, q *Query) backend.DataResponse {
	type fetchResult struct {
		hr   *HitsResponse
		err  error
		from string
	}

	results := make([]fetchResult, len(di.federatedEndpoints))
	var wg sync.WaitGroup
	for i, ep := range di.federatedEndpoints {
		wg.Add(1)
		go func(idx int, endpoint clusterEndpoint) {
			defer wg.Done()
			qLocal := *q
			qLocal.url = nil
			hr, err := di.fetchHitsForEndpoint(ctx, &qLocal, endpoint.URL)
			results[idx] = fetchResult{hr: hr, err: err, from: endpoint.Name}
		}(i, ep)
	}
	wg.Wait()

	var toMerge []*HitsResponse
	var errs []error
	for _, res := range results {
		if res.err != nil {
			errs = append(errs, fmt.Errorf("cluster %q: %w", res.from, res.err))
			continue
		}
		if res.hr != nil && len(res.hr.Hits) > 0 {
			toMerge = append(toMerge, res.hr)
		}
	}

	merged := mergeHitsResponses(toMerge)
	if len(errs) > 0 && (!di.federatedPartialOk || merged == nil || len(merged.Hits) == 0) {
		return newResponseError(fmt.Errorf("federated hits: %v", errs), backend.StatusInternal)
	}

	if merged == nil || len(merged.Hits) == 0 {
		return backend.DataResponse{Frames: data.Frames{}}
	}

	frames, err := merged.getDataFrames()
	if err != nil {
		return newResponseError(err, backend.StatusInternal)
	}

	resp := backend.DataResponse{Frames: frames}
	if len(errs) > 0 && di.federatedPartialOk {
		warn := fmt.Sprintf("partial federated hits: %v", errs)
		if len(resp.Frames) > 0 {
			if resp.Frames[0].Meta == nil {
				resp.Frames[0].Meta = &data.FrameMeta{}
			}
			if resp.Frames[0].Meta.Notices == nil {
				resp.Frames[0].Meta.Notices = []data.Notice{}
			}
			resp.Frames[0].Meta.Notices = append(resp.Frames[0].Meta.Notices, data.Notice{
				Severity: data.NoticeSeverityWarning,
				Text:     warn,
			})
		}
	}
	return resp
}

func (di *DatasourceInstance) fetchHitsForEndpoint(ctx context.Context, q *Query, baseURL string) (*HitsResponse, error) {
	r, err := di.datasourceQueryWithURL(ctx, q, false, baseURL)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return &HitsResponse{}, nil
	}
	defer func() { _ = r.Close() }()

	var hr HitsResponse
	if err := json.NewDecoder(r).Decode(&hr); err != nil {
		return nil, err
	}
	return &hr, nil
}

// mergeHitsResponses sums hit counts per timestamp for each distinct Fields label set across clusters.
func mergeHitsResponses(parts []*HitsResponse) *HitsResponse {
	if len(parts) == 0 {
		return nil
	}

	type accKey string
	accum := make(map[accKey]map[int64]float64)
	fieldsByKey := make(map[accKey]map[string]string)

	for _, hr := range parts {
		if hr == nil {
			continue
		}
		for _, hit := range hr.Hits {
			key := accKey(hitFieldsKey(hit.Fields))
			if accum[key] == nil {
				accum[key] = make(map[int64]float64)
				fieldsByKey[key] = copyStringMap(hit.Fields)
			}
			for i := range hit.Timestamps {
				t, err := utils.GetTime(hit.Timestamps[i])
				if err != nil {
					continue
				}
				nano := t.UnixNano()
				accum[key][nano] += hit.Values[i]
			}
		}
	}

	keys := make([]accKey, 0, len(accum))
	for k := range accum {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })

	out := make([]Hit, 0, len(keys))
	for _, key := range keys {
		points := accum[key]
		nanos := make([]int64, 0, len(points))
		for n := range points {
			nanos = append(nanos, n)
		}
		sort.Slice(nanos, func(i, j int) bool { return nanos[i] < nanos[j] })

		timestamps := make([]string, len(nanos))
		values := make([]float64, len(nanos))
		for i, n := range nanos {
			timestamps[i] = time.Unix(0, n).UTC().Format(time.RFC3339Nano)
			values[i] = points[n]
		}
		out = append(out, Hit{
			Fields:     fieldsByKey[key],
			Timestamps: timestamps,
			Values:     values,
		})
	}

	return &HitsResponse{Hits: out}
}

func hitFieldsKey(fields map[string]string) string {
	if len(fields) == 0 {
		return ""
	}
	names := make([]string, 0, len(fields))
	for k := range fields {
		names = append(names, k)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, k := range names {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(fields[k])
		b.WriteByte(';')
	}
	return b.String()
}

func copyStringMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
