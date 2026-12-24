package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var client = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

var errNoData = errors.New("no samples")
var errUnavailable = errors.New("endpoint unavailable")

func get(ctx context.Context, addr string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, errors.New("invalid endpoint")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errUnavailable
	}
	return resp, nil
}

func prometheusURL(endpoint, expr string) (string, error) {
	u, err := endpointURL(endpoint)
	if err != nil {
		return "", fmt.Errorf("Prometheus: %w", err)
	}
	if strings.Contains(endpoint, "#") {
		return "", errors.New("Prometheus endpoint cannot include a fragment")
	}
	params, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", errors.New("Prometheus endpoint has malformed query parameters")
	}
	if params.Has("time") {
		return "", errors.New("Prometheus endpoint cannot pin the query time")
	}
	params.Set("query", expr)
	// Preserve the escaped mount prefix, including encoded slashes.
	u.RawPath = strings.TrimRight(u.EscapedPath(), "/") + "/api/v1/query"
	u.Path, _ = url.PathUnescape(u.RawPath)
	u.RawQuery = params.Encode()
	return u.String(), nil
}

func query(ctx context.Context, endpoint, expr string) (float64, error) {
	addr, err := prometheusURL(endpoint, expr)
	if err != nil {
		return 0, err
	}
	resp, err := get(ctx, addr)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, fmt.Errorf("Prometheus HTTP %d", resp.StatusCode)
	}
	var result struct {
		Status string
		Data   struct {
			ResultType string
			Result     []struct{ Value []json.RawMessage }
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, errors.New("invalid Prometheus response")
	}
	rows := result.Data.Result
	if result.Status == "success" && result.Data.ResultType == "vector" && rows != nil && len(rows) == 0 {
		return 0, errNoData
	}
	if result.Status != "success" || result.Data.ResultType != "vector" || len(rows) != 1 || len(rows[0].Value) != 2 {
		return 0, errors.New("expected one Prometheus series")
	}
	var raw string
	if err := json.Unmarshal(rows[0].Value[1], &raw); err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, errors.New("expected a finite nonnegative measurement")
	}
	return v, nil
}

type readings map[string]float64

func (c config) healthStatus(ctx context.Context) (int, error) {
	resp, err := get(ctx, c.Health)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return resp.StatusCode, fmt.Errorf("health: HTTP %d", resp.StatusCode)
	}
	return resp.StatusCode, nil
}

func (c config) measure(ctx context.Context) (readings, error) {
	if _, err := c.healthStatus(ctx); err != nil {
		return nil, err
	}
	values := readings{}
	for name, m := range c.Metrics {
		v, err := query(ctx, c.Prometheus, m.Query)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		values[name] = v
	}
	return values, nil
}

func (c config) check(values, base readings) error {
	for name, m := range c.Metrics {
		limit := m.Max
		if m.Increase > 0 && base[name] > 0 {
			limit = min(limit, base[name]*(1+m.Increase/100))
		}
		if values[name] > limit {
			return fmt.Errorf("%s: %.4g exceeds %.4g", name, values[name], limit)
		}
	}
	return nil
}
