package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPrometheusURLWithBaseParameters(t *testing.T) {
	expr := `sum(rate(api_total{path="/v1?a=b+c"}[5m]))`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/tenant%2Fblue/prom/api/v1/query" ||
			!reflect.DeepEqual(r.URL.Query()["route"], []string{"north & south", "west"}) ||
			!reflect.DeepEqual(r.URL.Query()["query"], []string{expr}) {
			t.Errorf("wrong request target or parameters: %v", r.URL)
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"value":[1,"2.5"]}]}}`))
	}))
	defer server.Close()

	base := server.URL + "/tenant%2Fblue/prom/?route=north%20%26%20south&route=west&query=stale"
	if got, err := query(t.Context(), base, expr); got != 2.5 || err != nil {
		t.Fatalf("got %g, %v; want 2.5", got, err)
	}
}

func TestPrometheusInvalidBaseParameters(t *testing.T) {
	data, err := os.ReadFile("demo/deployguard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"?route=private%zz", "?time=123", "#section", "#"} {
		t.Run(suffix, func(t *testing.T) {
			// A typed quote keeps the fragment part of the YAML scalar.
			base := strings.Replace(string(data), "http://127.0.0.1:19090", "'http://127.0.0.1:19090"+suffix+"'", 1)
			file := filepath.Join(t.TempDir(), "bad.yaml")
			if err := os.WriteFile(file, []byte(base), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := loadConfig(file)
			if err == nil || !strings.Contains(err.Error(), "Prometheus") || strings.Contains(err.Error(), "private") {
				t.Fatalf("wanted a Prometheus configuration error without URL data, got %v", err)
			}
		})
	}
}
