import json
import re
import subprocess
from pathlib import Path

VM = "codementor-executor"
BASE = "http://127.0.0.1:2000/api/v2"
LOCK = Path(__file__).resolve().parent / "runtimes.lock.json"

PACKAGES = {
    "python": ("python",),
    "go": ("go",),
    "javascript": ("node", "javascript"),
}


def api(path, method="GET", data=None, timeout=600):
    cmd = [
        "multipass", "exec", VM, "--",
        "curl", "--fail-with-body", "-sS",
        "--max-time", str(timeout),
        "-X", method,
        BASE + path,
    ]

    if data is not None:
        cmd.extend([
            "-H", "Content-Type: application/json",
            "-d", json.dumps(data),
        ])

    result = subprocess.run(
        cmd,
        check=False,
        stdout=subprocess.PIPE,
        text=True,
        timeout=timeout + 15,
    )

    if result.returncode != 0:
        raise RuntimeError(
            f"Piston request failed: {path}\n"
            f"Exit code: {result.returncode}\n"
            f"Response: {result.stdout}"
        )

    return json.loads(result.stdout)


def version_key(version):
    return tuple(map(int, version.split(".")))


print("Fetching available Piston packages...", flush=True)

catalog = api("/packages", timeout=180)
previous_lock = json.loads(LOCK.read_text()) if LOCK.exists() else {}
selected = {}

for language, names in PACKAGES.items():

    candidates = [
        p for p in catalog
        if p["language"] in names
        and re.fullmatch(
            r"\d+\.\d+\.\d+",
            p["language_version"],
        )
    ]

    if language in previous_lock:
        pinned = previous_lock[language]

        candidates = [
            p for p in candidates
            if p["language"] == pinned["package"]
            and p["language_version"] == pinned["version"]
        ]

    if not candidates:
        raise RuntimeError(
            f"No compatible package found for {language}"
        )

    package = max(
        candidates,
        key=lambda p: version_key(p["language_version"]),
    )

    name = package["language"]
    version = package["language_version"]

    print(f"\nSelected: {name} {version}", flush=True)

    if package["installed"]:
        print("Already installed", flush=True)
    else:
        print("Installing package...", flush=True)

        api("/packages", "POST", {
            "language": name,
            "version": version,
        })

    selected[language] = {
        "package": name,
        "version": version,
    }

    print(f"PASS: {language} package ready", flush=True)

runtimes = api("/runtimes", timeout=30)

for language, config in selected.items():

    matches = [
        runtime for runtime in runtimes
        if runtime["version"] == config["version"]
        and (
            runtime["language"] == language
            or runtime["language"] == config["package"]
            or language in runtime.get("aliases", [])
        )
    ]

    if not matches:
        raise RuntimeError(
            f"Installed runtime not available: {language}"
        )

    config["runtime"] = matches[0]["language"]

    print(
        f"PASS: {language} runtime {config['version']} verified",
        flush=True,
    )

LOCK.write_text(json.dumps(selected, indent=2) + "\n")

print("\nALL THREE RUNTIMES INSTALLED")
print("Runtime lock file saved:", LOCK)
