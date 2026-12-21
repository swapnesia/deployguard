package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

func docker(ctx context.Context, input string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.WaitDelay = time.Second
	cmd.Stdin = strings.NewReader(input)
	if input != "" {
		cmd.Stderr = os.Stderr
	}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("docker %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

var errContainerCount = errors.New("expected one running container")

func running(ctx context.Context, service string) (string, error) {
	id, err := docker(ctx, "", "compose", "-f", "compose.yaml", "ps", "-q", service)
	if err != nil {
		return "", err
	}
	if len(strings.Fields(id)) != 1 {
		return "", fmt.Errorf("%w for %s", errContainerCount, service)
	}
	return docker(ctx, "", "inspect", "--format", "{{.Image}}", id)
}

func composeImage(ctx context.Context, service, image string, validate bool) error {
	override, err := json.Marshal(map[string]any{"services": map[string]any{service: map[string]string{"image": image}}})
	if err != nil {
		return err
	}
	args := []string{"compose", "-f", "compose.yaml", "-f", "-"}
	if validate {
		args = append(args, "config", "--quiet")
	} else {
		args = append(args, "up", "-d", "--no-deps", "--no-build", "--pull", "never", "--wait", "--wait-timeout", "45", service)
	}
	_, err = docker(ctx, string(override), args...)
	return err
}
