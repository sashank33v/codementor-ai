"""VM-local gVisor execution POC. Never expose this module directly to users."""
import json
import os
import re
import selectors
import subprocess
import threading
import time
import uuid
from dataclasses import dataclass

from worker import (LOCK, MAX_OUTPUT_BYTES, build_container_args, validate_request)

DOCKER = ['/usr/bin/docker', '--host=unix:///var/run/docker.sock']
ENV = {'PATH': '/usr/sbin:/usr/bin:/sbin:/bin', 'HOME': '/root', 'LANG': 'C.UTF-8'}
MAX_BINARY = 16 * 1024 * 1024
# Trusted operator configuration only, never taken from a user execution request.
GO_CACHE_IMAGE_ID = os.environ.get('CODEMENTOR_V2_GO_CACHE_IMAGE_ID', '')
if GO_CACHE_IMAGE_ID and not re.fullmatch(r'sha256:[0-9a-f]{64}', GO_CACHE_IMAGE_ID):
    raise RuntimeError('Invalid configured Go cache image ID')
# Private operator pins: both minimal runtime candidates must be configured together.
RUNTIME_IMAGE_IDS = {lang: os.environ.get('CODEMENTOR_V2_'+lang.upper()+'_IMAGE_ID', '')
                     for lang in ('python', 'javascript')}
if any(RUNTIME_IMAGE_IDS.values()) and not all(re.fullmatch(r'sha256:[0-9a-f]{64}', pin)
                                              for pin in RUNTIME_IMAGE_IDS.values()):
    raise RuntimeError('Both minimal runtime image IDs must be valid')
# Only trusted fixed scripts, never concatenate source or stdin into a shell command.
RECEIVE = '''set -eu
umask 077
IFS= read -r n
case "$n" in ''|*[!0-9]*) exit 125;; esac
head -c "$n" > "$1"
[ "$(wc -c < "$1")" -eq "$n" ] || exit 125
cat > /work/input
'''
# BusyBox head may consume bytes after the requested binary length on a pipe.
# Use the receiver verified against the Alpine candidate. Other images are unchanged.
GO_RECEIVE = RECEIVE.replace('head -c "$n" > "$1"', """blocks=$((n / 65536))
remain=$((n % 65536))
{
    if [ "$blocks" -gt 0 ]; then
        dd bs=65536 count="$blocks" iflag=fullblock 2>/dev/null
    fi
    if [ "$remain" -gt 0 ]; then
        dd bs="$remain" count=1 iflag=fullblock 2>/dev/null
    fi
} > "$1"
""".rstrip())
SCRIPTS = {
    ('python', 'run'): RECEIVE + 'exec python -B /work/main.py < /work/input\n',
    ('javascript', 'run'): RECEIVE + 'exec node /work/main.js < /work/input\n',
    ('go', 'compile'): RECEIVE + 'go build -p=2 -o /work/main /work/main.go >&2\nexec cat /work/main\n',
    ('go', 'run'): RECEIVE + 'chmod 700 /work/main\nexec /work/main < /work/input\n',
}
PATHS = {('python', 'run'): '/work/main.py', ('javascript', 'run'): '/work/main.js',
         ('go', 'compile'): '/work/main.go', ('go', 'run'): '/work/main'}

class EngineUnavailable(RuntimeError):
    pass

@dataclass
class Capture:
    stdout: bytes
    stderr: bytes
    reason: str | None
    returncode: int | None


def frame(source: bytes, stdin: bytes) -> bytes:
    return str(len(source)).encode('ascii') + b'\n' + source + stdin


