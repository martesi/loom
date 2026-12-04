"""Run a warmed, repeatable pan path and report callback-entry gaps."""

import json
import os
import pathlib
import re
import struct
import subprocess
import sys
import time

directory = pathlib.Path(sys.argv[1])
log = directory / "app.log"
path_start = (700, 400)
path_end = (732, 416)
step_count = 16
step_delay_seconds = 0.02


def command(*args):
    return subprocess.run(args, check=True, text=True, capture_output=True, timeout=3).stdout.strip()


def wait_for(description, predicate):
    deadline = time.monotonic() + 12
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


def run_drag(start, end):
    print(f"DRAG {start} -> {end}", flush=True)
    previous = len(records("MYGO_PAN_METRICS "))
    # --sync waits forever when the pointer already sits at this coordinate.
    command("xdotool", "mousemove", "--window", window, str(start[0]), str(start[1]))
    time.sleep(0.08)
    command("xdotool", "mousedown", "2")
    for step in range(1, step_count + 1):
        x = round(start[0] + (end[0] - start[0]) * step / step_count)
        y = round(start[1] + (end[1] - start[1]) * step / step_count)
        command("xdotool", "mousemove", "--sync", "--window", window, str(x), str(y))
        time.sleep(step_delay_seconds)
    command("xdotool", "mouseup", "2")
    raw = wait_for(
        "pan measurement",
        lambda: records("MYGO_PAN_METRICS ")[previous]
        if len(records("MYGO_PAN_METRICS ")) > previous
        else None,
    )
    return json.loads(raw)


def assert_valid(measured, label):
    if not measured["valid"]:
        raise AssertionError(f"{label} has invalid callback samples: {measured}")
    if measured["draw_callbacks"] < 2 or measured["callback_gap_samples"] < 3:
        raise AssertionError(f"{label} has too few draw callback samples: {measured}")
    if measured["callback_gap_p95_ms"] is None or measured["callback_gap_max_ms"] is None:
        raise AssertionError(f"{label} lacks callback-gap statistics: {measured}")
    if measured["sample_source"] != "mygo_painter_draw_callback_entry_not_presented_frames":
        raise AssertionError(f"{label} has unexpected sample source: {measured}")


def assert_displacement(measured, dx, dy, label):
    assert_valid(measured, label)
    if abs(measured["requested_dx_px"] - dx) > 0.5 or abs(measured["requested_dy_px"] - dy) > 0.5:
        raise AssertionError(f"{label} requested pointer displacement mismatch: {measured}")
    if measured["observed_camera_dx_px"] != dx or measured["observed_camera_dy_px"] != dy:
        raise AssertionError(f"{label} observed camera displacement mismatch: {measured}")


def camera_matches(actual, expected):
    return actual == expected


if camera_matches(36.0001, 36.0):
    raise AssertionError("camera comparison must reject sub-pixel drift")


def camera_bits(line):
    match = re.search(r"camera_bits=\(([0-9a-f]{8}),([0-9a-f]{8}),([0-9a-f]{8})\)", line)
    if not match:
        raise AssertionError(f"missing exact camera bits: {line}")
    return tuple(int(value, 16) for value in match.groups())


def float32_from_bits(bits):
    return struct.unpack("!f", struct.pack("!I", int(bits, 16)))[0]


def float32(value):
    return struct.unpack("!f", struct.pack("!f", value))[0]


def camera_bit(value):
    return f"{struct.unpack('!I', struct.pack('!f', value))[0]:08x}"


if camera_bit(float32(36.0001)) == camera_bit(36.0):
    raise AssertionError("camera bit comparison must reject sub-pixel float32 drift")


def assert_camera(actual, expected, label):
    if not camera_matches(actual, expected):
        raise AssertionError(f"{label} camera mismatch: got {actual!r}, want {expected!r}")


def assert_camera_bits(actual, expected, label):
    actual = tuple(actual)
    expected = tuple(expected)
    if actual != expected:
        raise AssertionError(f"{label} camera bits mismatch: got {actual!r}, want {expected!r}")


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
backend_line = wait_for(
    "reported native backend",
    lambda: next((line for line in log.read_text().splitlines() if "renderer accelerated=" in line), None),
)
ready = wait_for(
    "warm-up readiness",
    lambda: next((line for line in log.read_text().splitlines() if "MYGO_COMPARISON_READY " in line), None),
)
print(snapshot, flush=True)
print(backend_line, flush=True)
print(ready, flush=True)
command("xdotool", "windowfocus", "--sync", window)

