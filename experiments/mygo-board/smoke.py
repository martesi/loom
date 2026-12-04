"""Drive the experiment on the owned Xvfb display and assert traced state."""

import json
import os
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


def states():
    if not log.exists():
        return []
    result = []
    for line in log.read_text().splitlines():
        if " input {" in line:
            result.append(json.loads(line.split(" input ", 1)[1]))
    return result


def action(description, args, predicate):
    start = len(states())
    command("xdotool", *args)
    state = wait_for(description, lambda: next((s for s in states()[start:] if predicate(s)), None))
    print(f"PASS {description}", flush=True)
    return state


def find_window():
    found = subprocess.run(["xdotool", "search", "--onlyvisible", "--name", "Loom native canvas experiment"], text=True, capture_output=True)
    return found.stdout.splitlines()[0] if found.returncode == 0 and found.stdout else None


window = wait_for("native window", find_window)
wait_for("renderer", lambda: log.exists() and "renderer accelerated=" in log.read_text())
print(next(line for line in log.read_text().splitlines() if "renderer accelerated=" in line), flush=True)
command("xdotool", "windowfocus", "--sync", window)
action("marquee selects images 0 and 1", ["mousemove", "--window", window, "20", "25", "mousedown", "1", "mousemove", "--window", window, "270", "110", "mouseup", "1"], lambda s: s["Selected"] == [0, 1])
action("select image 0", ["mousemove", "--window", window, "65", "70", "click", "1"], lambda s: s["Selected"] == [0])
action("shift select image 1", ["keydown", "Shift_L", "mousemove", "--window", window, "190", "70", "click", "1", "keyup", "Shift_L"], lambda s: s["Selected"] == [0, 1])
action("create link 0→1", ["keydown", "Control_L", "mousemove", "--window", window, "65", "70", "mousedown", "1", "mousemove", "--window", window, "190", "70", "mouseup", "1", "keyup", "Control_L"], lambda s: len(s["Edges"]) == 459 and s["Edges"][-1] == {"From": 0, "To": 1})
state = action("select relationship", ["mousemove", "--window", window, "151", "73", "click", "1"], lambda s: s["SelectedEdge"] >= 0)
index = state["SelectedEdge"]
old = state["Edges"][index]
action("enter reverse mode", ["key", "r"], lambda s: s["Reverse"] and "Reverse:" in s["Message"])
state = action("reverse relationship by dragging target to source", ["mousemove", "--window", window, "190", "70", "mousedown", "1", "mousemove", "--window", window, "65", "70", "mouseup", "1"], lambda s: s["Edges"][index] == {"From": old["To"], "To": old["From"]} and not s["Reverse"])
state = action("select reversed relationship", ["mousemove", "--window", window, "151", "73", "click", "1"], lambda s: s["SelectedEdge"] >= 0)
index = state["SelectedEdge"]
state = action("delete exact relationship", ["key", "Delete"], lambda s: len(s["Edges"]) == len(state["Edges"]) - 1 and s["Edges"] == state["Edges"][:index] + state["Edges"][index + 1:])
camera = (state["X"], state["Y"], state["Zoom"])
state = action("view mode retains camera", ["key", "v"], lambda s: s["View"] and (s["X"], s["Y"], s["Zoom"]) == camera)
action("edit mode retains camera", ["key", "v"], lambda s: not s["View"] and (s["X"], s["Y"], s["Zoom"]) == camera)
state = action("middle drag pans", ["mousemove", "--window", window, "300", "300", "mousedown", "2", "mousemove", "--window", window, "340", "320", "mouseup", "2"], lambda s: s["X"] == camera[0] + 40 and s["Y"] == camera[1] + 20 and s["Zoom"] == camera[2])
camera = (state["X"], state["Y"], state["Zoom"])
state = action("right drag pans", ["mousemove", "--window", window, "300", "300", "mousedown", "3", "mousemove", "--window", window, "320", "310", "mouseup", "3"], lambda s: s["X"] == camera[0] + 20 and s["Y"] == camera[1] + 10 and s["Zoom"] == camera[2])
camera = (state["X"], state["Y"], state["Zoom"])
state = action("space-left drag pans", ["keydown", "space", "mousemove", "--window", window, "300", "300", "mousedown", "1", "mousemove", "--window", window, "320", "310", "mouseup", "1", "keyup", "space"], lambda s: s["X"] == camera[0] + 20 and s["Y"] == camera[1] + 10 and s["Zoom"] == camera[2])
camera = (state["X"], state["Y"], state["Zoom"])
state = action("wheel pans", ["mousemove", "--window", window, "300", "300", "click", "5"], lambda s: s["Y"] != camera[1] and s["Zoom"] == camera[2])
camera = (state["X"], state["Y"], state["Zoom"])
anchor = ((300 - camera[0]) / camera[2], (300 - camera[1]) / camera[2])
state = action("Ctrl-wheel zoom keeps anchor", ["keydown", "Control_L", "mousemove", "--window", window, "300", "300", "click", "4", "keyup", "Control_L"], lambda s: s["Zoom"] != camera[2] and abs((300 - s["X"]) / s["Zoom"] - anchor[0]) < .01 and abs((300 - s["Y"]) / s["Zoom"] - anchor[1]) < .01)
action("Shift+1 fits", ["key", "shift+1"], lambda s: s["Zoom"] != state["Zoom"])
action("Ctrl+0 resets zoom", ["key", "ctrl+0"], lambda s: s["Zoom"] == 1)
if os.environ.get("MYGO_CAPTURE_SCREENSHOT") == "1":
    print("WARNING: screenshot capture may include board pixels; use sanitized inputs only and keep the file local.", flush=True)
    screenshot = directory / "after.png"
    command("import", "-window", window, str(screenshot))
    screenshot.chmod(0o600)
else:
    print("Screenshot capture disabled (set MYGO_CAPTURE_SCREENSHOT=1 only for sanitized input).", flush=True)