def args_for(language, phase, job_id, memory_mb):
    args = build_container_args(language, phase, job_id, memory_mb)
    # Replace only the fixed policy's command tail. The sandbox receives bytes via stdin.
    i = args.index('--entrypoint')
    image = args[i + 2]
    prefix = args[:i]
    if phase == 'compile':
        work = prefix.index('/work:rw,exec,nosuid,nodev,size=128m,mode=1777')
        prefix[work] = '/work:rw,exec,nosuid,nodev,size=256m,mode=1777'
        tmp = prefix.index('/tmp:rw,noexec,nosuid,nodev,size=32m,mode=1777')
        prefix[tmp] = '/tmp:rw,noexec,nosuid,nodev,size=256m,mode=1777'

    # CPU rate is limited to one core; a separate cumulative CPU budget has not been validated.
    script = SCRIPTS[(language, phase)]
    if RUNTIME_IMAGE_IDS.get(language):
        image = RUNTIME_IMAGE_IDS[language]
        script = script.replace(RECEIVE, GO_RECEIVE, 1)
    if language == 'go' and GO_CACHE_IMAGE_ID:
        image = GO_CACHE_IMAGE_ID
        script = script.replace(RECEIVE, GO_RECEIVE, 1)
        if phase == 'compile':
            # Copy trusted image contents into this job's fresh tmpfs. No shared writable cache.
            script = 'set -eu\ncp -R /opt/codementor-cache /work/.cache\n' + script
    return prefix + ['--entrypoint', '/bin/sh', image, '-c', script,
                     'codementor', PATHS[(language, phase)]]


def capture_bounded(command, data, deadline, stdout_limit, stderr_limit, env=None):
    """Drain both pipes while writing input. Stop retaining output at the caps."""
    p = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                         stderr=subprocess.PIPE, env=env, start_new_session=True)
    out, err = bytearray(), bytearray()
    reason = None
    offset = 0
    with selectors.DefaultSelector() as sel:
        try:
            for stream, event, key in [(p.stdin, selectors.EVENT_WRITE, 'in'),
                                        (p.stdout, selectors.EVENT_READ, 'out'),
                                        (p.stderr, selectors.EVENT_READ, 'err')]:
                os.set_blocking(stream.fileno(), False)
                sel.register(stream, event, key)
            while sel.get_map():
                left = deadline - time.monotonic()
                if left <= 0:
                    reason = 'TO'; break
                for key, _ in sel.select(min(left, .1)):
                    stream = key.fileobj
                    if key.data == 'in':
                        try:
                            if offset < len(data):
                                offset += os.write(stream.fileno(), data[offset:offset+65536])
                        except BlockingIOError:
                            continue
                        except BrokenPipeError:
                            offset = len(data)
                        if offset == len(data):
                            sel.unregister(stream); stream.close()
                    else:
                        try:
                            block = os.read(stream.fileno(), 65536)
                        except BlockingIOError:
                            continue
                        if not block:
                            sel.unregister(stream); stream.close(); continue
                        buf, limit = (out, stdout_limit) if key.data == 'out' else (err, stderr_limit)
                        room = limit - len(buf)
                        buf.extend(block[:room])
                        if len(block) > room:
                            reason = 'OL'; break
                if reason:
                    break
            if not reason:
                try:
                    p.wait(timeout=max(.001, deadline - time.monotonic()))
                except subprocess.TimeoutExpired:
                    reason = 'TO'
        finally:
            # Killing the CLI is NOT sufficient to kill a container; caller must remove it.
            if p.poll() is None:
                p.kill()
            p.wait(timeout=3)
            for stream in (p.stdin, p.stdout, p.stderr):
                stream.close()
    return Capture(bytes(out), bytes(err), reason, p.returncode)


def safe_text(data):
    # Replacement characters may expand invalid UTF-8; cap the final encoded string too.
    return data.decode('utf-8', 'replace').encode('utf-8')[:MAX_OUTPUT_BYTES].decode('utf-8', 'ignore')


def stage(status, stdout=b'', stderr=b'', code=None, elapsed=None):
    return {'status': status, 'stdout': safe_text(stdout), 'stderr': safe_text(stderr),
            'code': code, 'signal': None, 'wall_time': elapsed, 'memory': None}


