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

func query(ctx context.Context, endpoint, expr string) (float64, error) {
	addr := strings.TrimRight(endpoint, "/") + "/api/v1/query?query=" + url.QueryEscape(expr)
	req, err := http.NewRequestWithContext(ctx, "GET", addr, nil)
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, errors.New(resp.Status)
	}
	var result struct {
		Status string
		Data   struct {
			ResultType string
			Result     []struct{ Value []json.RawMessage }
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, err
	}
	rows := result.Data.Result
	if result.Status != "success" || result.Data.ResultType != "vector" || len(rows) != 1 || len(rows[0].Value) != 2 {
		return 0, errors.New("expected one Prometheus series")
	}
	var raw string
	if err := json.Unmarshal(rows[0].Value[1], &raw); err != nil {
		return 0, err
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, fmt.Errorf("invalid measurement %q", raw)
	}
	return v, nil
}

type readings map[string]float64

func (c config) measure(ctx context.Context) (readings, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.Health, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("health: %s", resp.Status)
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
