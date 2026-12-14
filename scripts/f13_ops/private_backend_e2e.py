#!/usr/bin/env python3
"""Disposable real backend + scratch PG16 + raw TLS relay to existing VM loopback.
Fixed synthetic tests only. No public listener, no persistent credentials or cutover.
"""
import base64
import datetime as dt
import json
import os
from pathlib import Path
import re
import secrets
import socket
import socketserver
import ssl
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request
import uuid

ROOT = Path(__file__).resolve().parents[2]
VM = 'codementor-executor-v2'
DOCKER = ['docker', '--host=unix:///var/run/docker.sock']
STATE = Path.home()/'.codementor-f13-ops'
# No arbitrary destination or command is accepted from a connection.
VM_RELAY = '''import os,socket,threading
s=socket.create_connection(('127.0.0.1',24444),5)
s.settimeout(65)
def upload():
    try:
        while True:
            data=os.read(0,65536)
            if not data: break
            s.sendall(data)
    except OSError: pass
    finally:
        try: s.shutdown(socket.SHUT_WR)
        except OSError: pass
threading.Thread(target=upload,daemon=True).start()
try:
    while True:
        data=s.recv(65536)
        if not data: break
        view=memoryview(data)
        while view:
            n=os.write(1,view)
            view=view[n:]
finally:
    s.close()
'''


def require(ok, msg):
    if not ok:
        raise RuntimeError(msg)


def clean_env():
    return {k:v for k,v in os.environ.items() if k in ('PATH','HOME','USER','LOGNAME','LANG','LC_ALL','GOCACHE','GOMODCACHE','GOPATH','XDG_RUNTIME_DIR','DBUS_SESSION_BUS_ADDRESS')}


def command(args, *, env=None, timeout=60, **kw):
    return subprocess.run(args, check=True, timeout=timeout, env=clean_env() if env is None else env, **kw)


def output(args, **kw):
    return command(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE, **kw).stdout


def vm(*args):
    return output(['multipass','exec',VM,'--',*args])


def docker(*args, **kw):
    return output(DOCKER+list(args), **kw).decode().strip()


class Relay(socketserver.ThreadingTCPServer):
    daemon_threads = True
    allow_reuse_address = False
    request_queue_size = 4

    def __init__(self, command_factory):
        self.command_factory = command_factory
        self.slots = threading.BoundedSemaphore(4)
        self.children = set()
        self.lock = threading.Lock()
        super().__init__(('127.0.0.1', 0), RelayHandler)

    def process_request(self, request, client_address):
        if not self.slots.acquire(False):
            self.shutdown_request(request)
            return
        try:
            super().process_request(request, client_address)
        except BaseException:
            self.slots.release()
            raise

    def process_request_thread(self, request, client_address):
        try:
            super().process_request_thread(request, client_address)
        finally:
            self.slots.release()

    def handle_error(self, request, client_address):
        # Never echo TLS traffic, request payloads or credentials.
        pass

    def close_children(self):
        with self.lock:
            for p in tuple(self.children):
                if p.poll() is None:
                    try: p.kill()
                    except ProcessLookupError: pass


class RelayHandler(socketserver.BaseRequestHandler):
    def handle(self):
        sock = self.request
        sock.settimeout(65)
        p = subprocess.Popen(self.server.command_factory(), stdin=subprocess.PIPE,
                             stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, env=clean_env())
        with self.server.lock:
            self.server.children.add(p)
        def upload():
            try:
                while True:
                    data = sock.recv(65536)
                    if not data:
                        break
                    p.stdin.write(data)
                    p.stdin.flush()
            except (OSError, ValueError):
                pass
            finally:
                try:
                    p.stdin.close()
                except OSError:
                    pass
        thread = threading.Thread(target=upload, daemon=True)
        thread.start()
        # Bound even a stuck multipass client; do not leave it running indefinitely.
        timer = threading.Timer(70, lambda: p.kill() if p.poll() is None else None)
        timer.daemon = True
        timer.start()
        try:
            while True:
                data = os.read(p.stdout.fileno(), 65536)
                if not data:
                    break
                sock.sendall(data)
        finally:
            timer.cancel()
            try:
                sock.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass
            if p.poll() is None:
                p.kill()
            p.wait(timeout=5)
            thread.join(timeout=2)
            p.stdout.close()
            with self.server.lock:
                self.server.children.discard(p)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def request(base, path, *, method='GET', body=None, token=None, tls=None):
    headers = {'Accept':'application/json'}
    if body is not None:
        headers['Content-Type'] = 'application/json'
    if token is not None:
        headers['Authorization'] = 'Bearer '+token
    op = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect(), urllib.request.HTTPSHandler(context=tls))
    req = urllib.request.Request(base+path, method=method, headers=headers,
                                 data=None if body is None else json.dumps(body).encode())
    try:
        res = op.open(req, timeout=55)
    except urllib.error.HTTPError as exc:
        res = exc
    with res:
        raw = res.read(2_000_001)
        require(len(raw)<=2_000_000, 'Oversize HTTP response')
        return res.status, json.loads(raw) if raw else None


