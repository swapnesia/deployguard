import json
import os
import subprocess
import time
from pathlib import Path
from urllib.request import urlopen

here = Path(__file__).resolve().parent


def run(*args):
    subprocess.run(args, cwd=here, check=True)


binary = here.parent / ("deployguard.exe" if os.name == "nt" else "deployguard")
run("go", "build", "-o", str(binary), "..")
for tag, status in [("stable", "200"), ("broken", "503")]:
    run("docker", "build", "--build-arg", f"STATUS={status}", "-t", f"deployguard-demo:{tag}", ".")

try:
    run("docker", "compose", "up", "-d", "--wait", "--wait-timeout", "60")
    time.sleep(12)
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
        if response.status != 200:
            raise SystemExit("orders did not recover")
    print("Verified three failing samples, rollback and HTTP 200 on /orders.")
finally:
    run("docker", "compose", "down", "-v")
