#!/usr/bin/env python3
"""F13 final candidate batch. Local disposable validation, never a public deployment."""
import argparse, base64, datetime as dt, hashlib, json, os, re, secrets, shutil, stat, subprocess, sys, tarfile, tempfile, time, urllib.error, urllib.request, urllib.parse
from pathlib import Path
HERE=Path(__file__).resolve().parent
STATE=Path.home()/'.codementor-f13-ops'
D=['docker','--host=unix:///var/run/docker.sock']
ENV={k:v for k,v in os.environ.items() if not k.startswith(('DOCKER_','COMPOSE_','TRIVY_','GIT_'))}
ENV.update(DOCKER_HOST='unix:///var/run/docker.sock',GIT_TERMINAL_PROMPT='0',GIT_CONFIG_NOSYSTEM='1',GIT_CONFIG_GLOBAL='/dev/null')
ID=re.compile(r'sha256:[0-9a-f]{64}')
GITID=re.compile(r'[0-9a-f]{40}')
TESTED_COMMIT='6f7d5b45b7d09277ba30f06b48aa81313871fad0'
BE='sha256:a36ac9d777e20f414e8b97951893ea03f26f3679ad26469a61433720ed0f0efc'
AI='sha256:d59f79f15a77c708593cb3a005831a325e65424f85921c43d9e74272c7c16f92'
OLD_PG='sha256:14bd1099cdb914c4e1a28c477ae10f0f6f0d3beda8016499ef894499b31bb548'
GRAF='sha256:9a4f031b7cf6d3ef97592ba6b56de8c241179d4b5c15b4d699f48046d382b46f'
ALERT='sha256:4e3d029e69c7f61dd53a2b31a3dc427a2b81736cffca185c0854075e07969e36'
ALERT_SHA='cc2a702d3833dcdb115465827b2820cdef8a0a38'
ALERT_UI_SHA='c1d5fc13bcfe8acac52993ce77378f60507c04a933182feb99524f948d6b1dd4'
GO_CACHED='sha256:bab11672c45be71397b82610f165ce3f6c7964eacb817f77d8dc3c9746df29f0'
PY_ID='sha256:fadb36bfb6ad86889c3281b5e9cc74fc315b5fae9e7e7fa50dddf6e2481c7342'
JS_ID='sha256:9747b4af5adecbf2c27756e9366f0f7b333c61d408afa35f8ba12b9dd830145b'
HARD=['--read-only','--cap-drop=ALL','--security-opt=no-new-privileges=true','--pids-limit=128','--tmpfs','/tmp:rw,noexec,nosuid,nodev,size=64m,mode=1777']
class Blocked(RuntimeError): pass

def require(ok,msg):
    if not ok: raise Blocked(msg)
def note(msg): print(msg,flush=True)
def run(args,timeout=120,check=True,**kw):
    return subprocess.run(args,env=ENV,timeout=timeout,check=check,**kw)
