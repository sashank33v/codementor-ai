"""Restricted gVisor execution worker policy."""

import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parent
LOCK = json.loads((ROOT / "images.lock.json").read_text())

LANGUAGES = {"python", "go", "javascript"}

MAX_SOURCE_BYTES = 65536
MAX_STDIN_BYTES = 16384
MAX_OUTPUT_BYTES = 16384
MAX_CONCURRENT_JOBS = 2

COMMANDS = {
    ("python", "run"): [
        "python", "-B", "/work/main.py"
    ],
    ("javascript", "run"): [
        "node", "/work/main.js"
    ],
    ("go", "compile"): [
        "go", "build", "-o",
        "/work/main", "/work/main.go"
    ],
    ("go", "run"): [
        "/work/main"
    ],
}


def validate_request(language, source, stdin,
                     timeout_ms, memory_mb):

    if type(language) is not str or language not in LANGUAGES:
        raise ValueError("unsupported language")

    if (
        not isinstance(source, str)
        or not source.strip()
        or "\x00" in source
        or len(source.encode()) > MAX_SOURCE_BYTES
    ):
        raise ValueError("invalid source code")

    if (
        not isinstance(stdin, str)
        or "\x00" in stdin
        or len(stdin.encode()) > MAX_STDIN_BYTES
    ):
        raise ValueError("invalid stdin")

    if type(timeout_ms) is not int or not 100 <= timeout_ms <= 5000:
        raise ValueError("invalid timeout")

    if type(memory_mb) is not int or not 16 <= memory_mb <= 256:
        raise ValueError("invalid memory")


def build_container_args(language, phase, job_id, memory_mb):

    if type(language) is not str or language not in LANGUAGES:
        raise ValueError("unsupported language")

    if type(phase) is not str or (language, phase) not in COMMANDS:
        raise ValueError("unsupported execution phase")

    if not isinstance(job_id, str) or not re.fullmatch(
        r"[a-f0-9]{32}", job_id
    ):
        raise ValueError("invalid job ID")

    if type(memory_mb) is not int or not 16 <= memory_mb <= 256:
        raise ValueError("invalid memory")

    image = LOCK["images"][language]["image"]

    if not re.fullmatch(
        r"[a-z0-9/._-]+@sha256:[a-f0-9]{64}", image
    ):
        raise ValueError("image must be digest pinned")

    memory = 512 if phase == "compile" else memory_mb
    command = COMMANDS[(language, phase)]

    args = [
        "docker", "create",

        "--name", f"codementor-job-{job_id}-{phase}",
        "--label", "codementor.executor=v2",

        "--runtime=runsc",
        "--platform=linux/amd64",
        "--pull=never",

        "--network=none",
        "--user=65532:65532",
        "--cap-drop=ALL",
        "--security-opt=no-new-privileges=true",

        "--read-only",
        "--init",
        "--interactive",

        "--memory", f"{memory}m",
        "--memory-swap", f"{memory}m",
        "--cpus=1.0",
        "--pids-limit=64",

        "--ulimit", "nofile=256:256",
        "--ulimit", "core=0:0",

        "--tmpfs",
        "/work:rw,exec,nosuid,nodev,size=128m,mode=1777",

        "--tmpfs",
        "/tmp:rw,noexec,nosuid,nodev,size=32m,mode=1777",

        "--workdir=/work",
        "--log-driver=none",

        "--env", "HOME=/work",
        "--env", "GOMAXPROCS=2",
        "--env", "GOCACHE=/work/.cache",
        "--env", "GOPATH=/work/go",
        "--env", "GOPROXY=off",
        "--env", "GOSUMDB=off",
        "--env", "GOTOOLCHAIN=local",
        "--env", "CGO_ENABLED=0",

        "--entrypoint", command[0],

        image,
        *command[1:],
    ]

    return args
