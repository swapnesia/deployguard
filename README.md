# DeployGuard

Deploy one Docker Compose service and roll back if real requests start failing.

The demo ships an API that returns `200` on `/health` and `503` on `/orders`.
k6 calls the orders endpoint while Prometheus tracks the failure rate.
DeployGuard samples it three times, restores the previous image, then checks recovery.

## Run the failure drill

Install Go 1.25+, Python 3.9+ and Docker with Compose v2.20+.
Run from the repository root with ports 18080 and 19090 free.

```sh
make demo
```

On Windows use `python demo/run.py`. The drill builds two local images, starts
the `deployguard-demo` stack and removes its containers and volumes on exit.
The runner checks both the reason for rollback and the response from
`/orders`. Inspect the measurements in `demo/report.json` after the run.

## Deploy a service

Build the binary with `go build -o deployguard .`. Run it from a directory
containing `compose.yaml` and a `deployguard.yaml` like this one.

```yaml
service: api
health: http://localhost:8080/health
prometheus: http://localhost:9090
warmup: 75s
interval: 15s
samples: 8
failures: 3
metrics:
  p95_seconds:
    query: |
      histogram_quantile(0.95,
        sum by (le) (rate(http_request_duration_seconds_bucket{job="api"}[1m]))
      )
    max: 0.5
    increase: 50
```

```sh
docker pull registry.example.com/api:1.4.2
deployguard deploy --image registry.example.com/api:1.4.2 > report.json
```

The service must have one running container. DeployGuard tags its image by
ID before replacing it. Compose receives an in-memory override and starts
only the selected service. **Update the image in your source of truth after
acceptance.** A later plain `docker compose up` uses the image in your file.

### Decision rules

- A failing baseline stops the deployment before Compose replaces anything.
- Each PromQL expression must yield one finite, nonnegative sample. Scope queries
  to the target service and enforce minimum traffic in PromQL as in the
  [demo config](demo/deployguard.yaml). Set warmup longer than the query window.
- A baseline of 0.2 seconds and `increase: 50` gives a limit of 0.3 seconds.
  The absolute maximum always applies. A zero baseline or zero increase
  disables the relative check.
- A failed health check, missing metric or exceeded limit counts as a failure.
  A passing sample resets the streak. The last sample must pass even if the
  streak is short. An interrupted rollout also triggers recovery.
- Recovery gets one attempt and a separate five-minute deadline. DeployGuard
  verifies the image ID, waits for warmup and checks health and metrics again.

| JSON status | Exit | Meaning |
| --- | ---: | --- |
| `accepted` | 0 | Candidate passed |
| `aborted` | 1 | Preflight failed |
| `rolled_back` | 1 | Candidate rejected and recovery verified |
| `rollback_failed` | 1 | Check the running container and monitoring manually |

Invalid arguments or configuration exit with code 2. Progress goes to stderr.

### Operating limits

Use a single deployment writer. The lock covers one working directory.
After a hard kill, inspect the running image before clearing `.deployguard.lock`.
The rollback tags remain on the Docker host. Remove old tags according to your
retention policy. Compose may interrupt traffic during replacement. Rollback
only restores the image. Database changes must remain backward compatible.

## Development

`go test ./...` runs without Docker. CI also runs the failure drill and
uploads the JSON report. The rollout logic lives in [deploy.go](deploy.go),
Docker commands in [compose.go](compose.go) and HTTP checks in
[monitor.go](monitor.go).