def docker(*args,**kw): return run(D+list(args),**kw)
def capture(*args,**kw): return docker(*args,capture_output=True,text=True,**kw).stdout.strip()
def read(p): return json.loads(Path(p).read_text())
def write(p,v): Path(p).write_text(json.dumps(v,indent=2,sort_keys=True)+'\n')
def digest(p):
    with Path(p).open('rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()
def inspect(ref):
    d=json.loads(capture('image','inspect',ref))[0]
    require(ID.fullmatch(d['Id']) and (d['Os'],d['Architecture'])==('linux','amd64'),'Image identity/platform mismatch')
    if ID.fullmatch(ref): require(d['Id']==ref,'Local image identity mismatch')
    return d

def scan_findings(data,identity):
    require(data.get('Metadata',{}).get('ImageID')==identity,'Scanner image identity mismatch')
    rows=data.get('Results')
    require(isinstance(rows,list) and bool(rows),'No scan results')
    return [{'target':r.get('Target'),'id':v.get('VulnerabilityID'),'package':v.get('PkgName'),'severity':v.get('Severity'),'installed':v.get('InstalledVersion'),'fixed':v.get('FixedVersion')} for r in rows for v in r.get('Vulnerabilities') or [] if v.get('Severity') in ('HIGH','CRITICAL')]

def scan(label,identity,report):
    inspect(identity)
    with (report/(label+'.json')).open('wb') as out,(report/(label+'.scan.log')).open('wb') as err:
        p=run(['trivy','image','--image-src','docker','--scanners','vuln','--severity','HIGH,CRITICAL','--exit-code','1','--format','json','--timeout','8m',identity],stdout=out,stderr=err,check=False,timeout=600)
    try: rows=scan_findings(read(report/(label+'.json')),identity)
    except (ValueError, OSError, Blocked): raise Blocked('Scanner did not produce a valid image-bound report; see '+label+'.scan.log')
    require(p.returncode==(1 if rows else 0),'Unexpected scanner exit')
    result={'status':'FINDINGS' if rows else 'PASS','image_id':identity,'high':sum(r['severity']=='HIGH' for r in rows),'critical':sum(r['severity']=='CRITICAL' for r in rows),'findings':rows}
    return result

def pull(ref,report,label):
    with (report/(label+'.pull.log')).open('wb') as f: docker('pull','--platform=linux/amd64',ref,stdout=f,stderr=subprocess.STDOUT,timeout=900)
    d=inspect(ref)
    for x in d.get('RepoDigests') or []:
        if re.fullmatch(r'[a-z0-9./_-]+@sha256:[a-f0-9]{64}',x) and inspect(x)['Id']==d['Id']: return x
    raise Blocked('No verified local base digest for '+ref)

def normalize(root):
    for p in [root,*root.rglob('*')]:
        require(not p.is_symlink(),'Unexpected symlink in source snapshot')
        if p.is_dir(): p.chmod(0o755)
        elif p.is_file(): p.chmod(0o755 if p.stat().st_mode & 0o111 else 0o644)
        else: raise Blocked('Unexpected source entry')

def extract_git(root,commit,paths,dest):
    dest.mkdir(parents=True,exist_ok=True)
    with tempfile.TemporaryFile() as f:
        run(['git','-C',str(root),'archive',commit,'--',*paths],stdout=f); f.seek(0)
        with tarfile.open(fileobj=f) as t:
            require(all(m.isdir() or m.isfile() for m in t.getmembers()),'Unexpected git archive entry')
            require(all(not any(part=='.env' or (part.startswith('.env.') and part!='.env.example') or part in ('node_modules','.git','__pycache__') for part in Path(m.name).parts) for m in t.getmembers()),'Refusing tracked environment or generated data in build context')
            t.extractall(dest,filter='data')
    normalize(dest)

def source_checkout(url,tag,dest,report,label,expected=None):
    # Fixed upstream repositories only; do not use the user's Git credentials.
    require(url in ('https://github.com/pgvector/pgvector.git','https://github.com/prometheus/alertmanager.git'),'Unexpected upstream')
    require(re.fullmatch(r'v[0-9]+\.[0-9]+\.[0-9]+',tag),'Unexpected upstream version')
    with (report/(label+'.source.log')).open('wb') as f:
        run(['git','-c','credential.helper=','clone','--depth','1','--branch',tag,url,str(dest)],stdout=f,stderr=subprocess.STDOUT,timeout=360)
    sha=run(['git','-C',str(dest),'rev-parse','HEAD'],capture_output=True,text=True).stdout.strip()
    require(GITID.fullmatch(sha) and (not expected or sha==expected),'Upstream commit mismatch')
    return sha

def build(label,recipe,context,args,report,stamp):
    tag='codementor-f13-final-candidate:'+label+'-'+stamp
    recipe=Path(recipe); shutil.copyfile(recipe,report/(label+'.Dockerfile'))
    cmd=['build','--platform=linux/amd64','--pull=false','-t',tag,'-f',str(recipe)]
    for k,v in args.items(): cmd+=['--build-arg',k+'='+v]
    with (report/(label+'.build.log')).open('wb') as f: docker(*cmd,str(context),stdout=f,stderr=subprocess.STDOUT,timeout=1800)
    return inspect(tag)['Id'],tag

def verify_app_evidence(root,head):
    for p in ('backend','ai-service'):
        require(run(['git','-C',str(root),'diff','--quiet',TESTED_COMMIT,head,'--',p],check=False).returncode==0,'Tested '+p+' source changed; cannot reuse candidate evidence')
    be=read(STATE/'app-runtime-review-20261214112620388568'/'summary.json')['images']['backend']
    require(be['image_id']==BE and be['status']=='PASS' and not scan_findings(read(STATE/'app-runtime-review-20261214112620388568'/'backend.json'),BE),'Backend prior scan mismatch')
    inspect(BE); inspect(AI)
    prior=read(STATE/'app-runtime-recovery-v2-20261214114517390549'/'summary.json')
    require(prior['commit']==TESTED_COMMIT and prior['images']['ai-service']['image_id']==AI and prior['smoke']=='PASS' and prior['source_preflight']=='PASS','AI functional evidence mismatch')
    rf=STATE/'ai-rootfs-review-20261214T115042260636Z'; s=read(rf/'summary.json'); c=read(rf/'coverage-recheck.json'); data=read(rf/'rootfs.json')
    require(s['image_id']==AI and s['commit']==TESTED_COMMIT and c['image_id']==AI and c['status']=='ROOTFS_PASS' and c['os_coverage']==c['os_packages']==106 and c['python_packages']==40 and not c['missing_os_packages'] and not s['missing_python_inventory'] and c['high']==c['critical']==0,'AI rootfs evidence mismatch')
    require(data.get('Results') and not any(v.get('Severity') in ('HIGH','CRITICAL') for r in data['Results'] for v in r.get('Vulnerabilities') or []),'AI rootfs report has findings or no results')
    return {'status':'PASS','tested_source_commit':TESTED_COMMIT,'backend':{'image_id':BE,'scan':'PRIOR_IMAGE_PASS'},'ai-service':{'image_id':AI,'scan':'PRIOR_ROOTFS_PASS','limitation':'Image archive scan unavailable; merged filesystem only'}}

def previous_runtime(root):
    vm='codementor-executor-v2'
    prior=STATE/'minimal-runtime-review.iXJiFUDE'
    for name,identity in (('python',PY_ID),('javascript',JS_ID)):
        require((prior/(name+'.image-id.txt')).read_text().strip()==identity and not scan_findings(read(prior/(name+'.json')),identity),'Runtime prior scan mismatch: '+name)
    go=STATE/'go-cache-20261214T095711498937572'
    require((go/'image-id.txt').read_text().strip()==GO_CACHED and not scan_findings(read(go/'scan.json'),GO_CACHED),'Cached Go prior scan mismatch')
    require('RUNTIME PROMOTION: PASS' in (prior/'runtime-promotion.log').read_text(),'Runtime promotion evidence missing')
    require(run(['multipass','exec',vm,'--','sudo','systemctl','is-active','--quiet','codementor-v2-private.service'],check=False,timeout=30).returncode==0,'Private v2 service not active')
    code='''import os,json,re,subprocess
pid=int(subprocess.check_output(['systemctl','show','-p','MainPID','--value','codementor-v2-private.service']).strip())
assert pid>1
v=dict(x.split(b'=',1) for x in open('/proc/%d/environ'%pid,'rb').read().split(b'\\0') if b'=' in x)
print(json.dumps({k.decode():val.decode() for k,val in v.items() if re.fullmatch(rb'sha256:[0-9a-f]{64}',val)}))
'''
    got=json.loads(run(['multipass','exec',vm,'--','sudo','python3','-c',code],capture_output=True,text=True,timeout=35).stdout)
    require({GO_CACHED,PY_ID,JS_ID}.issubset(set(got.values())),'Effective private service runtime pins do not match promoted images')
    return {'status':'PASS','images':sorted([GO_CACHED,PY_ID,JS_ID]),'scope':'active service pins; prior live promotion and sandbox tests reused'}

class Scratch:
    def __init__(self,work,report,stamp):
        self.work=work;self.report=report;self.prefix='cm-f13-final-'+stamp;self.label='codementor.f13.final='+stamp;self.stamp=stamp;self.ids={};self.nets=[]
    def net(self,suffix,internal=True):
        opts=['--internal'] if internal else []
        n=capture('network','create',*opts,'--label',self.label,self.prefix+'-'+suffix);require(re.fullmatch('[a-f0-9]{64}',n),'Invalid network id');self.nets.append(n)
        cfg=json.loads(capture('network','inspect',n))[0];require(cfg['Internal']==internal,'Network isolation mismatch');return n
    def create(self,name,image,net,opts=(),env=None,entry=None,cmd=()):
        inspect(image);args=['create','--pull=never','--name',self.prefix+'-'+name,'--label',self.label,'--network',net,'--network-alias',name,*opts]
        if env is not None:
            f=self.work/(name+'.env');f.write_text(''.join(k+'='+v+'\n' for k,v in env.items()));f.chmod(0o600);args+=['--env-file',str(f)]
        if entry:args+=['--entrypoint',entry]
        cid=capture(*args,image,*cmd);require(re.fullmatch('[a-f0-9]{64}',cid),'Invalid container id');self.ids[name]=cid;return cid
    def start(self,name,attach=False,timeout=300):
        cid=self.ids[name]
        if attach:
            docker('start','-a',cid,timeout=timeout)
            require(capture('inspect','--format','{{.State.ExitCode}}',cid)=='0',name+' failed')
        else:docker('start',cid,capture_output=True)
    def exec(self,name,*args,**kw):return docker('exec',self.ids[name],*args,**kw)
    def cp(self,name,*args,**kw):return capture('exec',self.ids[name],*args,**kw)
    def close(self):
        errors=[]
        for name,cid in reversed(list(self.ids.items())):
            try:
                with (self.report/(name+'.runtime.log')).open('wb') as f: docker('logs','--tail','150',cid,stdout=f,stderr=subprocess.STDOUT,check=False,timeout=30)
            except Exception: pass  # log retrieval must never prevent cleanup
            try:
                require(capture('inspect','--format','{{index .Config.Labels "codementor.f13.final"}}',cid)==self.stamp,'Unexpected cleanup label');docker('rm','-f','-v',cid,capture_output=True)
            except Exception: errors.append(name)
        for n in reversed(self.nets):
            try:
                require(json.loads(capture('network','inspect',n))[0]['Labels'].get('codementor.f13.final')==self.stamp,'Unexpected network cleanup label');docker('network','rm',n,capture_output=True)
            except Exception:errors.append(n)
        return errors

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self,*args,**kwargs):return None
OP=urllib.request.build_opener(urllib.request.ProxyHandler({}),NoRedirect())
def http(url,status=200,body=None,headers=None,timeout=8):
    r=urllib.request.Request(url,data=None if body is None else json.dumps(body).encode(),headers={**({'Content-Type':'application/json'} if body is not None else {}),**(headers or {})})
    try: res=OP.open(r,timeout=timeout)
    except urllib.error.HTTPError as e:res=e
    with res:
        require(res.status==status,'Unexpected HTTP '+str(res.status)+' for '+urllib.parse.urlsplit(url).path)
        raw=res.read(2_000_001);require(len(raw)<=2_000_000,'Oversize response');return raw,dict(res.headers.items())
