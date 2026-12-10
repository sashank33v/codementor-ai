"""Restricted VM-local Piston adapter. No package management or raw proxying."""
import argparse
import hmac
import json
import re
import socket
import ssl
import threading
import urllib.request
import urllib.error
from http.server import BaseHTTPRequestHandler, HTTPServer
from socketserver import ThreadingMixIn
from pathlib import Path

MAX_BODY = 512 * 1024
FILES = {"python": "main.py", "go": "main.go", "javascript": "main.js"}

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None

OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())

def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate field")
        result[key] = value
    return result

def decode(body):
    return json.loads(body, object_pairs_hook=unique_object,
                      parse_constant=lambda _: (_ for _ in ()).throw(ValueError("invalid number")))

def upstream(path, payload=None):
    if path not in ("/runtimes", "/execute"):
        raise ValueError("invalid upstream path")
    req = urllib.request.Request(
        "http://127.0.0.1:2000/api/v2" + path,
        data=None if payload is None else json.dumps(payload).encode(),
        headers={"Content-Type": "application/json", "Accept": "application/json"},
    )
    with OPENER.open(req, timeout=40 if payload is not None else 4) as response:
        raw = response.read(MAX_BODY + 1)
        if response.status != 200 or len(raw) > MAX_BODY:
            raise ValueError("invalid upstream response")
        return decode(raw)

def build_payload(data, runtimes):
    if not isinstance(data, dict) or set(data) != {"language", "source_code", "stdin", "timeout_ms", "memory_mb"}:
        raise ValueError("invalid request fields")
    lang, code, stdin = data["language"], data["source_code"], data["stdin"]
    timeout, memory = data["timeout_ms"], data["memory_mb"]
    if not isinstance(lang, str) or lang not in FILES or lang not in runtimes:
        raise ValueError("unsupported language")
    if not isinstance(code, str) or not code.strip() or len(code.encode()) > 65536 or "\x00" in code:
        raise ValueError("invalid source")
    if not isinstance(stdin, str) or len(stdin.encode()) > 16384 or "\x00" in stdin:
        raise ValueError("invalid stdin")
    if type(timeout) is not int or not 100 <= timeout <= 5000:
        raise ValueError("invalid timeout")
    if type(memory) is not int or not 16 <= memory <= 256:
        raise ValueError("invalid memory")
    r = runtimes[lang]
    return {"language": r["runtime"], "version": r["version"],
            "files": [{"name": FILES[lang], "content": code}], "stdin": stdin,
            "args": [], "run_timeout": timeout, "run_cpu_time": min(timeout, 2000),
            "run_memory_limit": memory * 1024 * 1024,
            "compile_timeout": 30000, "compile_cpu_time": 20000,
            "compile_memory_limit": 512 * 1024 * 1024}

class Gateway(ThreadingMixIn, HTTPServer):
    daemon_threads = True
    allow_reuse_address = True
    request_queue_size = 16
    def __init__(self, address, tls, token, allowed_ip, runtimes, call=upstream):
        self.tls, self.token, self.allowed_ip, self.runtimes, self.call = tls, token, allowed_ip, runtimes, call
        self.connections = threading.BoundedSemaphore(12)
        self.jobs = threading.BoundedSemaphore(2)
        super().__init__(address, Handler)
    def verify_request(self, request, client_address):
        return client_address[0] == self.allowed_ip
    def process_request(self, request, client_address):
        if not self.connections.acquire(blocking=False):
            self.shutdown_request(request)
            return
        try:
            super().process_request(request, client_address)
        except BaseException:
            self.connections.release()
            raise
    def process_request_thread(self, request, client_address):
        wrapped = request
        try:
            request.settimeout(5)
            if self.tls is not None:
                wrapped = self.tls.wrap_socket(request, server_side=True)
            super().process_request_thread(wrapped, client_address)
        except (OSError, ssl.SSLError):
            self.shutdown_request(wrapped)
        finally:
            self.connections.release()
    def handle_error(self, request, client_address):
        # Never log code, bearer tokens or upstream URLs.
        pass

class Handler(BaseHTTPRequestHandler):
    server_version = "CodeMentorGateway"
    sys_version = ""
    def log_message(self, *args):
        pass
    def send_json(self, status, data):
        body = json.dumps(data, ensure_ascii=True, separators=(",", ":")).encode()
        if len(body) > MAX_BODY:
            status, body = 502, b'{"error":"invalid engine response"}'
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Connection", "close")
        self.end_headers()
        self.wfile.write(body)
        self.close_connection = True
    def authorized(self):
        headers = self.headers.get_all("Authorization", [])
        valid = len(headers) == 1 and hmac.compare_digest(headers[0].encode(), ("Bearer " + self.server.token).encode())
        if not valid:
            self.send_json(401, {"error": "unauthorized"})
        return valid
    def do_GET(self):
        if not self.authorized():
            return
        if self.path != "/health":
            self.send_json(404, {"error": "not found"}); return
        try:
            rows = self.server.call("/runtimes")
            available = {(r["language"], r["version"]) for r in rows}
            if not all((r["runtime"], r["version"]) in available for r in self.server.runtimes.values()):
                raise ValueError("missing runtime")
        except Exception:
            self.send_json(503, {"error": "engine unavailable"}); return
        self.send_json(200, {"service": "codementor-execution", "status": "ready"})
    def do_POST(self):
        if not self.authorized():
            return
        if self.path != "/execute":
            self.send_json(404, {"error": "not found"}); return
        lengths = self.headers.get_all("Content-Length", [])
        if (self.headers.get_all("Transfer-Encoding") or len(lengths) != 1 or
                not re.fullmatch(r"[0-9]{1,7}", lengths[0]) or
                self.headers.get_content_type() != "application/json"):
            self.send_json(400, {"error": "invalid request"}); return
        length = int(lengths[0])
        if length < 1 or length > MAX_BODY:
            self.send_json(413, {"error": "request too large"}); return
        try:
            body = self.rfile.read(length)
            if len(body) != length:
                raise ValueError("incomplete request")
            payload = build_payload(decode(body), self.server.runtimes)
        except (ValueError, UnicodeError, OSError, RecursionError):
            self.send_json(400, {"error": "invalid execution request"}); return
        if not self.server.jobs.acquire(blocking=False):
            self.send_json(429, {"error": "engine busy"}); return
        try:
            try:
                result = self.server.call("/execute", payload)
                if not isinstance(result, dict):
                    raise ValueError("invalid engine result")
            except Exception:
                self.send_json(503, {"error": "engine unavailable"}); return
            self.send_json(200, result)
        finally:
            self.server.jobs.release()

if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("--config", default="/etc/codementor-gateway")
    args = p.parse_args()
    root = Path(args.config)
    config = json.loads((root / "config.json").read_text())
    token = (root / "token").read_text().strip()
    if not re.fullmatch(r"[0-9a-f]{64}", token):
        raise SystemExit("invalid token configuration")
    runtimes = json.loads((root / "runtimes.lock.json").read_text())
    if set(runtimes) != set(FILES):
        raise SystemExit("invalid runtime lock")
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx.minimum_version = ssl.TLSVersion.TLSv1_2
    ctx.load_cert_chain(root / "cert.pem", root / "key.pem")
    Gateway((config["bind_ip"], 24443), ctx, token, config["allowed_ip"], runtimes).serve_forever()
