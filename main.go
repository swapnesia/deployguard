package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
)

func run(ctx context.Context, c config, r *report, dryRun bool) error {
	lock, err := os.OpenFile(".deployguard.lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	lock.Close()
	defer os.Remove(".deployguard.lock")
	previous, err := running(ctx, c.Service)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(previous, "sha256:") {
		return errors.New("invalid running image ID")
	}
	r.Previous = previous
	candidate, err := docker(ctx, "", "image", "inspect", "--format", "{{.Id}}", r.Image)
	if err != nil {
		return fmt.Errorf("pull or build %s first: %w", r.Image, err)
	}
	if candidate == previous {
		return errors.New("candidate already running")
	}
	if dryRun {
		if err := composeImage(ctx, c.Service, r.Image, true); err != nil {
			return err
		}
		if _, err := r.record(ctx, c, "baseline", nil); err != nil {
			return fmt.Errorf("baseline: %w", err)
		}
		r.Status = "ready"
		return nil
	}
	r.Previous = "deployguard/rollback:" + strings.TrimPrefix(previous, "sha256:")
	if _, err := docker(ctx, "", "image", "tag", previous, r.Previous); err != nil {
		return err
	}
	return r.deploy(ctx, c, func(ctx context.Context, image string) error {
		if err := composeImage(ctx, c.Service, image, false); err != nil {
			return err
		}
		actual, err := running(ctx, c.Service)
		if err != nil {
			return err
		}
		expected := candidate
		if image == r.Previous {
			expected = previous
		}
		if actual != expected {
			return fmt.Errorf("expected %s, running %s", expected, actual)
		}
		return nil
	})
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		if info, ok := debug.ReadBuildInfo(); ok && version == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
		fmt.Println("deployguard", version)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "check" {
		os.Exit(checkCommand(os.Args[2:]))
	}
	if len(os.Args) < 2 || os.Args[1] != "deploy" {
		fmt.Fprintln(os.Stderr, "usage: deployguard check [--config FILE]")
		fmt.Fprintln(os.Stderr, "usage: deployguard deploy --image IMAGE [--config FILE] [--dry-run]")
		os.Exit(2)
	}
	flags := flag.NewFlagSet("deploy", flag.ExitOnError)
	path := flags.String("config", "deployguard.yaml", "monitoring rules")
	image := flags.String("image", "", "local candidate image")
	dryRun := flags.Bool("dry-run", false, "validate Compose, image and baseline without changing Docker")
	flags.Parse(os.Args[2:])
	if *image == "" || strings.HasPrefix(*image, "-") || strings.ContainsAny(*image, " \t\n\r$") || flags.NArg() != 0 {
		flags.Usage()
		os.Exit(2)
	}
	c, err := loadConfig(*path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	r := report{Service: c.Service, Image: *image, Status: "aborted"}
	err = run(ctx, c, &r, *dryRun)
	stop()
	if err != nil {
		r.Error = err.Error()
		fmt.Fprintln(os.Stderr, err)
	}
	out := json.NewEncoder(os.Stdout)
	out.SetIndent("", "  ")
	if writeErr := out.Encode(r); writeErr != nil {
		fmt.Fprintln(os.Stderr, writeErr)
		os.Exit(1)
	}
	if err != nil {
		os.Exit(1)
	}
}

var version = "dev"
