package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

type sample struct {
	Phase  string    `json:"phase"`
	At     time.Time `json:"at"`
	Values readings  `json:"values,omitempty"`
	Error  string    `json:"error,omitempty"`
}

type report struct {
	Service  string   `json:"service"`
	Image    string   `json:"image"`
	Previous string   `json:"previous,omitempty"`
	Status   string   `json:"status"`
	Error    string   `json:"error,omitempty"`
	Samples  []sample `json:"samples"`
}

func (r *report) record(ctx context.Context, c config, phase string, base readings) (readings, error) {
	values, err := c.measure(ctx)
	if err == nil {
		err = c.check(values, base)
	}
	s := sample{Phase: phase, At: time.Now().UTC(), Values: values}
	if err != nil {
		s.Error = err.Error()
	}
	r.Samples = append(r.Samples, s)
	fmt.Fprintln(os.Stderr, phase, values, s.Error)
	return values, err
}

func wait(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (r *report) observe(ctx context.Context, c config, base readings) error {
	if err := wait(ctx, c.Warmup); err != nil {
		return err
	}
	streak := 0
	for i := 0; i < c.Samples; i++ {
		if i > 0 {
			if err := wait(ctx, c.Interval); err != nil {
				return err
			}
		}
		_, err := r.record(ctx, c, "candidate", base)
		if err == nil {
			streak = 0
			continue
		}
		streak++
		if streak >= c.Failures || i == c.Samples-1 {
			return err
		}
	}
	return ctx.Err()
}

func (r *report) deploy(ctx context.Context, c config, switchImage func(context.Context, string) error) error {
	base, err := r.record(ctx, c, "baseline", nil)
	if err != nil {
		return fmt.Errorf("baseline: %w", err)
	}
	err = switchImage(ctx, r.Image)
	if err == nil {
		err = r.observe(ctx, c, base)
	}
	if err == nil {
		r.Status = "accepted"
		return nil
	}

	fmt.Fprintln(os.Stderr, "restoring", r.Previous)
	r.Status = "rollback_failed"
	recovery, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	restoreErr := switchImage(recovery, r.Previous)
	if restoreErr == nil {
		restoreErr = wait(recovery, c.Warmup)
	}
	if restoreErr == nil {
		_, restoreErr = r.record(recovery, c, "recovery", base)
	}
	if restoreErr != nil {
		return errors.Join(err, fmt.Errorf("recovery: %w", restoreErr))
	}
	r.Status = "rolled_back"
	return err
}