def expect(base, path, code, **kw):
    status, data = request(base, path, **kw)
    require(status == code, f'{path}: expected {code}, received {status}')
    return data


def wait(fn, label, timeout=90):
    end = time.monotonic()+timeout
    while time.monotonic()<end:
        try:
            if fn():
                return
        except (OSError, subprocess.SubprocessError, ValueError):
            pass
        time.sleep(1)
    raise RuntimeError('Timed out: '+label)


def unique_port():
    with socket.socket() as s:
        s.bind(('127.0.0.1',0))
        return s.getsockname()[1]


def cleanup_docker(kind, name, label):
    # Handle uncertain creation outcomes without pruning any unrelated resources.
    try:
        raw = docker(kind,'inspect',name)
    except subprocess.CalledProcessError:
        return
    obj = json.loads(raw)[0]
    labels = obj.get('Labels') if kind=='network' else obj.get('Config',{}).get('Labels')
    require((labels or {}).get('codementor.f13.e2e') == label,'Refusing cleanup of unowned resource')
    identity = obj.get('Id') or obj.get('ID')
    require(isinstance(identity,str) and re.fullmatch('[a-f0-9]{64}',identity),'Unexpected Docker resource ID')
    if kind=='container':
        docker('rm','-f',identity)
    else:
        docker('network','rm',identity)


