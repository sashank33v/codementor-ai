#!/usr/bin/env python3
"""Local-only F13 release rehearsal. Never connects to development database or external AI/GitHub."""
import argparse
import concurrent.futures
import datetime as dt
import hashlib
import json
import math
import os
from pathlib import Path
import re
import secrets
import stat
import subprocess
import time
import urllib.error
import urllib.request
import uuid

ROOT = Path(__file__).resolve().parents[1]
PROJECT = 'codementor-f13-staging'
BASE = 'http://127.0.0.1:8186'
STATE = Path.home() / '.codementor-f13'
ENV = STATE / 'staging.env'


def require(condition, msg):
    if not condition:
        raise RuntimeError(msg)


def private_state():
    require(not STATE.is_symlink(), 'State directory must not be a symlink')
    STATE.mkdir(mode=0o700, exist_ok=True)
    require(STATE.is_dir() and STATE.stat().st_uid == os.getuid(), 'Unexpected state directory owner')
    STATE.chmod(0o700)
    if not ENV.exists():
        require(not ENV.is_symlink(), 'Unexpected credentials symlink')
        with os.fdopen(os.open(ENV, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600), 'w') as f:
            f.write(f'F13_DB_PASSWORD={secrets.token_hex(32)}\nF13_JWT_SECRET={secrets.token_hex(32)}\n')
    require(not ENV.is_symlink() and ENV.is_file() and ENV.stat().st_uid == os.getuid() and stat.S_IMODE(ENV.stat().st_mode) == 0o600, 'Staging credentials must be owned regular file mode 0600')
    lines = ENV.read_text().splitlines()
    require(len(lines) == 2 and all(re.fullmatch(k + r'=[0-9a-f]{64}', v) for k, v in zip(('F13_DB_PASSWORD', 'F13_JWT_SECRET'), lines)), 'Unexpected staging credential format; will not overwrite')
    require(lines[0].split('=')[1] != lines[1].split('=')[1], 'Independent secrets required')


def compose(*args, **kwargs):
    # Ignore Compose overrides and staging credentials exported from the shell.
    env = {k: v for k, v in os.environ.items() if not k.startswith(('COMPOSE_', 'F13_', 'DOCKER_HOST', 'DOCKER_CONTEXT', 'DOCKER_TLS', 'DOCKER_CERT_PATH'))}
    return subprocess.run(['docker', '--host', 'unix:///var/run/docker.sock', 'compose', '-p', PROJECT, '--env-file', str(ENV), '-f', str(ROOT / 'infrastructure/f13/compose.yaml'), *args], cwd=ROOT, env=env, check=True, **kwargs)


def validate_config():
    cfg = json.loads(compose('config', '--format', 'json', capture_output=True, text=True).stdout)
    require(cfg['name'] == PROJECT, 'Unexpected project name')
    svc = cfg['services']
    require(set(svc) == {'postgres', 'migrate', 'backend', 'ai-service', 'edge'}, 'Unexpected services')
    require(cfg['networks']['private']['internal'] is True, 'Private network must be internal')
    require(cfg['volumes']['staging_data']['name'] == PROJECT + '_staging_data' and not cfg['volumes']['staging_data'].get('external'), 'Unexpected database volume')
    for name, s in svc.items():
        if name != 'edge':
            require(not s.get('ports') and set(s['networks']) == {'private'}, 'Internal service exposed')
        require(not s.get('privileged') and not s.get('network_mode') and not s.get('devices'), 'Unsafe container configuration')
        require(not s.get('env_file'), 'Unexpected environment file')
        require(not any(v.get('type') == 'bind' for v in s.get('volumes', [])), 'Host bind mount forbidden')
    ports = svc['edge']['ports']
    require(len(ports) == 1 and ports[0]['host_ip'] == '127.0.0.1' and str(ports[0]['published']) == '8186' and ports[0]['target'] == 8080, 'Unexpected edge binding')
    b = svc['backend']['environment']; ai = svc['ai-service']['environment']
    require(b['EXECUTION_DEV_ENABLED'] == 'false' and ai['LLM_ENABLED'] == 'false', 'External features must be disabled')
    for e in (b, ai):
        require(not any(e.get(k) for k in ('GITHUB_TOKEN_KEY', 'LLM_INTERNAL_TOKEN', 'EXECUTION_GATEWAY_TOKEN', 'EXECUTION_GATEWAY_URL', 'GEMINI_API_KEY', 'GROQ_API_KEY', 'OLLAMA_MODEL')), 'Unexpected external credential or gateway')
    require(b['DATABASE_URL'].split('@')[-1] == 'postgres:5432/codementor_ai?sslmode=disable', 'Unexpected backend database destination')
    # Rendered config includes secrets, do not print or persist it.


