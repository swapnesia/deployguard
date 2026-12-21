import json
import os
import subprocess
import uuid
import time
from pathlib import Path
from urllib.request import urlopen

here = Path(__file__).resolve().parent
os.environ["COMPOSE_PROJECT_NAME"] = "deployguard-demo-" + uuid.uuid4().hex[:10]


def run(*args):
    subprocess.run(args, cwd=here, check=True)


binary = here.parent / ("deployguard.exe" if os.name == "nt" else "deployguard")
run("go", "build", "-o", str(binary), "..")
for tag, status in [("stable", "200"), ("candidate", "201"), ("broken", "503")]:
    run("docker", "build", "--build-arg", f"STATUS={status}", "-t", f"deployguard-demo:{tag}", ".")

try:
    run("docker", "compose", "up", "-d", "--wait", "--wait-timeout", "60")
    time.sleep(12)
    original = subprocess.check_output(["docker", "compose", "ps", "-q", "api"], cwd=here)
    for mode, expected in [(["--dry-run"], "ready"), ([], "accepted")]:
        output = subprocess.check_output(
            [str(binary), "deploy", "--image", "deployguard-demo:candidate", *mode], cwd=here
        )
        if json.loads(output)["status"] != expected:
            raise SystemExit(output)
        if mode and original != subprocess.check_output(["docker", "compose", "ps", "-q", "api"], cwd=here):
            raise SystemExit("dry run replaced the running container")
    with (here / "report.json").open("w") as output:
        result = subprocess.run(
            [str(binary), "deploy", "--image", "deployguard-demo:broken"],
            cwd=here, stdout=output, check=False,
        )
    report = json.loads((here / "report.json").read_text())
    if result.returncode != 1 or report["status"] != "rolled_back":
        raise SystemExit(report)
    failures = [s for s in report["samples"] if s["phase"] == "candidate"]
    if len(failures) != 3 or any(s["values"]["error_percent"] < 99 for s in failures):
        raise SystemExit(report)
    with urlopen("http://127.0.0.1:18080/orders", timeout=3) as response:
        if response.status != 201:
            raise SystemExit("orders did not recover")
    print("Verified dry run, acceptance, three failing samples and recovery to HTTP 201.")
finally:
    run("docker", "compose", "down", "-v")