def wait(fn,label,seconds=150):
    end=time.monotonic()+seconds
    while time.monotonic()<end:
        try:
            if fn():note('PASS: '+label);return
        except (OSError,ValueError,Blocked,subprocess.SubprocessError):pass
        time.sleep(2)
    raise Blocked('Readiness timeout: '+label)

def pg_ready(stack):
    return stack.exec('postgres','pg_isready','-h','127.0.0.1','-U','codementor','-d','codementor_ai',capture_output=True,check=False,timeout=8).returncode==0

def restore(stack):
    backup=STATE/'backups/backup-20261214T101714627669Z'; meta=read(backup/'verified.json'); dump=backup/'staging.pgcustom'
    require(dump.is_file() and digest(dump)==meta['sha256'],'Verified backup unavailable or checksum changed')
    stack.exec('postgres','createdb','-U','codementor','f13_restore',capture_output=True)
    try:
        with dump.open('rb') as f: docker('exec','-i',stack.ids['postgres'],'pg_restore','-U','codementor','-d','f13_restore','--no-owner','--no-privileges','--exit-on-error',stdin=f,timeout=180)
        q=lambda sql:stack.cp('postgres','psql','-X','-Atq','-v','ON_ERROR_STOP=1','-U','codementor','-d','f13_restore','-c',sql)
        require(q('SELECT max(version_id) FROM goose_db_version WHERE is_applied')==str(meta['migration']),'Restore migration mismatch')
        require(q('SELECT count(*) FROM users')==str(meta['users_restored']),'Restore user count mismatch')
        require(q('SELECT count(*) FROM programming_languages')==str(meta['language_rows']),'Restore language count mismatch')
        require(q("SELECT 1 FROM pg_extension WHERE extname='vector'")=='1','Restored vector extension missing')
    finally: stack.exec('postgres','dropdb','-U','codementor','f13_restore',capture_output=True)
    return {'status':'PASS','sha256':meta['sha256'],'migration':14,'scope':'existing verified staging logical backup restored into new scratch database, never existing volume'}