initial_bits = camera_bits(snapshot)
if "viewport=1707x924" not in snapshot or initial_bits[2] != camera_bit(0.05):
    raise AssertionError(f"unexpected comparison viewport/camera: {snapshot}")
initial_camera = tuple(float32_from_bits(value) for value in initial_bits[:2])
assert_camera_bits(camera_bits(ready), initial_bits, "initial draw callback")

# Warm the draw path, then reverse the warm-up gesture before collecting runs.
warmup = run_drag(path_start, path_end)
assert_displacement(warmup, 32, 16, "warm-up forward")
assert_camera_bits(warmup["start_camera_bits"], initial_bits, "warm-up forward start")
warmup_return = run_drag(path_end, path_start)
assert_displacement(warmup_return, -32, -16, "warm-up restore")
restored_camera = (float32(initial_camera[0] + 32), float32(initial_camera[1] + 16))
restored_bits = (camera_bit(restored_camera[0]), camera_bit(restored_camera[1]), initial_bits[2])
assert_camera((warmup["start_camera_x"], warmup["start_camera_y"]), initial_camera, "warm-up start")
assert_camera((warmup_return["start_camera_x"], warmup_return["start_camera_y"]), restored_camera, "warm-up restore start")
assert_camera_bits(warmup["end_camera_bits"], restored_bits, "warm-up forward end")
assert_camera_bits(warmup_return["start_camera_bits"], restored_bits, "warm-up restore start")
assert_camera_bits(warmup_return["end_camera_bits"], initial_bits, "warm-up inverse end")
print(f"PASS warm-up inverse restored initial camera bits: {initial_bits}", flush=True)

measurements = []
restores = []
for index in range(5):
    measured = run_drag(path_start, path_end)
    assert_displacement(measured, 32, 16, f"warm run {index + 1}")
    assert_camera((measured["start_camera_x"], measured["start_camera_y"]), initial_camera, f"warm run {index + 1} start")
    assert_camera_bits(measured["start_camera_bits"], initial_bits, f"warm run {index + 1} start")
    assert_camera_bits(measured["end_camera_bits"], restored_bits, f"warm run {index + 1} end")
    measurements.append(measured)
    print(f"PASS same-camera warm pan {index + 1}: {json.dumps(measured, sort_keys=True)}", flush=True)

    restored = run_drag(path_end, path_start)
    assert_displacement(restored, -32, -16, f"warm run {index + 1} restore")
    assert_camera((restored["start_camera_x"], restored["start_camera_y"]), restored_camera, f"warm run {index + 1} restore start")
    assert_camera_bits(restored["start_camera_bits"], restored_bits, f"warm run {index + 1} restore start")
    assert_camera_bits(restored["end_camera_bits"], initial_bits, f"warm run {index + 1} inverse end")
    restores.append(restored)
    print(f"PASS warm run {index + 1} inverse restored initial camera bits: {initial_bits}", flush=True)

if not backend_line or "renderer accelerated=" not in backend_line:
    raise AssertionError("missing backend diagnostic")

result = {
    "phase": "warm_after_initial_draw_callback_readiness_and_1_reversed_warmup",
    "measurement_source": "mygo_painter_draw_callback_entry_not_presented_frames",
    "pointer_path_px": {"start": path_start, "end": path_end, "steps": step_count, "step_delay_ms": step_delay_seconds * 1000},
    "warmup": {"forward": warmup, "restore": warmup_return},
    "samples": measurements,
    "restores": restores,
}
with (directory / "pan-metrics.json").open("w", encoding="utf-8") as output:
    json.dump(result, output, indent=2)
    output.write("\n")

if os.environ.get("MYGO_CAPTURE_SCREENSHOT") == "1":
    print("WARNING: screenshot capture may include board pixels; use sanitized inputs only and keep the file local.", flush=True)
    screenshot = directory / "mygo-reference.png"
    command("import", "-window", window, str(screenshot))
    screenshot.chmod(0o600)
    print(f"PASS opt-in snapshot screenshot: {screenshot}", flush=True)
else:
    print("Screenshot capture disabled (set MYGO_CAPTURE_SCREENSHOT=1 only for sanitized input).", flush=True)
