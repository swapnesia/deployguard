package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"regexp"
	"time"

	"go.yaml.in/yaml/v3"
)

type config struct {
	Service    string
	Health     string
	Prometheus string
	Warmup     time.Duration
	Interval   time.Duration
	Samples    int
	Failures   int
	Metrics    map[string]metric
}

type metric struct {
	Query    string
	Max      float64
	Increase float64
}

func endpointURL(addr string) (*url.URL, error) {
	u, err := url.Parse(addr)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return nil, errors.New("expected HTTP(S) endpoint without credentials")
	}
	return u, nil
}

func loadConfig(path string) (config, error) {
	var c config
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	d := yaml.NewDecoder(f)
	d.KnownFields(true)
	if err := d.Decode(&c); err != nil {
		return c, err
	}
	if d.Decode(new(any)) != io.EOF {
		return c, errors.New("expected one YAML document")
	}
	if !regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]*$").MatchString(c.Service) || len(c.Metrics) == 0 {
		return c, errors.New("provide a Compose service and at least one metric")
	}
	if _, err := endpointURL(c.Health); err != nil {
		return c, fmt.Errorf("health: %w", err)
	}
	if _, err := prometheusURL(c.Prometheus, ""); err != nil {
		return c, err
	}
	if c.Warmup < 0 || c.Interval <= 0 || c.Failures < 1 || c.Samples < c.Failures {
		return c, errors.New("require warmup >= 0, interval > 0 and 1 <= failures <= samples")
	}
	for name, m := range c.Metrics {
		if name == "" || m.Query == "" || m.Max < 0 || m.Increase < 0 || math.IsNaN(m.Max+m.Increase) || math.IsInf(m.Max+m.Increase, 0) {
			return c, fmt.Errorf("invalid metric %q", name)
		}
	}
	return c, nil
}
