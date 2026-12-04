"""Repeat a fixed pan path and report per-gesture paint/input measurements."""

import json
import pathlib
import subprocess
import sys
import time

directory = pathlib.Path(sys.argv[1])
log = directory / "app.log"


def command(*args):
    return subprocess.run(args, check=True, text=True, capture_output=True).stdout.strip()


def wait_for(description, predicate):
    deadline = time.monotonic() + 8
    while time.monotonic() < deadline:
        value = predicate()
        if value:
            return value
        time.sleep(0.05)
    raise AssertionError(f"Timed out waiting for {description}; log: {log}")


def records(prefix):
    if not log.exists():
        return []
    return [line.split(prefix, 1)[1] for line in log.read_text().splitlines() if prefix in line]


window = wait_for(
    "native reference window",
    lambda: next(
        iter(
            subprocess.run(
                ["xdotool", "search", "--onlyvisible", "--name", "Loom native canvas experiment"],
                text=True,
                capture_output=True,
            ).stdout.splitlines()
        ),
        None,
    ),
)
snapshot = wait_for("loaded staged snapshot", lambda: next(iter(records("MYGO_SNAPSHOT ")), None))
backend = wait_for("reported native backend", lambda: "renderer accelerated=" in log.read_text())
print(snapshot, flush=True)
print(next(line for line in log.read_text().splitlines() if "renderer accelerated=" in line), flush=True)
command("xdotool", "windowfocus", "--sync", window)

measurements = []
for index in range(5):
    previous = len(records("MYGO_PAN_METRICS "))
    command("xdotool", "mousemove", "--sync", "--window", window, "700", "400")
    time.sleep(0.12)
    command("xdotool", "mousedown", "2")
    time.sleep(0.12)
    for step in range(1, 5):
        command(
            "xdotool",
            "mousemove",
            "--sync",
            "--window",
            window,
            str(700 + step * 8),
            str(400 + step * 4),
        )
        time.sleep(0.06)
    command("xdotool", "mouseup", "2")
    raw = wait_for(
        f"pan measurement {index + 1}",
        lambda: records("MYGO_PAN_METRICS ")[previous]
        if len(records("MYGO_PAN_METRICS ")) > previous
        else None,
    )
    measured = json.loads(raw)
    if abs(measured["requested_dx_px"] - 32) > 0.5 or abs(measured["requested_dy_px"] - 16) > 0.5:
        raise AssertionError(f"unexpected requested path displacement: {measured}")
    if abs(measured["observed_camera_dx_px"] - 32) > 0.5 or abs(measured["observed_camera_dy_px"] - 16) > 0.5:
        raise AssertionError(f"camera did not apply expected drag displacement: {measured}")
    measurements.append(measured)
    print(f"PASS repeated native pan {index + 1}: {json.dumps(measured, sort_keys=True)}", flush=True)

if not backend:
    raise AssertionError("missing backend diagnostic")
viewport = wait_for(
    "fixed viewport diagnostic",
    lambda: next(iter(records("MYGO_SNAPSHOT ")), None),
)
if "viewport=1707x924" not in viewport:
    raise AssertionError(f"native canvas viewport differs from schema: {viewport}")

with (directory / "pan-metrics.json").open("w", encoding="utf-8") as output:
    json.dump(measurements, output, indent=2)
    output.write("\n")
command("import", "-window", window, str(directory / "mygo-reference.png"))
print(f"PASS snapshot reference screenshot: {directory / 'mygo-reference.png'}", flush=True)