class Worker:
    def __init__(self):
        self.slots = threading.BoundedSemaphore(2)
        self.broken = threading.Event()

    def docker(self, *args, timeout=5):
        try:
            return subprocess.run(DOCKER + list(args), check=True, capture_output=True,
                                  env=ENV, timeout=timeout).stdout
        except (OSError, subprocess.SubprocessError) as exc:
            raise EngineUnavailable('docker control operation failed') from exc

    def ready(self):
        if self.broken.is_set():
            raise EngineUnavailable('worker quarantined after cleanup failure')
        runtime = json.loads(self.docker('info', '--format', '{{json .Runtimes}}'))
        if 'runsc' not in runtime:
            raise EngineUnavailable('runsc unavailable')
        for language, cfg in LOCK['images'].items():
            pin = GO_CACHE_IMAGE_ID if language == 'go' else RUNTIME_IMAGE_IDS.get(language, '')
            image = pin or cfg['image']
            platform = self.docker('image', 'inspect', '--format', '{{.Os}}/{{.Architecture}}', image).decode().strip()
            if platform != LOCK['platform']:
                raise EngineUnavailable('image platform mismatch')
            if pin:
                actual = self.docker('image', 'inspect', '--format', '{{.Id}}', image).decode().strip()
                if actual != pin:
                    raise EngineUnavailable('configured runtime image identity mismatch')

    def phase(self, language, phase, job, source, stdin, timeout_ms, memory_mb):
        if self.broken.is_set():
            raise EngineUnavailable('worker quarantined')
        name = f'codementor-job-{job}-{phase}'
        args = args_for(language, phase, job, memory_mb)
        container_id = None
        started = time.monotonic()
        try:
            # Create is bounded; on uncertain creation outcome quarantine, never fall back.
            try:
                container_id = self.docker(*args[1:], timeout=5).decode().strip()
                if len(container_id) != 64 or any(c not in '0123456789abcdef' for c in container_id):
                    raise EngineUnavailable('invalid container ID')
            except Exception:
                self.broken.set()
                raise
            result = capture_bounded(DOCKER + ['start', '-ai', container_id], frame(source, stdin),
                                     time.monotonic() + timeout_ms / 1000,
                                     MAX_BINARY if phase == 'compile' else MAX_OUTPUT_BYTES,
                                     MAX_OUTPUT_BYTES, ENV)
            elapsed = round((time.monotonic() - started) * 1000)
            if result.reason:
                return stage(result.reason, b'' if phase == 'compile' else result.stdout,
                             result.stderr, elapsed=elapsed), b''
            state = json.loads(self.docker('inspect', '--format', '{{json .State}}', container_id))
            if state.get('Status') != 'exited' or state.get('Error'):
                raise EngineUnavailable('container did not exit normally')
            code = state.get('ExitCode')
            if type(code) is not int:
                raise EngineUnavailable('missing exit code')
            status = 'ML' if state.get('OOMKilled') is True else ('OK' if code == 0 else 'RE')
            binary = result.stdout if phase == 'compile' and status == 'OK' else b''
            if phase == 'compile' and status == 'OK' and not binary.startswith(b'\x7fELF'):
                raise EngineUnavailable('compiler returned invalid artifact')
            return stage(status, b'' if phase == 'compile' else result.stdout,
                         result.stderr, code, elapsed), binary
        finally:
            # Use only the ID created by this call; never prune or delete other workloads.
            if container_id and len(container_id) == 64 and all(c in '0123456789abcdef' for c in container_id):
                try:
                    self.docker('rm', '-f', container_id, timeout=5)
                except Exception:
                    self.broken.set()
                    raise EngineUnavailable('job cleanup failed; worker quarantined')

    def execute(self, language, source, stdin, timeout_ms, memory_mb):
        validate_request(language, source, stdin, timeout_ms, memory_mb)
        if self.broken.is_set() or not self.slots.acquire(blocking=False):
            raise EngineUnavailable('worker unavailable or busy')
        try:
            job = uuid.uuid4().hex
            result = {'language': language, 'version': LOCK['images'][language]['version']}
            data = source.encode('utf-8')
            if language == 'go':
                result['compile'], data = self.phase(language, 'compile', job, data, b'', 30000, memory_mb)
                if result['compile']['status'] != 'OK':
                    return result
            result['run'], _ = self.phase(language, 'run', job, data, stdin.encode('utf-8'), timeout_ms, memory_mb)
            return result
        finally:
            self.slots.release()
