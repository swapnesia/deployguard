package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"time"
)

type metricCheck struct {
	Status   string   `json:"status"`
	Value    *float64 `json:"value,omitempty"`
	Max      float64  `json:"max"`
	Increase float64  `json:"increase_percent,omitempty"`
	Error    string   `json:"error,omitempty"`
}

type diagnosis struct {
	Service string                 `json:"service"`
	Status  string                 `json:"status"`
	Compose string                 `json:"compose"`
	HTTP    int                    `json:"http_status"`
	Metrics map[string]metricCheck `json:"metrics"`
}

var errEngine = errors.New("Docker engine unavailable")

func inspectService(ctx context.Context, service string) (string, error) {
	version, err := docker(ctx, "", "version", "--format", "{{.Server.Version}}")
	if err != nil || version == "" {
		return "", errEngine
	}
	return running(ctx, service)
}

func diagnose(ctx context.Context, c config, inspect func(context.Context, string) (string, error)) diagnosis {
	d := diagnosis{Service: c.Service, Status: "ready", Compose: "running", Metrics: make(map[string]metricCheck)}
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	image, err := inspect(probe, c.Service)
	cancel()
	if err != nil || image == "" {
		d.Status = "failed"
		d.Compose = "error"
		if errors.Is(err, errContainerCount) {
			d.Compose = "expected_one_running_container"
		} else if errors.Is(err, errEngine) {
			d.Compose = "engine_unavailable"
		}
	}
	fmt.Fprintln(os.Stderr, "compose", c.Service, d.Compose)
	d.HTTP, err = c.healthStatus(ctx)
	if err != nil {
		d.Status = "failed"
		fmt.Fprintln(os.Stderr, err)
	} else {
		fmt.Fprintln(os.Stderr, "health HTTP", d.HTTP)
	}
	for _, name := range slices.Sorted(maps.Keys(c.Metrics)) {
		m := c.Metrics[name]
		result := metricCheck{Status: "ok", Max: m.Max, Increase: m.Increase}
		v, err := query(ctx, c.Prometheus, m.Query)
		if err != nil {
			result.Status = "query_error"
			if errors.Is(err, errNoData) {
				result.Status = "no_data"
			}
			if errors.Is(err, errUnavailable) {
				result.Status = "unavailable"
			}
			result.Error = err.Error()
			fmt.Fprintf(os.Stderr, "%q %s (%s), max %g\n", name, result.Status, result.Error, m.Max)
		} else {
			result.Value = &v
			if v > m.Max {
				result.Status = "exceeded"
			}
			fmt.Fprintf(os.Stderr, "%q %s, value %g, max %g\n", name, result.Status, v, m.Max)
		}
		if result.Status != "ok" {
			d.Status = "failed"
		}
		d.Metrics[name] = result
	}
	return d
}

func checkCommand(args []string) int {
	flags := flag.NewFlagSet("check", flag.ExitOnError)
	path := flags.String("config", "deployguard.yaml", "monitoring rules")
	flags.Parse(args)
	if flags.NArg() != 0 {
		flags.Usage()
		return 2
	}
	c, err := loadConfig(*path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Cannot read configuration. Check the YAML fields, endpoints and thresholds.")
		return 2
	}
	d := diagnose(context.Background(), c, inspectService)
	if err := json.NewEncoder(os.Stdout).Encode(d); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if d.Status != "ready" {
		return 1
	}
	return 0
}