def request(path, method='GET', body=None, token=None, headers=None):
    h = {'Accept': 'application/json', **(headers or {})}
    if body is not None: h['Content-Type'] = 'application/json'
    if token: h['Authorization'] = 'Bearer ' + token
    req = urllib.request.Request(BASE + path, data=None if body is None else json.dumps(body).encode(), headers=h, method=method)
    # Never follow redirects outside the fixed local target or use proxy environment variables.
    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, *a, **kw): return None
    op = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())
    try: res = op.open(req, timeout=15)
    except urllib.error.HTTPError as e: res = e
    with res:
        raw = res.read(2_000_001)
        require(len(raw) <= 2_000_000, 'Response too large')
        try: data = json.loads(raw)
        except (ValueError, UnicodeError): data = raw
        return res.status, data, dict((k.lower(), v) for k, v in res.headers.items())


def expect(path, code, **kwargs):
    status, data, headers = request(path, **kwargs)
    require(status == code, f'{path}: expected HTTP {code}, received {status}')
    return data, headers


def wait_ready():
    end = time.monotonic() + 180
    while time.monotonic() < end:
        try:
            status, data, _ = request('/api/v1/ready')
            if status == 200 and isinstance(data, dict) and data.get('status') == 'ready': return
        except (OSError, RuntimeError): pass
        time.sleep(3)
    raise RuntimeError('Staging did not become ready; inspect compose ps and private logs')


def load():
    def one(_):
        start = time.monotonic()
        try: code, _, _ = request('/api/v1/health')
        except Exception: code = 0
        return code, round((time.monotonic() - start)*1000, 2)
    with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
        rows = list(pool.map(one, range(100)))
    times = sorted(r[1] for r in rows)
    return {'requests': len(rows), 'concurrency': 8, 'failures': sum(c != 200 for c,_ in rows), 'p50_ms': times[math.ceil(len(times)*.50)-1], 'p95_ms': times[math.ceil(len(times)*.95)-1], 'max_ms': times[-1]}


def db_scalar(db, sql):
    # Inputs are fixed names and SQL from this script, not user-supplied SQL.
    return compose('exec', '-T', 'postgres', 'psql', '-X', '-Atq', '-v', 'ON_ERROR_STOP=1', '-U', 'codementor', '-d', db, '-c', sql, capture_output=True, text=True).stdout.strip()


