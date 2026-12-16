"""Sample an isolated macOS release bundle with synthetic provider CLIs."""

import ctypes
import http.client
import json
import socket
import subprocess
import sys
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from pathlib import Path

HERE = Path(__file__).resolve().parent


@contextmanager
def launch(args, **kwargs):
    with subprocess.Popen(args, **kwargs) as child:
        try:
            yield child
        finally:
            child.terminate()
            try:
                child.wait(timeout=3)
            except subprocess.TimeoutExpired:
                child.kill()


def request(port, method, endpoint):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=20)
    try:
        conn.request(method, "/v1/" + endpoint)
        response = conn.getresponse()
        if response.status != 200:
            raise RuntimeError(response.status)
        return json.load(response)
    finally:
        conn.close()


def wait_ready(child, start, ready):
    while child.poll() is None and time.monotonic() - start < 10:
        try:
            if ready():
                return round((time.monotonic() - start) * 1000, 2)
        except ConnectionRefusedError:
            pass
        time.sleep(0.002)
    raise RuntimeError("launch failed or timed out")


def sample(lib, child):
    values = (ctypes.c_uint64 * 3)()
    if lib.sample(child.pid, values):
        raise RuntimeError("proc_pid_rusage failed")
    return tuple(values)


def idle(lib, child):
    start = time.monotonic()
    _, cpu, energy = sample(lib, child)
    time.sleep(10)
    memory, cpu_end, energy_end = sample(lib, child)
    seconds = time.monotonic() - start
    return {
        "idle_footprint_bytes": memory,
        "idle_cpu_percent": round((cpu_end - cpu) / seconds / 1e7, 4),
        "idle_energy_mJ": round((energy_end - energy) / 1e6, 4) if energy_end else None,
    }


def measure(lib, bin_dir, tmp):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    # Demo prevents the app from spawning a companion with the user's PATH.
    start = time.monotonic()
    with launch([bin_dir / "emerald-menubar", "--demo"]) as app:
        app_ms = wait_ready(app, start, lambda: lib.launched(app.pid))
        time.sleep(1)
        desktop = idle(lib, app)

    start = time.monotonic()
    with launch(
        [bin_dir / "emerald", "serve", "--addr", f"127.0.0.1:{port}"],
        env={"HOME": str(tmp), "PATH": str(tmp)},
        cwd=tmp,
    ) as server:
        ms = wait_ready(server, start, lambda: request(port, "GET", "health"))
        time.sleep(1)
        companion = idle(lib, server)
        peak = 0
        energy_start = sample(lib, server)[2]
        with ThreadPoolExecutor(max_workers=1) as pool:
            for _ in range(5):
                job = pool.submit(request, port, "POST", "refresh")
                while not job.done():
                    peak = max(peak, sample(lib, server)[0])
                    time.sleep(0.002)
                providers = job.result()["providers"]
                for key in ("codex", "claude", "antigravity"):
                    p = providers[key]
                    if (
                        p["source"] != "ok"
                        or (p["primary"] or {}).get("usedPercent") != 50
                    ):
                        raise RuntimeError(f"Invalid {key} fixture")
        energy_end = sample(lib, server)[2]
        companion["five_refreshes_mJ"] = (
            round((energy_end - energy_start) / 1e6, 4) if energy_end else None
        )
    return {
        "menu": {"launch_ms": app_ms, **desktop},
        "companion": {"health_ms": ms, **companion, "refresh_peak_bytes": peak},
    }


def main(bundle):
    binaries = bundle / "Contents/MacOS"
    if not (binaries / "emerald").is_file():
        raise SystemExit("Pass a built Emerald.app bundle")
    print(
        json.dumps(
            {
                "bundle_bytes": sum(
                    p.stat().st_size for p in bundle.rglob("*") if p.is_file()
                ),
                "companion_bytes": (binaries / "emerald").stat().st_size,
                "menu_bytes": (binaries / "emerald-menubar").stat().st_size,
            }
        ),
        flush=True,
    )
    with tempfile.TemporaryDirectory() as directory:
        tmp = Path(directory)
        for name in ("codex", "claude", "agy"):
            (tmp / name).symlink_to(HERE / "provider.py")
        dylib = tmp / "sample.dylib"
        subprocess.run(
            [
                "clang",
                "-dynamiclib",
                "-framework",
                "AppKit",
                HERE / "sample.m",
                "-o",
                dylib,
            ],
            check=True,
        )
        lib = ctypes.CDLL(str(dylib))
        for _ in range(3):
            print(json.dumps(measure(lib, binaries, tmp)), flush=True)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("Usage: run.py path/to/Emerald.app")
    main(Path(sys.argv[1]).resolve())