def main():
    os.umask(0o077)
    require(not STATE.is_symlink() and STATE.is_dir() and STATE.stat().st_uid==os.getuid(), 'Expected existing private F13 state')
    require(STATE.stat().st_mode & 0o077 == 0,'State directory must be private')
    label=uuid.uuid4().hex
    db='codementor-f13-e2e-db-'+label[:12]
    net='codementor-f13-e2e-net-'+label[:12]
    report=STATE/('private-e2e-'+dt.datetime.now(dt.timezone.utc).strftime('%Y%m%dT%H%M%S%fZ'))
    report.mkdir(mode=0o700)
    checks=[]
    def passed(name):
        checks.append(name)
        print('PASS:',name,flush=True)
    proc=relay=relay_thread=None
    result='FAIL'
    cleanup_errors=[]
    try:
        require(vm('hostname','-s').decode().strip()==VM,'Wrong executor VM')
        require(vm('sudo','systemctl','is-active','codementor-v2-private.service').decode().strip()=='active','Private gateway not active')
        # Secrets are read through trusted local multipass, never displayed, written to repo, or placed on command lines.
        token=vm('sudo','cat','/etc/codementor-v2-private/token').decode().strip()
        cert=vm('sudo','cat','/etc/codementor-v2-private/cert.pem')
        require(re.fullmatch('[0-9a-f]{64}',token) and len(cert)<65536,'Invalid private gateway credentials')
        context=ssl.create_default_context(cadata=cert.decode('ascii'))
        context.minimum_version=ssl.TLSVersion.TLSv1_2
        relay=Relay(lambda:['multipass','exec',VM,'--','python3','-u','-c',VM_RELAY])
        relay_thread=threading.Thread(target=relay.serve_forever,daemon=True)
        relay_thread.start()
        gateway='https://127.0.0.1:'+str(relay.server_address[1])
        expect(gateway,'/health',401,token='0'*64,tls=context)
        expect(gateway,'/health',200,token=token,tls=context)
        try:
            request(gateway,'/health',token=token,tls=ssl.create_default_context())
        except urllib.error.URLError as e:
            require(isinstance(e.reason,ssl.SSLCertVerificationError),'Unexpected untrusted TLS failure')
        else:
            raise RuntimeError('Untrusted TLS certificate accepted')
        passed('raw loopback TLS relay, pinned certificate and gateway authentication')

        # Use the exact already-running staging PostgreSQL image, not an updated tag.
        ids=docker('ps','-q','--filter','label=com.docker.compose.project=codementor-f13-staging','--filter','label=com.docker.compose.service=postgres').splitlines()
        require(len(ids)==1 and re.fullmatch('[a-f0-9]{12,64}',ids[0]),'Expected one running staging postgres container')
        image=docker('inspect','--format','{{.Image}}',ids[0])
        require(re.fullmatch('sha256:[a-f0-9]{64}',image),'Unexpected staging image ID')
        with tempfile.TemporaryDirectory(prefix='f13-e2e-build-') as tmp:
            tmp=Path(tmp)
            goenv={**clean_env(),'GOTOOLCHAIN':'go1.26.12','CGO_ENABLED':'0'}
            with (report/'build.log').open('xb') as log:
                for name,path in [('api','./cmd/api'),('migrate','./cmd/migrate')]:
                    command(['go','build','-trimpath','-o',str(tmp/name),path],cwd=ROOT/'backend',env=goenv,timeout=600,stdout=log,stderr=subprocess.STDOUT)
            passed('current backend and migration binaries built')
            docker('network','create','--label','codementor.f13.e2e='+label,net)
            password=secrets.token_hex(32)
            db_env={**clean_env(),'POSTGRES_PASSWORD':password}
            docker('run','-d','--rm','--pull=never','--name',db,'--label','codementor.f13.e2e='+label,
                   '--network',net,'--publish','127.0.0.1::5432/tcp','--memory','768m','--pids-limit','128',
                   '--tmpfs','/var/lib/postgresql/data:rw,nosuid,nodev,size=512m','--shm-size','128m',
                   '-e','POSTGRES_USER=codementor','-e','POSTGRES_DB=codementor_ai','-e','POSTGRES_PASSWORD',image,env=db_env,timeout=90)
            binding=docker('port',db,'5432/tcp')
            m=re.fullmatch(r'127\.0\.0\.1:(\d+)',binding)
            require(m,'Unexpected disposable database binding')
            dburl='postgres://codementor:'+password+'@127.0.0.1:'+m[1]+'/codementor_ai?sslmode=disable'
            wait(lambda: bool(docker('exec',db,'pg_isready','-h','127.0.0.1','-U','codementor','-d','codementor_ai')), 'scratch database')
            env={**clean_env(),'DATABASE_URL':dburl,'APP_ENV':'production'}
            with (report/'migration.log').open('xb') as log:
                command([str(tmp/'migrate'),'up'],cwd=ROOT/'backend',env=env,timeout=150,stdout=log,stderr=subprocess.STDOUT)
            version=docker('exec',db,'psql','-X','-Atq','-U','codementor','-d','codementor_ai','-c','SELECT max(version_id) FROM goose_db_version WHERE is_applied')
            require(version=='14','Unexpected migration version')
            passed('disposable PostgreSQL migration 14 (no existing database writes)')
            # Reserve an unused local endpoint so AI cannot accidentally connect to an existing provider.
            with socket.socket() as disabled_ai:
                disabled_ai.bind(('127.0.0.1',0))
                port=unique_port()
                base='http://127.0.0.1:'+str(port)
                env.update({'PORT':str(port),'HTTP_BIND_HOST':'127.0.0.1','JWT_SECRET':secrets.token_hex(32),
                            'AI_SERVICE_URL':'http://127.0.0.1:'+str(disabled_ai.getsockname()[1]),
                            'EXECUTION_DEV_ENABLED':'true','EXECUTION_GATEWAY_URL':gateway,
                            'EXECUTION_GATEWAY_TOKEN':token,'EXECUTION_CA_B64':base64.b64encode(cert).decode(),
                            'LLM_INTERNAL_TOKEN':'','GITHUB_TOKEN_KEY':'','F13_METRICS_ENABLED':'false'})
                with (report/'backend.log').open('xb') as log:
                    proc=subprocess.Popen([str(tmp/'api')],cwd=ROOT/'backend',env=env,stdout=log,stderr=subprocess.STDOUT)
                    wait(lambda: proc.poll() is None and request(base,'/api/v1/health')[0]==200,'disposable backend health',timeout=45)
                    require(proc.poll() is None,'Backend exited')
                    expect(base,'/api/v1/execution/ready',401)
                    email='f13-e2e-'+label[:12]+'@codementor.local'
                    pw=secrets.token_urlsafe(28)
                    user=expect(base,'/api/v1/auth/register',201,method='POST',body={'display_name':'F13 synthetic execution','email':email,'password':pw})
                    pair=expect(base,'/api/v1/auth/login',200,method='POST',body={'email':email,'password':pw})
                    access=pair['access_token']
                    me=expect(base,'/api/v1/auth/me',200,token=access)
                    require(me['user']['id']==user['user']['id'],'User identity mismatch')
                    expect(base,'/api/v1/execution/ready',200,token=access)
                    passed('real registration, login, authenticated execution readiness')
                    cases=[('python','print(input()[::-1])','abc\n','cba','3.12.16'),
                           ('javascript','const fs=require("fs"); console.log(fs.readFileSync(0,"utf8").trim().toUpperCase())','abc\n','ABC','24.24.0'),
                           ('go','package main\nimport "fmt"\nfunc main(){var s string; fmt.Scan(&s);fmt.Println(s)}','hello\n','hello','1.27.5')]
                    def execute(lang,src,stdin,verdict):
                        data=expect(base,'/api/v1/execution/run',200,method='POST',token=access,body={'language':lang,'source_code':src,'stdin':stdin})
                        require(data.get('verdict')==verdict,lang+' expected verdict '+verdict)
                        return data
                    for lang,src,stdin,want,ver in cases:
                        data=execute(lang,src,stdin,'success')
                        require(data.get('stdout','').strip()==want and data.get('version')==ver,lang+' stdout/version mismatch')
                        passed('backend -> TLS gateway -> gVisor '+lang+' correct output')
                    execute('python','raise ValueError("synthetic")','','runtime_error')
                    execute('go','package main\nfunc main(){ var = }','','compilation_error')
                    execute('python','import time; time.sleep(8)','','time_limit_exceeded')
                    data=execute('python','print("X"*40000)','','output_limit_exceeded')
                    require(len(data.get('stdout','').encode())<=16384,'Output cap mismatch')
                    expect(base,'/api/v1/execution/run',400,method='POST',token=access,body={'language':'unknown','source_code':'x','stdin':''})
                    passed('backend normalized runtime, compile, timeout, output and invalid-request results')
                    require(expect(base,'/api/v1/llm/status',200,token=access)['status']=='disabled','LLM not disabled')
                    require(expect(base,'/api/v1/github/connection',200,token=access)['configured'] is False,'GitHub not disabled')
                    expect(base,'/api/v1/auth/logout',204,method='POST',token=access)
                    expect(base,'/api/v1/execution/ready',401,token=access)
                    passed('external integrations disabled and revoked token denied')
                    proc.terminate(); proc.wait(timeout=20)
                    proc=None
            require(not vm('sudo','docker','--host=unix:///var/run/docker.sock','ps','-aq','--filter','label=codementor.executor=v2').strip(),'Unexpected leftover v2 job containers')
            passed('no leftover v2 job containers')
        result='PASS'
    except Exception as exc:
        print('FAIL:',str(exc) if type(exc) is RuntimeError else type(exc).__name__,flush=True)
    finally:
        if proc is not None:
            try:
                proc.terminate(); proc.wait(timeout=20)
            except (OSError,subprocess.SubprocessError):
                try: proc.kill(); proc.wait(timeout=5)
                except (OSError,subprocess.SubprocessError): cleanup_errors.append('backend')
        if relay is not None:
            relay.shutdown(); relay.close_children(); relay.server_close()
            if relay_thread: relay_thread.join(timeout=5)
        for kind,name in [('container',db),('network',net)]:
            try: cleanup_docker(kind,name,label)
            except Exception: cleanup_errors.append(kind)
        if cleanup_errors: result='FAIL'
        summary={'status':result,'checks':checks,'cleanup_errors':cleanup_errors,'scope':'local actual backend API, scratch database, fixed synthetic execution only; AI/frontend/GitHub E2E and public release not cleared'}
        (report/'report.json').write_text(json.dumps(summary,indent=2)+'\n')
        print('PRIVATE BACKEND E2E:',json.dumps(summary),flush=True)
        print('Private report:',report,flush=True)
    return result=='PASS'


if __name__=='__main__':
    raise SystemExit(0 if main() else 1)
