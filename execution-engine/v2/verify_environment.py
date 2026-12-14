import json
import subprocess
from pathlib import Path

VM = "codementor-executor-v2"
ROOT = Path(__file__).resolve().parent
LOCK = json.loads((ROOT / "images.lock.json").read_text())


def vm(*args):
    return subprocess.check_output(
        ["multipass", "exec", VM, "--", *args],
        stderr=subprocess.STDOUT,
        text=True,
        timeout=90,
    ).strip()


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def verify_docker():
    version = vm(
        "sudo", "docker", "version",
        "--format", "{{.Server.Version}}"
    )
    require(bool(version), "Docker unavailable")
    print(f"PASS: Docker {version}")


def verify_gvisor():
    version = vm("runsc", "--version").splitlines()[0]

    require(
        version == f"runsc version {LOCK['gvisor_version']}",
        "Unexpected gVisor version"
    )

    runtimes = json.loads(vm(
        "sudo", "docker", "info",
        "--format", "{{json .Runtimes}}"
    ))

    require(
        LOCK["sandbox_runtime"] == "runsc",
        "Unexpected locked sandbox runtime"
    )
    require("runsc" in runtimes, "runsc not registered")

    print(f"PASS: {version}")
    print("PASS: Docker runsc registration")


def verify_images():
    commands = {
        "python": ["python", "--version"],
        "go": ["go", "version"],
        "javascript": ["node", "--version"],
    }

    require(
        set(LOCK["images"]) == set(commands),
        "Unexpected language configuration"
    )

    for language, config in LOCK["images"].items():
        image = config["image"]
        version = config["version"]

        require("@sha256:" in image, "Unpinned image")

        platform = vm(
            "sudo", "docker", "image", "inspect",
            "--format", "{{.Os}}/{{.Architecture}}",
            image
        )

        require(
            platform == LOCK["platform"],
            f"Platform mismatch: {language}"
        )

        actual = vm(
            "sudo", "docker", "run", "--rm",
            "--runtime=runsc",
            "--network=none",
            "--pull=never",
            "--platform", LOCK["platform"],
            image,
            *commands[language]
        )

        expected = {
            "python": f"Python {version}",
            "go": f"go version go{version} linux/amd64",
            "javascript": f"v{version}",
        }[language]

        require(actual == expected, f"{language} version mismatch")

        print(f"PASS: {language} - {actual}")
        print(f"PASS: {language} locked image and platform")


def main():
    verify_docker()
    verify_gvisor()
    verify_images()

    print("\nALL ENVIRONMENT CHECKS PASSED")


if __name__ == "__main__":
    main()
