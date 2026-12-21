package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDiagnosis(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			http.Error(w, "secret", 503)
			return
		}
		rows := `[{"value":[1,"0"]}]`
		switch r.URL.Query().Get("query") {
		case "absent":
			rows = "[]"
		case "slow":
			rows = `[{"value":[1,"3"]}]`
		case "invalid":
			http.Error(w, "secret", 422)
			return
		case "private":
			rows = `[{"value":[1,"secret"]}]`
		}
		fmt.Fprintf(w, `{"status":"success","data":{"resultType":"vector","result":%s}}`, rows)
	}))
	defer s.Close()
	c := config{Service: "api", Health: s.URL + "/health?token=secret", Prometheus: s.URL, Metrics: map[string]metric{}}
	expected := map[string]string{"absent": "no_data", "slow": "exceeded", "invalid": "query_error", "private": "query_error", "ok": "ok"}
	for k := range expected {
		c.Metrics[k] = metric{Query: k, Max: 2}
	}
	d := diagnose(t.Context(), c, func(context.Context, string) (string, error) { return "", errContainerCount })
	if d.Status != "failed" || d.HTTP != 503 || d.Compose != "expected_one_running_container" {
		t.Fatal(d)
	}
	for k, status := range expected {
		if d.Metrics[k].Status != status {
			t.Error(k, d.Metrics[k])
		}
	}
	if d.Metrics["absent"].Value != nil || *d.Metrics["ok"].Value != 0 || *d.Metrics["slow"].Value != 3 {
		t.Fatal(d)
	}
	data, err := json.Marshal(d)
	if err != nil || strings.Contains(string(data), "secret") {
		t.Fatal(err, string(data))
	}

	c.Health = s.URL
	c.Metrics = map[string]metric{"requests": {Query: "ok", Max: 0, Increase: 30}}
	inspect := func(context.Context, string) (string, error) { return "sha256:abc", nil }
	d = diagnose(t.Context(), c, inspect)
	if d.Status != "ready" || d.HTTP != 200 || d.Metrics["requests"].Increase != 30 {
		t.Fatal(d)
	}
	s.Close()
	d = diagnose(t.Context(), c, inspect)
	if d.Status != "failed" || d.HTTP != 0 || d.Metrics["requests"].Status != "unavailable" {
		t.Fatal(d)
	}
}
