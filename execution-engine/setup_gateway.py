"""Install the VM gateway and explicitly enable local-development execution."""
import argparse
import base64
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import uuid
import urllib.request
import ssl
import time
from gateway import NoRedirect

ROOT = Path(__file__).resolve().parent.parent
VM = "codementor-executor"

def cmd(*args, capture=False):
    result = subprocess.run(args, check=True, text=True, stdout=subprocess.PIPE if capture else None)
    return result.stdout.strip() if capture else None

def guest(*args, capture=False):
    return cmd("multipass", "exec", VM, "--", *args, capture=capture)

GUEST_INSTALL = r'''
set -euo pipefail
VM_IP="$1" HOST_IP="$2" STAGE="$3"
getent group codementor-gateway >/dev/null || groupadd --system codementor-gateway
id codementor-gateway >/dev/null 2>&1 || useradd --system --gid codementor-gateway --no-create-home --shell /usr/sbin/nologin codementor-gateway
install -d -m 0755 /opt/codementor-gateway
install -d -o root -g codementor-gateway -m 0750 /etc/codementor-gateway
install -m 0644 "$STAGE/gateway.py" /opt/codementor-gateway/gateway.py
install -o root -g codementor-gateway -m 0640 "$STAGE/runtimes.lock.json" /etc/codementor-gateway/runtimes.lock.json
cd /etc/codementor-gateway
if [ ! -s token ]; then
    umask 077
    openssl rand -hex 32 > token
fi
if [ ! -s cert.pem ] || [ ! -s key.pem ] || ! openssl x509 -in cert.pem -checkip "$VM_IP" -noout >/dev/null || ! openssl x509 -in cert.pem -checkend 86400 -noout >/dev/null; then
    umask 077
    openssl req -x509 -newkey rsa:3072 -nodes -sha256 -days 90 \
        -subj '/CN=CodeMentor Execution Gateway' \
        -addext "subjectAltName=IP:$VM_IP" \
        -addext 'basicConstraints=critical,CA:TRUE' \
        -addext 'keyUsage=critical,digitalSignature,keyEncipherment,keyCertSign' \
        -addext 'extendedKeyUsage=serverAuth' \
        -keyout key.pem.new -out cert.pem.new 2>/dev/null
    mv key.pem.new key.pem; mv cert.pem.new cert.pem
fi
printf '{"bind_ip":"%s","allowed_ip":"%s"}\n' "$VM_IP" "$HOST_IP" > config.json
chown root:codementor-gateway token key.pem cert.pem config.json
chmod 0640 token key.pem cert.pem config.json
install -m 0644 "$STAGE/gateway.service" /etc/systemd/system/codementor-gateway.service
systemctl daemon-reload
systemctl enable codementor-gateway.service
systemctl restart codementor-gateway.service
systemctl is-active codementor-gateway.service
'''

def update_env(path, values):
    old = path.read_text()
    for key in values:
        pattern = rf"(?m)^{re.escape(key)}=.*$"
        if len(re.findall(pattern, old)) > 1:
            raise RuntimeError(f"duplicate {key} in {path.name}")
    for key, value in values.items():
        pattern = rf"(?m)^{re.escape(key)}=.*$"
        if re.search(pattern, old):
            old = re.sub(pattern, lambda _: key + "=" + value, old)
        else:
            old = old.rstrip("\n") + "\n" + key + "=" + value + "\n"
    fd, temporary = tempfile.mkstemp(dir=path.parent, prefix=".env.f3-")
    try:
        with os.fdopen(fd, "w") as f:
            f.write(old)
        os.chmod(temporary, 0o600)
        os.replace(temporary, path)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)

def main():
    p = argparse.ArgumentParser()
    p.add_argument("--enable-local", action="store_true", required=True, help="explicit opt-in: trusted local development only")
    p.parse_args()
    envs = [ROOT / "backend/.env", ROOT / "infrastructure/.env"]
    for path in envs:
        if not path.is_file() or path.is_symlink():
            raise SystemExit(f"missing or unsafe env file: {path}")
        cmd("git", "-C", str(ROOT), "check-ignore", "--quiet", str(path))
        for key in ("EXECUTION_DEV_ENABLED", "EXECUTION_GATEWAY_URL", "EXECUTION_GATEWAY_TOKEN", "EXECUTION_CA_B64"):
            if len(re.findall(rf"(?m)^{key}=.*$", path.read_text())) > 1:
                raise SystemExit(f"duplicate {key} in {path.name}")
    info = json.loads(cmd("multipass", "info", VM, "--format", "json", capture=True))
    vm = info["info"][VM]
    if vm["state"] != "Running" or not vm["ipv4"]:
        raise SystemExit("execution VM not running")
    vm_ip = str(ipaddress.IPv4Address(vm["ipv4"][0]))
    route = cmd("ip", "-4", "route", "get", vm_ip, capture=True)
    match = re.search(r"\bsrc ([0-9.]+)", route)
    if not match:
        raise SystemExit("could not determine host VM-route address")
    host_ip = str(ipaddress.IPv4Address(match.group(1)))
    state = guest("sudo", "docker", "inspect", "codementor-piston", "--format", "{{.State.Status}}", capture=True)
    if state != "running":
        raise SystemExit("Piston is not running")
    stage = "/home/ubuntu/.codementor-gateway-" + uuid.uuid4().hex
    guest("mkdir", "-m", "700", stage)
    try:
        for file in ("gateway.py", "gateway.service", "runtimes.lock.json"):
            cmd("multipass", "transfer", str(ROOT / "execution-engine" / file), f"{VM}:{stage}/{file}")
        guest("sudo", "bash", "-c", GUEST_INSTALL, "--", vm_ip, host_ip, stage)
    finally:
        guest("rm", "-rf", "--", stage)
    token = guest("sudo", "cat", "/etc/codementor-gateway/token", capture=True)
    cert = guest("sudo", "cat", "/etc/codementor-gateway/cert.pem", capture=True) + "\n"
    if not re.fullmatch(r"[0-9a-f]{64}", token):
        raise SystemExit("invalid gateway token")
    url = f"https://{vm_ip}:24443"
    context = ssl.create_default_context(cadata=cert)
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPSHandler(context=context), NoRedirect())
    req = urllib.request.Request(url + "/health", headers={"Authorization": "Bearer " + token})
    health = None
    for attempt in range(5):
        try:
            with opener.open(req, timeout=6) as res:
                health = json.load(res)
            break
        except (OSError, ValueError):
            if attempt == 4:
                raise SystemExit("gateway TLS/health unavailable; check VM service and host route")
            time.sleep(1)
    if health != {"service":"codementor-execution", "status":"ready"}:
        raise SystemExit("gateway readiness check failed")
    values = {"EXECUTION_DEV_ENABLED":"true", "EXECUTION_GATEWAY_URL":url,
              "EXECUTION_GATEWAY_TOKEN":token, "EXECUTION_CA_B64":base64.b64encode(cert.encode()).decode()}
    for path in envs:
        update_env(path, values)
    print("PASS: Gateway TLS, host-IP allowlist and runtime health")
    print("PASS: Local execution settings added; original unrelated env values preserved")
    print("Trusted local development only; do not expose backend publicly.")

if __name__ == "__main__":
    main()