# Separate probe in AI container, no network outside the private scratch bridge.
MONITOR_PROBE='''import base64,datetime as dt,json,sys,time,urllib.parse,urllib.request
password=sys.stdin.read().strip(); auth='Basic '+base64.b64encode(('admin:'+password).encode()).decode(); op=urllib.request.build_opener(urllib.request.ProxyHandler({}))
def get(url,body=None,auth_header=None):
 h={'Content-Type':'application/json'}
 if auth_header:h['Authorization']=auth_header
 with op.open(urllib.request.Request(url,data=None if body is None else json.dumps(body).encode(),headers=h),timeout=8) as r:return r.read(2000000)
def wait(fn,label):
 end=time.monotonic()+150
 while time.monotonic()<end:
  try:
   if fn():print('PASS:',label,flush=True);return
  except (OSError,ValueError,KeyError):pass
  time.sleep(3)
 raise RuntimeError(label+' readiness timeout')
wait(lambda: json.loads(get('http://grafana:3000/api/health')).get('database')=='ok','Grafana health')
wait(lambda: bool(get('http://loki:3100/ready')),'Loki ready')
wait(lambda: bool(get('http://alertmanager:9093/-/ready')),'Alertmanager ready')
q=urllib.parse.urlencode({'query':'up{job="codementor-backend"}'})
wait(lambda:any(float(x['value'][1])==1 for x in json.loads(get('http://prometheus:9090/api/v1/query?'+q))['data']['result']),'Prometheus actual backend scrape')
datasources=json.loads(get('http://grafana:3000/api/datasources',auth_header=auth)); assert {'f13-prom','f13-loki'}<={d['uid'] for d in datasources},'Missing Grafana data sources'
wait(lambda:bool(json.loads(get('http://grafana:3000/api/search?type=dash-db',auth_header=auth))),'Grafana dashboard provisioning')
wait(lambda:any(float(x['value'][1])==1 for x in json.loads(get('http://grafana:3000/api/datasources/proxy/uid/f13-prom/api/v1/query?'+q,auth_header=auth))['data']['result']),'Grafana Prometheus query')
now=time.time_ns(); get('http://loki:3100/loki/api/v1/push',{'streams':[{'stream':{'service':'f13-final-smoke'},'values':[[str(now),'synthetic final rehearsal']]}]})
query=urllib.parse.urlencode({'query':'{service="f13-final-smoke"}','start':str(now-60_000_000_000),'end':str(now+60_000_000_000),'limit':10})
wait(lambda:bool(json.loads(get('http://grafana:3000/api/datasources/proxy/uid/f13-loki/loki/api/v1/query_range?'+query,auth_header=auth))['data']['result']),'Grafana Loki query')
start=dt.datetime.now(dt.timezone.utc); end=start+dt.timedelta(seconds=120)
get('http://alertmanager:9093/api/v2/alerts',[{'labels':{'alertname':'F13FinalSynthetic','severity':'info'},'annotations':{'summary':'Local disposable alert'},'startsAt':start.isoformat(),'endsAt':end.isoformat()}])
wait(lambda:any(x['labels'].get('alertname')=='F13FinalSynthetic' for x in json.loads(get('http://alertmanager:9093/api/v2/alerts'))),'Local Alertmanager API delivery')
print('MONITORING SMOKE PASSED',flush=True)
'''

def browser_python():
    candidates=[sys.executable,str(Path.home()/'.cache/codementor-ui-audit/venv/bin/python'),str(Path.home()/'.cache/codementor-ui-audit/venv/bin/python3')]
    for x in dict.fromkeys(candidates):
        if Path(x).is_file() and run([x,'-c','from playwright.sync_api import sync_playwright'],capture_output=True,check=False,timeout=15).returncode==0:return x
    raise Blocked('Playwright Python environment not found; use existing UI audit venv (no auto-install)')

