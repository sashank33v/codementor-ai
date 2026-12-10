import json
import subprocess
import time
import uuid
from pathlib import Path
from concurrent.futures import ThreadPoolExecutor

ROOT = Path(__file__).resolve().parent
RUNTIMES = json.loads(
    (ROOT / "runtimes.lock.json").read_text()
)

VM = "codementor-executor"
URL = "http://127.0.0.1:2000/api/v2/execute"


def execute(language, code, **limits):
    runtime = RUNTIMES[language]

    extensions = {
        "python": "py",
        "go": "go",
        "javascript": "js",
    }

    payload = {
        "language": runtime["runtime"],
        "version": runtime["version"],
        "files": [{
            "name": "main." + extensions[language],
            "content": code,
        }],
    }

    payload.update(limits)

    result = subprocess.run([
        "multipass", "exec", VM, "--",
        "curl", "--fail-with-body", "-sS",
        "--max-time", "60",
        "-X", "POST", URL,
        "-H", "Content-Type: application/json",
        "-d", json.dumps(payload),
    ], capture_output=True, text=True, timeout=75)

    if result.returncode:
        raise RuntimeError(
            f"Execution API failed: {result.returncode}"
        )

    return json.loads(result.stdout)


def success(stage):
    return (
        stage.get("code") == 0
        and stage.get("signal") is None
        and stage.get("status") in (None, "OK")
    )


def normal():
    run = execute("python", "print(20 + 22)")["run"]
    assert success(run)
    assert run["stdout"].strip() == "42"


def timeout():
    start = time.monotonic()

    run = execute(
        "python",
        "import time; time.sleep(8); print('FINISHED')",
        run_timeout=1000,
    )["run"]

    assert not success(run)
    assert "FINISHED" not in run["stdout"]
    assert time.monotonic() - start < 8


def memory():
    baseline = execute(
        "python",
        "x = bytearray(16 * 1024 * 1024); print('OK')",
        run_memory_limit=134217728,
    )["run"]

    assert success(baseline)

    run = execute(
        "python",
        "x = bytearray(300 * 1024 * 1024); print('ALLOCATED')",
        run_memory_limit=134217728,
    )["run"]

    assert not success(run)
    assert "ALLOCATED" not in run["stdout"]


def output():
    run = execute(
        "python", "print('X' * 32768)"
    )["run"]

    assert len(run["stdout"].encode()) <= 16384


def network():
    config = subprocess.check_output([
        "multipass", "exec", VM, "--",
        "sudo", "docker", "inspect", "codementor-piston",
    ], text=True)

    container = json.loads(config)[0]

    assert "PISTON_DISABLE_NETWORKING=true" in (
        container["Config"]["Env"]
    ), "Networking restriction not configured"

    addresses = ["127.0.0.1"]

    for net in container["NetworkSettings"]["Networks"].values():
        if net.get("IPAddress"):
            addresses.append(net["IPAddress"])

    assert len(addresses) > 1, "Missing container network address"

    # Positive control: API reachable outside job sandbox.
    baseline = """
import socket
for address in ADDRESSES:
    with socket.create_connection((address, 2000), timeout=2):
        print("REACHABLE:", address)
""".replace("ADDRESSES", repr(addresses))

    subprocess.run([
        "multipass", "exec", VM, "--",
        "sudo", "docker", "exec", "codementor-piston",
        "python3", "-c", baseline,
    ], check=True, timeout=20)

    # Negative control: same destinations from inside job.
    code = """
import socket

for address in ADDRESSES:
    try:
        with socket.create_connection((address, 2000), timeout=1):
            print("CONNECTED:", address)
    except OSError as exc:
        print("BLOCKED:", address, type(exc).__name__)
""".replace("ADDRESSES", repr(addresses))

    run = execute("python", code)["run"]

    print("Sandbox network result:", run["stdout"])

    assert success(run), run
    assert "CONNECTED:" not in run["stdout"], (
        "SECURITY FAILURE: Sandbox reached Piston API"
    )
    assert run["stdout"].count("BLOCKED:") == len(addresses)


def filesystem():
    marker = "test_" + uuid.uuid4().hex + ".txt"

    first = execute(
        "python",
        f"open({marker!r}, 'w').write('test'); print('CREATED')"
    )["run"]

    assert success(first)
    assert first["stdout"].strip() == "CREATED"

    second = execute(
        "python",
        f"import os; print(os.path.exists({marker!r}))"
    )["run"]

    assert success(second)
    assert second["stdout"].strip() == "False"


def runtime_error():
    run = execute(
        "python", "raise ValueError('Test error')"
    )["run"]

    assert not success(run)
    assert "ValueError" in run["stderr"]


def compilation_error():
    result = execute(
        "go", "package main\nfunc main() { var = }"
    )

    stage = result.get("compile")

    if stage is None or success(stage):
        stage = result["run"]

    assert not success(stage)
    assert "syntax error" in stage["stderr"].lower()


def concurrency():
    def job(number):
        run = execute(
            "python",
            f"import time; time.sleep(0.2); print({number})"
        )["run"]

        assert success(run)
        return run["stdout"].strip()

    with ThreadPoolExecutor(max_workers=2) as pool:
        assert list(pool.map(job, [111, 222])) == ["111", "222"]


def recovery():
    run = execute(
        "python", "print('ENGINE_HEALTHY')"
    )["run"]

    assert success(run)
    assert run["stdout"].strip() == "ENGINE_HEALTHY"


tests = [
    ("Normal execution", normal),
    ("Execution timeout", timeout),
    ("Memory restriction", memory),
    ("Output restriction", output),
    ("Network restriction", network),
    ("Filesystem isolation", filesystem),
    ("Runtime error handling", runtime_error),
    ("Compilation error handling", compilation_error),
    ("Concurrent execution", concurrency),
    ("Recovery after failures", recovery),
]

passed = 0

for name, test in tests:
    try:
        test()
        passed += 1
        print(f"PASS: {name}", flush=True)
    except Exception as exc:
        print(f"FAIL: {name}: {exc!r}", flush=True)

print(f"\nPASSED: {passed}/{len(tests)}")
print(f"FAILED: {len(tests) - passed}")

if passed != len(tests):
    raise SystemExit(1)

print("ALL SANDBOX SMOKE TESTS PASSED")
