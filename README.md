# DeployGuard

[Interactive demo](https://swapnesia.github.io/deployguard/) · [Download the latest release](https://github.com/swapnesia/deployguard/releases/latest) · [Share a result](https://github.com/swapnesia/deployguard/discussions)

Automatic rollback for Docker Compose using Prometheus and HTTP health checks.
DeployGuard is a Go CLI for a single service on one host.

**What if `/health` returns 200 but `/orders` returns 503?** The container
can pass its health check while customers lose every request. DeployGuard
compares a candidate with the running version, restores the previous image
when a threshold trips and exits with code 1 so the pipeline fails.

Use it when you have a Compose service, a Prometheus endpoint and enough
traffic to measure errors or latency during a release. Replacing a single
container can interrupt requests. Test on staging first.

## Install

On Windows, run `Get-FileHash .\deployguard_*_windows_amd64.zip -Algorithm SHA256` in the download folder and compare the hash with the matching entry in `SHA256SUMS`.

Download a [release archive](https://github.com/swapnesia/deployguard/releases)
for your system and compare its SHA-256 digest with `SHA256SUMS` before
extracting the binary. Alternatively, build from source with Go 1.25+.

```sh
git clone --branch v0.2.2 --depth 1 https://github.com/swapnesia/deployguard.git
cd deployguard
go install .
deployguard deploy --help
```

## Run the failure drill

**Without local Docker** — [fork the repository](https://github.com/swapnesia/deployguard/fork),
move [.github/ci.yml](.github/ci.yml) to .github/workflows/ci.yml in your fork,
commit the change, open **Actions**, enable workflows if needed, select **ci**
and click **Run workflow** on `main`. The job uses a GitHub-hosted Linux runner
and requires no deployment credentials. Open the run summary for the error
rates or download the `deployment-report` artifact.

**On your machine**

The demo requires Go 1.25+, Python 3.9+ and Docker with Compose v2.20+.
Leave ports 18080 and 19090 free. The script builds the CLI from source.
If you already cloned the project above, run only the last command.

```sh
git clone https://github.com/swapnesia/deployguard.git
cd deployguard
python3 demo/run.py
```

On Windows use `python demo/run.py`. The drill builds three local images, starts
an isolated Compose project and removes its containers and volumes on exit.
The runner checks both the reason for rollback and the response from
`/orders`. Inspect the measurements in `demo/report.json` after the run.

| Expected phase | Health endpoint | Orders under k6 load | Decision |
| --- | --- | --- | --- |
| Dry run | 200 | 200 | Validate the baseline without replacing the container |
| Healthy release | 200 | 201 | Accept after five checks |
| Candidate | 200 | 503 | Roll back after three failures above 2% |
| Recovery | 200 | 201 | Verify the last accepted release and report `rolled_back` |

The [demo policy](demo/deployguard.yaml) requires ten requests per six-second
window. A quiet service can trigger rollback because missing data counts
as a failed check. Use synthetic traffic when real traffic is sparse.

## Check a running service

From the Compose directory, run this before building or pulling a candidate.

```sh
deployguard check --config deployguard.yaml > checks.json
```

The command inspects the current container, calls the health endpoint and
queries each metric even if a previous check failed. It creates no tags,
locks or containers. The terminal summary goes to stderr and JSON to stdout.

| Result | Meaning |
| --- | --- |
| `ready` (exit 0) | One running container, HTTP 2xx and every metric within its maximum |
| `failed` (exit 1) | At least one check failed. HTTP status 0 means no response |
| Exit 2 | Invalid arguments or configuration |

If Compose reports `engine_unavailable`, check `docker version` and start the
Docker engine. The Docker probe has a ten-second timeout. HTTP and metric
checks still run if Docker is offline.

Each metric reports `ok`, `exceeded`, `no_data`, `unavailable` or `query_error`.
Check traffic and labels for an empty vector, connectivity for an unreachable
endpoint, and the expression or response shape for a query error. A missing
value is omitted, never reported as zero. Relative increases are listed for
reference and only evaluated during deployment against its baseline.
Use `deploy --dry-run --image IMAGE` to also validate a candidate.

The Prometheus URL is a base endpoint. Prefixes such as
`https://metrics.example.com/prometheus` and proxy query parameters are
preserved when calling `/api/v1/query`. The configured PromQL replaces any
`query` parameter in the base URL. Malformed parameters, fragments and a
fixed `time` parameter are rejected before a Docker check or rollout.

## Deploy a service

Run the installed CLI from a directory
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
deployguard deploy --dry-run --image registry.example.com/api:1.4.2
deployguard deploy --image registry.example.com/api:1.4.2 > report.json
```

The dry run inspects local images, validates the merged Compose configuration
and samples health and metrics. It cannot predict whether the new image will start.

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
| `ready` | 0 | Dry run passed |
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

`go test ./...` runs without Docker. Run `make demo` for the container drill.
The rollout logic lives in [deploy.go](deploy.go),
Docker commands in [compose.go](compose.go) and HTTP checks in
[monitor.go](monitor.go).

## Feedback

[Share your result in Discussions](https://github.com/swapnesia/deployguard/discussions).
Did the service recover to HTTP 201? If the drill stopped, which step failed?

Trying this on a VPS? [Share a field report](https://github.com/swapnesia/deployguard/issues/new?template=field-report.md)
after a dry run or staging deployment. Include what you expected, what occurred
and the smallest change that would make the tool useful for your next release.
Remove internal hostnames, credentials and customer data.

[MIT license](LICENSE)