def main():
    ap=argparse.ArgumentParser(description=__doc__);ap.add_argument('repo',type=Path);ap.add_argument('--resume',type=Path,help='Reuse successful candidate image scans from a prior final-batch report with the same commit');a=ap.parse_args();os.umask(0o077)
    root=a.repo.resolve();require((root/'backend/go.mod').is_file() and (root/'frontend/package.json').is_file(),'Wrong repository')
    require(STATE.is_dir() and not STATE.is_symlink() and STATE.stat().st_uid==os.getuid(),'Unsafe report directory')
    paths=['backend','ai-service','frontend','infrastructure/f13','execution-engine/v2']
    require(not run(['git','-C',str(root),'status','--porcelain','--untracked-files=normal','--',*paths],capture_output=True).stdout.strip(),'Commit or review relevant source changes first')
    head=run(['git','-C',str(root),'rev-parse','HEAD'],capture_output=True,text=True).stdout.strip();require(GITID.fullmatch(head),'Invalid source commit')
    stamp=dt.datetime.now(dt.timezone.utc).strftime('%Y%m%d%H%M%S%f');report=STATE/('final-batch-'+stamp);report.mkdir(mode=0o700)
    summary={'commit':head,'stages':{},'images':{},'release_gate':'BLOCKED','public_deployment':'NOT_RUN','scope':'isolated candidate validation; no production or staging service replaced'}
    resume=None
    if a.resume:
        p=a.resume.resolve();require(p.parent==STATE.resolve() and p.name.startswith('final-batch-'),'Invalid resume report');resume=read(p/'summary.json');require(resume['commit']==head,'Resume source commit differs')
    def save():write(report/'summary.json',summary)
    def stage(label,fn):
        note('\n=== '+label+' ===')
        try:r=fn();r=r if isinstance(r,dict) else {'status':'PASS'};r.setdefault('status','PASS')
        except Exception as e:r={'status':'BLOCKED' if isinstance(e,Blocked) else 'FAIL','reason':str(e) if isinstance(e,Blocked) else type(e).__name__};note(label+': inspect private report logs')
        summary['stages'][label]=r;note(label+': '+json.dumps(r));save();return r
    def candidate(label,fn):
        def work():
            # Reuse successful, identity-bound image scan only; never reuse failed/absent scanner evidence.
            if resume:
                old=resume.get('images',{}).get(label,{})
                if old.get('status')=='PASS' and ID.fullmatch(old.get('image_id','')):
                    try:
                        inspect(old['image_id']); rows=scan_findings(read(p/(label+'.json')),old['image_id']);require(not rows,'Prior candidate has findings')
                        shutil.copyfile(p/(label+'.json'),report/(label+'.json'))
                        if (p/(label+'.Dockerfile')).is_file():shutil.copyfile(p/(label+'.Dockerfile'),report/(label+'.Dockerfile'))
                        summary['images'][label]={**old,'reused_from':str(p)};return summary['images'][label]
                    except Exception:pass
            identity,meta=fn();info={'image_id':identity,**meta,'status':'SCAN_PENDING'};summary['images'][label]=info;save()
            try:info.update(scan(label,identity,report))
            except Exception as e:info.update(status='BLOCKED',reason=str(e) if isinstance(e,Blocked) else type(e).__name__)
            return info
        return stage(label,work)
    save()
    with tempfile.TemporaryDirectory(prefix='work-',dir=report) as tmp:
        work=Path(tmp);src=work/'source'
        # Snapshot only committed source. Nothing in current .env or dev DB is read.
        extract_git(root,head,['frontend','infrastructure/f13/observability'],src)
        ev=stage('app_evidence',lambda:verify_app_evidence(root,head))
        stage('private_runtime_pins',lambda:previous_runtime(root))
        # Preserve successful app build recipes and exact base arguments; candidate-only.
        shutil.copyfile(HERE/'recipes/backend.Dockerfile',report/'backend.Dockerfile');shutil.copyfile(HERE/'recipes/ai.Dockerfile',report/'ai.Dockerfile')
        if ev['status']=='PASS':
            summary['images']['backend']={'image_id':BE,'status':'PRIOR_PASS','base_args':{'GO_BASE':'golang@sha256:3b99e9aac875be108f84977411858dff8155b1ee26f154a4c025139f7b3353ff','ALPINE_BASE':'alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf'}}
            summary['images']['ai-service']={'image_id':AI,'status':'PRIOR_ROOTFS_PASS','base_args':{'UBUNTU_BASE':'ubuntu@sha256:168a88cc61bdd95c8f871e3903d4e0a525e340c2b28a70dadd6d1503ecc7c391'},'limitation':'No original image archive scan'}
            save()
        def postgres():
            inspect(OLD_PG)
            control=capture('run','--rm','--network=none','--read-only','--cap-drop=ALL','--security-opt=no-new-privileges=true','--entrypoint=/bin/sh',OLD_PG,'-c','cat "$(pg_config --sharedir)/extension/vector.control"')
            m=re.search(r"^default_version\s*=\s*'([0-9]+\.[0-9]+\.[0-9]+)'",control,re.M);require(m,'Could not identify existing pgvector extension version')
            ver=m.group(1);ctx=work/'pg-build';ctx.mkdir();clone=work/'pg-clone';sha=source_checkout('https://github.com/pgvector/pgvector.git','v'+ver,clone,report,'postgres');extract_git(clone,sha,['.'],ctx/'vector')
            b=pull('postgres:16.16-alpine3.24',report,'postgres');identity,tag=build('postgres',HERE/'recipes/postgres.Dockerfile',ctx,{'PG_BASE':b},report,stamp)
            return identity,{'tag':tag,'pgvector_version':ver,'upstream_commit':sha,'base':b}
        pg=candidate('postgres',postgres)
        def grafana():
            original=inspect(GRAF); user=original['Config'].get('User');require(user and re.fullmatch(r'472(?::[0-9]+)?',user),'Unexpected Grafana runtime user')
            config=(src/'infrastructure/f13/observability/grafana/provisioning/datasources/default.yml').read_text();require(not re.search(r'(?im)^\s*type\s*:\s*.*tempo',config),'Tempo configured; removal not allowed')
            # Scope also covers checked-in dashboard JSON. No removal from installed image.
            for f in (src/'infrastructure/f13/observability/grafana/dashboards').glob('*.json'):require('tempo' not in f.read_text().lower(),'Tempo dashboard dependency; removal blocked')
            alias='codementor-f13-final-base:grafana-'+stamp;docker('tag',GRAF,alias);require(inspect(alias)['Id']==GRAF,'Grafana base changed')
            ctx=work/'graf-build';ctx.mkdir();recipe=ctx/'Dockerfile';recipe.write_text((HERE/'recipes/grafana.Dockerfile').read_text().replace('USER 472\n','USER '+user+'\n'))
            try:identity,tag=build('grafana',recipe,ctx,{'GRAFANA_BASE':alias},report,stamp)
            finally:docker('image','rm',alias,capture_output=True,check=False)
            return identity,{'tag':tag,'base_image_id':GRAF,'change':'exclude unused bundled Tempo plugin in derived image only'}
        gr=candidate('grafana',grafana)
        def alertmanager():
            inspect(ALERT);clone=work/'am-clone';sha=source_checkout('https://github.com/prometheus/alertmanager.git','v0.35.1',clone,report,'alertmanager',ALERT_SHA)
            ctx=work/'am-build';ctx.mkdir();extract_git(clone,sha,['.'],ctx/'source')
            url='https://github.com/prometheus/alertmanager/releases/download/v0.35.1/alertmanager-web-ui-0.35.1.tar.gz';asset=ctx/'assets.tar.gz'
            with urllib.request.urlopen(url,timeout=60) as r,asset.open('wb') as f:
                content=r.read(10_000_001);require(len(content)<=10_000_000,'Unexpected UI archive size');f.write(content)
            require(digest(asset)==ALERT_UI_SHA,'Alertmanager official UI archive SHA256 mismatch')
            with tarfile.open(asset,'r:gz') as t:
                require(all(m.isdir() or m.isfile() for m in t.getmembers()),'Unexpected UI archive member');t.extractall(ctx/'source/ui/app',filter='data')
            require(all((ctx/'source/ui/app/dist'/name).is_dir() for name in ('elm','mantine')),'UI assets not present');asset.unlink();normalize(ctx/'source')
            go=pull('golang:1.27.5-alpine3.24',report,'alertmanager-go');alias='codementor-f13-final-base:alertmanager-'+stamp;docker('tag',ALERT,alias);require(inspect(alias)['Id']==ALERT,'Alertmanager base changed')
            try:identity,tag=build('alertmanager',HERE/'recipes/alertmanager.Dockerfile',ctx,{'GO_BASE':go,'ALERT_BASE':alias},report,stamp)
            finally:docker('image','rm',alias,capture_output=True,check=False)
            return identity,{'tag':tag,'base_image_id':ALERT,'builder':go,'upstream_commit':sha,'ui_sha256':ALERT_UI_SHA,'x/net':'v0.64.0'}
        am=candidate('alertmanager',alertmanager)
        def frontend():
            ctx=src/'frontend';node=pull('node:22-bookworm-slim',report,'frontend-node');nginx=pull('nginx:stable-alpine',report,'frontend-nginx');recipe=work/'frontend.Dockerfile'
            text=(ctx/'Dockerfile.f13').read_text();require(text.count('FROM node:22-bookworm-slim AS build')==1 and text.count('FROM nginx:stable-alpine')==1 and 'RUN apk upgrade --no-cache' in text,'Unexpected frontend recipe');recipe.write_text(text.replace('FROM node:22-bookworm-slim AS build','FROM '+node+' AS build').replace('FROM nginx:stable-alpine','FROM '+nginx));identity,tag=build('frontend',recipe,ctx,{},report,stamp)
            return identity,{'tag':tag,'bases':[node,nginx],'frontend_unit_typecheck_build':'PASS (Dockerfile npm run check completed)'}
        fe=candidate('frontend',frontend)
        # Prometheus/Loki: scan exact local images used for final stack, no pull if present.
        for label,ref in [('prometheus','prom/prometheus:v3.17.0'),('loki','grafana/loki:3.7.11')]:
            candidate(label,lambda ref=ref:(inspect(ref)['Id'],{'tag':ref}))
        # Use the new database if it built even with findings; fallback is explicit, local-only.
        pgid=summary['images'].get('postgres',{}).get('image_id') or OLD_PG
        stack=Scratch(work,report,stamp)
        def app():
            require(ev['status']=='PASS','Application evidence preflight blocked');require(ID.fullmatch(pgid),'No database candidate')
            net=stack.net('private');pwd=secrets.token_hex(32);url='postgres://codementor:'+pwd+'@postgres:5432/codementor_ai?sslmode=disable'
            stack.create('postgres',pgid,net,['--memory=768m','--shm-size=128m','--security-opt=no-new-privileges=true'],{'POSTGRES_USER':'codementor','POSTGRES_PASSWORD':pwd,'POSTGRES_DB':'codementor_ai'});stack.start('postgres');wait(lambda:pg_ready(stack),'fresh PostgreSQL TCP readiness')
            common={'DATABASE_URL':url,'APP_ENV':'production'}
            stack.create('migrate',BE,net,HARD+['--memory=256m'],common,'/usr/local/bin/migrate',['up']);stack.start('migrate',True)
            q=lambda sql:stack.cp('postgres','psql','-X','-Atq','-v','ON_ERROR_STOP=1','-U','codementor','-d','codementor_ai','-c',sql)
            require(q('SELECT max(version_id) FROM goose_db_version WHERE is_applied')=='14','Expected migration 14');require(q("SELECT '[1,2,3]'::vector <-> '[1,2,3]'::vector")=='0','pgvector distance failed');version=q("SELECT extversion FROM pg_extension WHERE extname='vector'")
            note('PASS: migration 14 and pgvector '+version)
            stack.create('ai-service',AI,net,HARD+['--memory=768m'],{**common,'LLM_ENABLED':'false','LLM_INTERNAL_TOKEN':'','GEMINI_API_KEY':'','GROQ_API_KEY':'','OLLAMA_MODEL':''});stack.start('ai-service')
            stack.create('backend',BE,net,HARD+['--memory=512m'],{**common,'PORT':'8080','AI_SERVICE_URL':'http://ai-service:8000','JWT_SECRET':secrets.token_hex(32),'LLM_INTERNAL_TOKEN':'','EXECUTION_DEV_ENABLED':'false','EXECUTION_GATEWAY_URL':'','EXECUTION_GATEWAY_TOKEN':'','EXECUTION_CA_B64':'','GITHUB_TOKEN_KEY':'','F13_METRICS_ENABLED':'true'});stack.start('backend')
            wait(lambda:stack.exec('backend','curl','-fsS','--max-time','4','http://127.0.0.1:8080/api/v1/ready',capture_output=True,check=False,timeout=8).returncode==0,'actual candidate backend and AI readiness')
            # No prior tests repeated unnecessarily: new DB compatibility and stack readiness are the new scope.
            for n in ('backend','ai-service'):
                info=json.loads(capture('inspect',stack.ids[n]))[0];require(info['Config']['User']=='10001:10001' and info['HostConfig']['ReadonlyRootfs'] and not info['HostConfig']['PortBindings'],'Hardening mismatch '+n)
            return {'status':'PASS','postgres_image':pgid,'pgvector_version':version,'fallback_database':pgid==OLD_PG,'private_net':net}
        try:
            aa=stage('candidate_application',app)
            if aa['status']!='PASS' and pgid!=OLD_PG and 'ai-service' not in stack.ids:
                # Continue browser/monitor testing with the known historical DB only if
                # the fresh candidate failed before AI startup. Keep the original failure.
                errors=stack.close();summary['stages']['candidate_cleanup']={'status':'FAIL' if errors else 'PASS','errors':errors};save()
                if not errors:
                    fallback_dir=report/'fallback-runtime';fallback_dir.mkdir(mode=0o700)
                    stack=Scratch(work,fallback_dir,stamp+'-fallback');pgid=OLD_PG
                    note('LOCAL DB FALLBACK: previous PostgreSQL candidate (not release clearance)')
                    aa=stage('fallback_application',app)
            if aa['status']=='PASS':
                stage('logical_backup_restore',lambda:restore(stack))
                def browser():
                    image=summary['images'].get('frontend',{}).get('image_id');require(image and ID.fullmatch(image),'Frontend build blocked')
                    ext=stack.net('edge',False);stack.create('edge',image,ext,HARD+['--memory=128m','-p','127.0.0.1::8080']);docker('network','connect',aa['private_net'],stack.ids['edge'],capture_output=True);stack.start('edge')
                    binding=capture('port',stack.ids['edge'],'8080/tcp');require(re.fullmatch(r'127\.0\.0\.1:[0-9]{1,5}',binding),'Unexpected edge binding');base='http://'+binding
                    wait(lambda:json.loads(http(base+'/api/v1/ready')[0])['status']=='ready','same-origin frontend and backend readiness')
                    raw,headers=http(base+'/');require(b'CodeMentor' in raw and any(k.lower()=='content-security-policy' for k in headers),'Missing frontend/security headers')
                    for path in ('/.env','/internal/llm/status','/metrics','/api/not-real'):http(base+path,404)
                    note('PASS: edge blocked private routes');py=browser_python()
                    with (report/'browser.log').open('wb') as f:run([py,'-B',str(HERE/'browser.py'),base,str(report)],stdout=f,stderr=subprocess.STDOUT,timeout=600)
                    result=read(report/'browser.json');require(result['status']=='PASS','Browser regression failed');return result
                stage('browser_e2e',browser)
                def monitor():
                    ids={k:summary['images'].get(k,{}).get('image_id') for k in ('grafana','alertmanager','prometheus','loki')}
                    fallbacks=[]
                    for name,old in (('grafana',GRAF),('alertmanager',ALERT)):
                        if not ids[name]: ids[name]=old;fallbacks.append(name)
                    require(all(v and ID.fullmatch(v) for v in ids.values()),'One or more monitoring images unavailable')
                    if fallbacks: note('LOCAL MONITOR FALLBACK: '+','.join(fallbacks)+' (not release clearance)')
                    net=aa['private_net'];conf=src/'infrastructure/f13/observability';mount=lambda p,d:'type=bind,src='+str(p)+',dst='+d+',readonly'
                    stack.create('alertmanager',ids['alertmanager'],net,['--memory=128m','--security-opt=no-new-privileges=true','--mount',mount(conf/'alertmanager.yml','/etc/alertmanager/alertmanager.yml')],cmd=['--config.file=/etc/alertmanager/alertmanager.yml','--storage.path=/alertmanager','--cluster.listen-address=']);stack.start('alertmanager')
                    stack.create('prometheus',ids['prometheus'],net,['--memory=384m','--security-opt=no-new-privileges=true','--mount',mount(conf/'prometheus.yml','/etc/prometheus/prometheus.yml'),'--mount',mount(conf/'rules.yml','/etc/prometheus/rules.yml')],cmd=['--config.file=/etc/prometheus/prometheus.yml','--storage.tsdb.path=/prometheus','--storage.tsdb.retention.time=1h']);stack.start('prometheus')
                    stack.create('loki',ids['loki'],net,['--memory=384m','--security-opt=no-new-privileges=true','--mount',mount(conf/'loki.yml','/etc/loki/config.yml')],cmd=['-config.file=/etc/loki/config.yml']);stack.start('loki')
                    secret=secrets.token_hex(24)
                    stack.create('grafana',ids['grafana'],net,['--memory=384m','--security-opt=no-new-privileges=true','--mount',mount(conf/'grafana/provisioning','/etc/grafana/provisioning'),'--mount',mount(conf/'grafana/dashboards','/var/lib/grafana/dashboards')],{'GF_SECURITY_ADMIN_PASSWORD':secret,'GF_USERS_ALLOW_SIGN_UP':'false','GF_AUTH_ANONYMOUS_ENABLED':'false','GF_ANALYTICS_REPORTING_ENABLED':'false','GF_ANALYTICS_CHECK_FOR_UPDATES':'false','GF_ANALYTICS_CHECK_FOR_PLUGIN_UPDATES':'false','GF_PLUGINS_PREINSTALL_DISABLED':'true'});stack.start('grafana')
                    with (report/'monitor-smoke.log').open('wb') as f:docker('exec','-i',stack.ids['ai-service'],'python','-c',MONITOR_PROBE,input=secret.encode(),stdout=f,stderr=subprocess.STDOUT,timeout=500)
                    return {'status':'PASS','images':ids,'fallbacks':fallbacks,'scope':'local Prometheus scrape, Grafana data source queries and Alertmanager API; no external notification'}
                stage('monitoring_e2e',monitor)
            else:
                for label in ('logical_backup_restore','browser_e2e','monitoring_e2e'):summary['stages'][label]={'status':'BLOCKED','reason':'candidate application not ready'}
        finally:
            errors=stack.close();summary['stages']['cleanup']={'status':'FAIL' if errors else 'PASS','errors':errors};save()
    # Report accurate distinctions: local tests vs scan coverage vs public release.
    required=('app_evidence','private_runtime_pins','candidate_application','logical_backup_restore','browser_e2e','monitoring_e2e','cleanup')
    local=all(summary['stages'].get(k,{}).get('status')=='PASS' for k in required) and not summary['stages'].get('candidate_application',{}).get('fallback_database',True) and not summary['stages'].get('monitoring_e2e',{}).get('fallbacks',[]) 
    image_names=('postgres','grafana','alertmanager','frontend','prometheus','loki')
    clean=all(summary['images'].get(k,{}).get('status')=='PASS' for k in image_names) and ev['status']=='PASS'
    summary['local_regression']='PASS' if local else 'REVIEW_REQUIRED';summary['candidate_scan_gate']='PASS_WITH_DOCUMENTED_ROOTFS_LIMITATION' if clean else 'BLOCKED'
    summary['public_blockers']=['AI original image archive scan unavailable (rootfs evidence is not full image evidence)','Live AI/RAG provider workflows and GitHub external workflows not exercised in this batch','Public hosting, DNS/TLS, secret management, production database migration, CI verification and release approval not configured','Local candidate images are not published or deployed']
    if not clean:summary['public_blockers'].append('Unresolved or unverified candidate vulnerability scans')
    if not local:summary['public_blockers'].append('Local final regression incomplete')
    save();write(report/'candidate-images.json',{'commit':head,'images':summary['images'],'promotion':'NOT_PERFORMED'})
    note('\nFINAL BATCH RESULT: '+json.dumps({'local_regression':summary['local_regression'],'candidate_scan_gate':summary['candidate_scan_gate'],'stages':{k:v['status'] for k,v in summary['stages'].items()},'image_status':{k:v['status'] for k,v in summary['images'].items()},'public_release':'BLOCKED','report':str(report)}))
    return 0 if local and clean else 1
if __name__=='__main__':
    try:raise SystemExit(main())
    except Blocked as e:note('BLOCKED: '+str(e));raise SystemExit(1)
    except (OSError,ValueError,subprocess.SubprocessError) as e:note('BLOCKED: '+type(e).__name__);raise SystemExit(1)
