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
		addPartialWarning(&resp, fmt.Sprintf("partial federated results: %v", errs))
	}
	return resp
}

// addPartialWarning attaches a warning notice to the first frame (no-op without frames).
func addPartialWarning(resp *backend.DataResponse, warn string) {
	if len(resp.Frames) == 0 {
		return
	}
	if resp.Frames[0].Meta == nil {
		resp.Frames[0].Meta = &data.FrameMeta{}
	}
	resp.Frames[0].Meta.Notices = append(resp.Frames[0].Meta.Notices, data.Notice{
		Severity: data.NoticeSeverityWarning,
		Text:     warn,
	})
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
		addPartialWarning(&resp, fmt.Sprintf("partial federated hits: %v", errs))
	}
	return resp
}

// federatedStatsQuery runs stats/statsRange on every cluster and keeps each cluster's series
// separate, tagged with vl_cluster/vl_instance_url (values are not summed: avg, quantile,
// count_uniq etc. are not additive across clusters).
func (di *DatasourceInstance) federatedStatsQuery(ctx context.Context, q *Query) backend.DataResponse {
	type fetchResult struct {
		resultType string
		series     []Result
		err        error
		from       string
	}

	results := make([]fetchResult, len(di.federatedEndpoints))
	var wg sync.WaitGroup
	for i, ep := range di.federatedEndpoints {
		wg.Add(1)
		go func(idx int, endpoint clusterEndpoint) {
			defer wg.Done()
			qLocal := *q
			qLocal.url = nil
			rt, series, err := di.fetchStatsForEndpoint(ctx, &qLocal, endpoint.URL)
			for j := range series {
				if series[j].Labels == nil {
					series[j].Labels = Labels{}
				}
				series[j].Labels[vlClusterLabel] = endpoint.Name
				series[j].Labels[vlInstanceURLLabel] = endpoint.URL
			}
			results[idx] = fetchResult{resultType: rt, series: series, err: err, from: endpoint.Name}
		}(i, ep)
	}
	wg.Wait()

	var resultType string
	var merged []Result
	var errs []error
	for _, res := range results {
		if res.err != nil {
			errs = append(errs, fmt.Errorf("cluster %q: %w", res.from, res.err))
			continue
		}
		if len(res.series) == 0 {
			continue
		}
		if resultType == "" {
			resultType = res.resultType
		} else if res.resultType != resultType {
			errs = append(errs, fmt.Errorf("cluster %q: result type %q differs from %q", res.from, res.resultType, resultType))
			continue
		}
		merged = append(merged, res.series...)
	}

	if len(errs) > 0 && (!di.federatedPartialOk || len(merged) == 0) {
		return newResponseError(fmt.Errorf("federated stats: %v", errs), backend.StatusInternal)
	}
	if len(merged) == 0 {
		return backend.DataResponse{Frames: data.Frames{}}
	}

	raw, err := json.Marshal(merged)
	if err != nil {
		return newResponseError(err, backend.StatusInternal)
	}
	resp := statsDataResponse(&Response{Data: Data{ResultType: resultType, Result: raw}}, q)
	if len(errs) > 0 && resp.Error == nil {
		addPartialWarning(&resp, fmt.Sprintf("partial federated stats: %v", errs))
	}
	return resp
}

func (di *DatasourceInstance) fetchStatsForEndpoint(ctx context.Context, q *Query, baseURL string) (string, []Result, error) {
	r, err := di.datasourceQueryWithURL(ctx, q, false, baseURL)
	if err != nil {
		return "", nil, err
	}
	if r == nil {
		return "", nil, nil
	}
	defer func() { _ = r.Close() }()

	var rs Response
	if err := json.NewDecoder(r).Decode(&rs); err != nil {
		return "", nil, fmt.Errorf("failed to decode body response: %w", err)
	}
	var series []Result
	if len(rs.Data.Result) > 0 {
		if err := json.Unmarshal(rs.Data.Result, &series); err != nil {
			return "", nil, fmt.Errorf("failed to decode stats result: %w", err)
		}
	}
	return rs.Data.ResultType, series, nil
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