def backup_restore(report):
    dump = report / 'staging.pgcustom'
    with dump.open('xb') as f:
        compose('exec', '-T', 'postgres', 'pg_dump', '-U', 'codementor', '-d', 'codementor_ai', '-Fc', '--no-owner', '--no-privileges', stdout=f)
    require(dump.stat().st_size > 0, 'Empty dump')
    target = 'f13_restore_' + uuid.uuid4().hex[:12]
    created = False
    try:
        compose('exec', '-T', 'postgres', 'createdb', '-U', 'codementor', target)
        created = True
        with dump.open('rb') as f:
            compose('exec', '-T', 'postgres', 'pg_restore', '-U', 'codementor', '-d', target, '--no-owner', '--no-privileges', '--exit-on-error', stdin=f)
        checks = ['SELECT max(version_id) FROM goose_db_version WHERE is_applied', 'SELECT count(*) FROM users', 'SELECT count(*) FROM programming_languages', "SELECT count(*) FROM pg_extension WHERE extname='vector'"]
        values = [db_scalar(target, q) for q in checks]
        require(values == [db_scalar('codementor_ai', q) for q in checks] and values[0] == '14' and values[3] == '1', 'Restore comparison failed')
    finally:
        if created:
            compose('exec', '-T', 'postgres', 'dropdb', '-U', 'codementor', target)
    with dump.open('rb') as f: digest = hashlib.file_digest(f, 'sha256').hexdigest()
    return {'backup_bytes': dump.stat().st_size, 'sha256': digest, 'migration': 14, 'users_restored': int(values[1]), 'language_rows': int(values[2]), 'scope': 'staging only; limited comparison, not a full disaster-recovery certification'}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--test-only', action='store_true', help='Reuse already-running isolated stack; creates disposable test account')
    parser.add_argument('--stop', action='store_true', help='Stop only isolated F13 containers; retain staging database volume')
    args = parser.parse_args()
    require(not (args.test_only and args.stop), 'Choose one mode')
    os.umask(0o077)
    private_state(); validate_config()
    if args.stop:
        compose('down')  # deliberately never --volumes
        print('F13 staging stopped; volume retained'); return
    report = STATE / ('report-' + dt.datetime.now(dt.timezone.utc).strftime('%Y%m%dT%H%M%S%fZ'))
    report.mkdir(mode=0o700)
    results = {'scope': 'local isolated staging', 'checks': [], 'metrics': {}, 'limitations': ['No public TLS or provider/executor access', 'No full browser CSP compatibility, vulnerability scan or production load certification', 'Staging backup only, no development database backup']}
    def passed(name):
        results['checks'].append({'name': name, 'status': 'PASS'}); print('PASS:', name, flush=True)
    try:
        passed('resolved Compose configuration: isolated project, volume, network, port, disabled external services')
        if not args.test_only:
            compose('up', '-d', '--build', timeout=1800)
        edge_id = compose('ps', '-q', 'edge', capture_output=True, text=True).stdout.strip()
        require(re.fullmatch(r'[0-9a-f]{12,64}', edge_id), 'Expected one running F13 edge container')
        binding = compose('port', 'edge', '8080', capture_output=True, text=True).stdout.strip()
        require(binding == '127.0.0.1:8186', 'Runtime edge binding mismatch')
        wait_ready(); passed('same-origin readiness through isolated edge')
        require(db_scalar('codementor_ai', 'SELECT max(version_id) FROM goose_db_version WHERE is_applied') == '14', 'Expected migration 14')
        passed('fresh/reused staging schema migration 14')
        landing, headers = expect('/', 200)
        deep, _ = expect('/app/practice', 200)
        require(isinstance(landing, bytes) and landing == deep, 'SPA fallback mismatch')
        require("script-src 'self'" in headers.get('content-security-policy','') and headers.get('x-content-type-options') == 'nosniff' and headers.get('x-frame-options') == 'DENY' and headers.get('cache-control') == 'no-store', 'Security/cache headers missing')
        for path in ('/internal/llm/status','/openapi.json','/docs','/.env','/assets/missing.js','/api/not-real'):
            expect(path, 404)
        expect('/', 421, headers={'Host':'untrusted.invalid'})
        passed('SPA fallback, security headers, host validation and blocked internal routes')
        assets = re.findall(rb'(?:src|href)="(/assets/[^"<>]+)"', landing)
        require(bool(assets), 'No production asset found')
        for asset in assets:
            _, h = expect(asset.decode('ascii'), 200)
            require('immutable' in h.get('cache-control',''), 'Fingerprint asset cache policy missing')
        passed('fingerprinted production assets served')
        expect('/api/v1/auth/me', 401)
        email = 'f13-' + uuid.uuid4().hex[:16] + '@codementor.local'
        password = secrets.token_urlsafe(28)
        user, _ = expect('/api/v1/auth/register', 201, method='POST', body={'display_name':'F13 disposable check','email':email,'password':password})
        pair, _ = expect('/api/v1/auth/login', 200, method='POST', body={'email':email,'password':password})
        access = pair['access_token']
        me, _ = expect('/api/v1/auth/me', 200, token=access)
        require(me['user']['id'] == user['user']['id'], 'Authenticated user mismatch')
        passed('actual registration, login and owner identity in staging')
        expect('/api/v1/execution/ready', 503, token=access)
        status, _ = expect('/api/v1/llm/status', 200, token=access)
        require(status['status'] == 'disabled', 'LLM not disabled')
        topics, _ = expect('/api/v1/questions/topics', 200, token=access)
        require(topics['generation_available'] is False, 'Generation enabled')
        connection, _ = expect('/api/v1/github/connection', 200, token=access)
        require(connection['configured'] is False, 'GitHub configured')
        passed('execution, AI generation and GitHub integrations fail closed')
        refreshed, _ = expect('/api/v1/auth/refresh', 200, method='POST', body={'refresh_token':pair['refresh_token']})
        require(refreshed['refresh_token'] != pair['refresh_token'], 'Refresh token did not rotate')
        expect('/api/v1/auth/logout', 204, method='POST', token=refreshed['access_token'])
        expect('/api/v1/auth/me', 401, token=refreshed['access_token'])
        passed('refresh rotation and logout revocation')
        results['metrics']['health_load'] = load()
        print('LOAD:', json.dumps(results['metrics']['health_load']), flush=True)
        require(results['metrics']['health_load']['failures'] == 0, 'Health load errors')
        passed('100 bounded local health requests (not production capacity benchmark)')
        results['metrics']['backup_restore'] = backup_restore(report)
        passed('isolated staging backup and restore into new temporary database')
        results['status'] = 'PASS'
    except Exception as e:
        results['status'] = 'FAIL'; results['error_type'] = type(e).__name__
        # Never echo arbitrary exception bodies, subprocess environment, or credentials.
        if isinstance(e, RuntimeError): print('FAIL:', str(e), flush=True)
        else: print('FAIL:', type(e).__name__, flush=True)
        raise SystemExit(1)
    finally:
        (report/'report.json').write_text(json.dumps(results, indent=2))
        print('Private report:', report, flush=True)
        print('Staging remains isolated; stop with python3 scripts/f13_staging.py --stop', flush=True)

if __name__ == '__main__': main()
