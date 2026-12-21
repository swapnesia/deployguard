package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestDeployment(t *testing.T) {
	for _, tc := range []struct {
		name     string
		values   []string
		status   string
		switches []string
	}{
		{"healthy", []string{"100", "110", "120", "100"}, "accepted", []string{"new"}},
		{"transient", []string{"100", "160", "110", "100"}, "accepted", []string{"new"}},
		{"relative", []string{"100", "151", "160", "100"}, "rolled_back", []string{"new", "old"}},
		{"absolute", []string{"190", "201", "210", "190"}, "rolled_back", []string{"new", "old"}},
		{"unhealthy baseline", []string{"201"}, "aborted", nil},
		{"missing baseline", []string{"NaN"}, "aborted", nil},
		{"telemetry lost", []string{"100", "NaN", "+Inf", "100"}, "rolled_back", []string{"new", "old"}},
		{"unhealthy at end", []string{"100", "100", "100", "300", "100"}, "rolled_back", []string{"new", "old"}},
		{"failed recovery", []string{"100", "160", "170", "180"}, "rollback_failed", []string{"new", "old"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" {
					return
				}
				i := int(calls.Add(1)) - 1
				if r.URL.Path != "/api/v1/query" || r.URL.Query().Get("query") != "sum(api)" || i >= len(tc.values) {
					t.Error("unexpected query", r.URL)
					w.WriteHeader(400)
					return
				}
				fmt.Fprintf(w, `{"status":"success","data":{"resultType":"vector","result":[{"value":[123,%q]}]}}`, tc.values[i])
			}))
			defer server.Close()
			c := config{Health: server.URL + "/health", Prometheus: server.URL, Interval: time.Millisecond, Samples: 3, Failures: 2, Metrics: map[string]metric{"latency": {Query: "sum(api)", Max: 200, Increase: 50}}}
			r := report{Status: "aborted", Image: "new", Previous: "old"}
			var switches []string
			err := r.deploy(t.Context(), c, func(_ context.Context, image string) error {
				switches = append(switches, image)
				return nil
			})
			if (err == nil) != (tc.status == "accepted") || r.Status != tc.status || !slices.Equal(switches, tc.switches) || int(calls.Load()) != len(tc.values) {
				t.Fatalf("%+v, switched %v, error %v", r, switches, err)
			}
		})
	}
}

func TestInterruptedDeployment(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	c := config{Health: server.URL, Samples: 1, Failures: 1}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := report{Image: "new", Previous: "old"}
	err := r.deploy(ctx, c, func(ctx context.Context, image string) error {
		if image == "new" {
			cancel()
			return ctx.Err()
		}
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) || r.Status != "rolled_back" {
		t.Fatalf("%s: %v", r.Status, err)
	}
}

func TestConfig(t *testing.T) {
	c, err := loadConfig("demo/deployguard.yaml")
	if err != nil || c.Metrics["error_percent"].Max != 2 || c.Interval != 2*time.Second {
		t.Fatal(c, err)
	}
	data, err := os.ReadFile("demo/deployguard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	file := t.TempDir() + "/bad.yaml"
	if err := os.WriteFile(file, append(data, []byte("\nfailuers: 0\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(file); err == nil {
		t.Fatal("accepted unknown field")
	}
}

func TestAmbiguousMetrics(t *testing.T) {
	for _, rows := range []string{`[]`, `[{"value":[0,"1"]},{"value":[0,"2"]}]`, `[{"value":[]}]`} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"status":"success","data":{"resultType":"vector","result":%s}}`, rows)
		}))
		_, err := query(t.Context(), s.URL, "up")
		s.Close()
		if err == nil {
			t.Error("accepted", rows)
		}
	}
}

func TestRollbackOnStartError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	c := config{Health: server.URL, Samples: 1, Failures: 1}
	r := report{Image: "candidate", Previous: "stable"}
	start := errors.New("container failed to start")
	restore := errors.New("original image unavailable")
	var switches []string
	err := r.deploy(t.Context(), c, func(ctx context.Context, image string) error {
		switches = append(switches, image)
		if image == "candidate" {
			return start
		}
		return restore
	})
	if !errors.Is(err, start) || !errors.Is(err, restore) || r.Status != "rollback_failed" || !slices.Equal(switches, []string{"candidate", "stable"}) {
		t.Fatalf("%v: %s, %v", switches, r.Status, err)
	}
}

func TestExclusiveDeployment(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".deployguard.lock", []byte("busy"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), config{}, &report{}, false); !errors.Is(err, os.ErrExist) {
		t.Fatalf("lock error: %v", err)
	}
	if b, err := os.ReadFile(".deployguard.lock"); err != nil || string(b) != "busy" {
		t.Fatal("another deployment's lock was modified")
	}
}
