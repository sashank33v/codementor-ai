#!/usr/bin/env bash
set -euo pipefail

VM="codementor-executor-v2"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
LOCK="$ROOT/images.lock.json"

VERSION="$(python3 -c '
import json, sys
print(json.load(open(sys.argv[1]))["gvisor_version"])
' "$LOCK")"

echo "===== VERIFY TARGET VM ====="
multipass info "$VM"

echo "===== PROVISION EXECUTOR ====="

multipass exec "$VM" -- bash -s -- "$VERSION" <<'VM_SCRIPT'
set -euo pipefail

VERSION="$1"
PACKAGE_VERSION="${VERSION#release-}"

if ! command -v docker >/dev/null; then
    sudo apt-get update
    sudo apt-get install -y docker.io
fi

sudo systemctl enable --now docker

if ! command -v runsc >/dev/null; then
    sudo apt-get update
    sudo apt-get install -y ca-certificates curl gnupg

    curl -fsSL https://gvisor.dev/archive.key |
        sudo gpg --dearmor --yes \
        -o /usr/share/keyrings/gvisor-archive-keyring.gpg

    echo "deb [arch=$(dpkg --print-architecture) signed-by=/usr/share/keyrings/gvisor-archive-keyring.gpg] https://storage.googleapis.com/gvisor/releases release main" |
        sudo tee /etc/apt/sources.list.d/gvisor.list >/dev/null

    sudo apt-get update
    sudo apt-get install -y "runsc=$PACKAGE_VERSION"
fi

ACTUAL="$(runsc --version | sed -n '1p')"

if [[ "$ACTUAL" != "runsc version $VERSION" ]]; then
    echo "FAIL: Unexpected gVisor version: $ACTUAL"
    exit 1
fi

RUNTIMES="$(sudo docker info --format \
    '{{range $k, $v := .Runtimes}}{{println $k}}{{end}}')"

if ! grep -qx runsc <<< "$RUNTIMES"; then
    sudo runsc install
    sudo systemctl restart docker
fi

echo "PASS: Docker and gVisor configured"
runsc --version
VM_SCRIPT

echo "===== VERIFY LOCKED IMAGES ====="

IMAGES="$(python3 -c '
import json, sys
lock = json.load(open(sys.argv[1]))
for config in lock["images"].values():
    print(config["image"])
' "$LOCK")"

while IFS= read -r IMAGE; do
    if ! multipass exec "$VM" -- \
        sudo docker image inspect "$IMAGE" \
        >/dev/null 2>&1 </dev/null; then

        multipass exec "$VM" -- \
            sudo docker pull --platform linux/amd64 "$IMAGE" \
            </dev/null
    fi

    echo "PASS: $IMAGE"
done <<< "$IMAGES"

echo "EXECUTOR PROVISIONING COMPLETED"
