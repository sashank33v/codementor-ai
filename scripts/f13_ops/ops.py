#!/usr/bin/env python3
"""Local-only F13 operations rehearsal. No production changes or credential output."""
import argparse
import datetime as dt
import fcntl
import hashlib
import json
import math
import os
from pathlib import Path
import re
import secrets
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor

ROOT = Path(__file__).resolve().parents[2]
OBS = ROOT/'infrastructure/f13/observability'
sys.path.insert(0, str(ROOT/'scripts'))
import f13_staging as staging
STATE = Path.home()/'.codementor-f13-ops'
VM = 'codementor-executor-v2'
DOCKER = ['docker','--host','unix:///var/run/docker.sock']
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs): return None
OPENER = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())

def require(ok, msg):
    if not ok: raise RuntimeError(msg)

def cmd(args, timeout=120, **kw):
    return subprocess.run(args,cwd=ROOT,check=True,timeout=timeout,**kw)

def private_state():
    os.umask(0o077)
    require(not STATE.is_symlink(),'Unsafe ops directory')
    STATE.mkdir(mode=0o700,exist_ok=True)
    require(STATE.is_dir() and STATE.stat().st_uid==os.getuid(),'Unexpected state owner')
    STATE.chmod(0o700)
    env=STATE/'monitor.env'
    if not env.exists():
        with os.fdopen(os.open(env,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600),'w') as f:
            f.write('F13_GRAFANA_PASSWORD='+secrets.token_hex(24)+'\n')
    require(not env.is_symlink() and env.is_file() and env.stat().st_uid==os.getuid() and env.stat().st_mode & 0o777==0o600,'Unsafe monitoring env')
    require(re.fullmatch(r'F13_GRAFANA_PASSWORD=[0-9a-f]{48}\n',env.read_text()),'Unexpected monitoring env')

def compose(*args, **kw):
    env={k:v for k,v in os.environ.items() if not k.startswith(('COMPOSE_','DOCKER_','F13_'))}
    return cmd(DOCKER+['compose','-p','codementor-f13-observability','--env-file',str(STATE/'monitor.env'),'-f',str(OBS/'compose.yaml'),*args],env=env,**kw)

def get(url, body=None):
    req=urllib.request.Request(url,data=None if body is None else json.dumps(body).encode(),headers={'Content-Type':'application/json'})
    with OPENER.open(req,timeout=8) as res:
        data=res.read(2_000_001); require(len(data)<=2_000_000,'Oversize response'); return data

def query(q):
    data=json.loads(get('http://127.0.0.1:9190/api/v1/query?'+urllib.parse.urlencode({'query':q})))
    require(data['status']=='success','Prometheus query failed'); return data['data']['result']

def wait(check, label, timeout=150):
    end=time.monotonic()+timeout
    while time.monotonic()<end:
        try:
            if check(): print('PASS:',label,flush=True); return
        except (OSError,ValueError,KeyError,RuntimeError): pass
        time.sleep(3)
    raise RuntimeError('Timed out: '+label)

def obs_start():
    staging.private_state(); staging.validate_config()
    require(staging.request('/api/v1/ready')[0]==200,'Start isolated staging first')
    mem=Path('/proc/meminfo').read_text(); m=re.search(r'^MemAvailable:\s+(\d+)',mem,re.M)
    require(m and int(m[1])>=1536*1024,'Host memory headroom below 1.5 GiB; stop nonessential workloads first')
    cfg=json.loads(compose('config','--format','json',capture_output=True,text=True).stdout)
    require(set(cfg['services'])=={'prometheus','grafana','loki','alertmanager'},'Unexpected monitoring services')
    for s in cfg['services'].values():
        require(all(p.get('host_ip')=='127.0.0.1' for p in s.get('ports',[])),'Monitoring port not loopback')
        require(not s.get('privileged') and not s.get('network_mode'),'Unsafe monitoring service')
    compose('pull',timeout=900)
    compose('up','-d',timeout=180)
    compose('exec','-T','prometheus','promtool','check','config','/etc/prometheus/prometheus.yml')
    compose('exec','-T','prometheus','promtool','test','rules','/etc/prometheus/rules-test.yml')
    wait(lambda: bool(get('http://127.0.0.1:9192/api/health')),'Grafana reachable')
    wait(lambda: bool(get('http://127.0.0.1:9191/ready')),'Loki ready')
    wait(lambda: bool(get('http://127.0.0.1:9193/-/ready')),'Alertmanager ready')
    wait(lambda: any(float(r['value'][1])==1 for r in query('up{job="codementor-backend"}')),'Backend metrics scrape UP')
    status,_,_=staging.request('/metrics'); require(status==404,'Metrics exposed through staging edge')
    print('PASS: metrics blocked at public-facing staging edge')
    print('Grafana login: admin; password file:',STATE/'monitor.env')

def traffic():
    routes=('/api/v1/health','/api/v1/ready','/api/not-real')
    def one(i):
        path=routes[i%len(routes)]; start=time.monotonic()
        try: status,_,_=staging.request(path); ok=status==(404 if i%3==2 else 200)
        except Exception: ok=False; status=0
        return {'ms':round((time.monotonic()-start)*1000,2),'ok':ok,'status':status}
    with ThreadPoolExecutor(max_workers=4) as pool: rows=list(pool.map(one,range(60)))
    values=sorted(x['ms'] for x in rows)
    report={'requests':60,'concurrency':4,'failures':sum(not x['ok'] for x in rows),'p50_ms':values[math.ceil(60*.5)-1],'p95_ms':values[math.ceil(60*.95)-1],'max_ms':values[-1],'scope':'local health/readiness/expected 404 only'}
    print(json.dumps(report),flush=True); require(report['failures']==0,'Staging HTTP load failures'); return report

def collect_logs():
    # Docker logs are read by the existing host operator only. No socket is mounted in monitoring services.
    raw=staging.compose('logs','--no-color','--no-log-prefix','--since','120s','--tail','500','backend',capture_output=True,text=True).stdout
    rows=[]
    for line in raw.splitlines():
        try: item=json.loads(line)
        except ValueError: continue
        if not isinstance(item,dict) or set(item)!={'event','method','route','status','duration_ms'} or item['event']!='f13_http': continue
        if item['method'] not in {'GET','POST','PUT','PATCH','DELETE','OPTIONS','HEAD','OTHER'}: continue
        if not isinstance(item['route'],str) or not re.fullmatch(r'(?:unmatched|/[A-Za-z0-9_/:.*-]{0,180})',item['route']): continue
        if type(item['status']) is not int or not 100<=item['status']<=599 or type(item['duration_ms']) not in (int,float) or not math.isfinite(item['duration_ms']) or item['duration_ms']<0: continue
        rows.append([str(time.time_ns()+len(rows)),json.dumps(item,separators=(',',':'))])
    require(rows,'No sanitized backend logs found; generate traffic first')
    get('http://127.0.0.1:9191/loki/api/v1/push',{'streams':[{'stream':{'service':'codementor-backend','environment':'staging'},'values':rows}]})
    url='http://127.0.0.1:9191/loki/api/v1/query_range?'+urllib.parse.urlencode({'query':'{service="codementor-backend",environment="staging"}','limit':10,'start':str(time.time_ns()-300_000_000_000)})
    wait(lambda: bool(json.loads(get(url))['data']['result']),'Sanitized request logs queryable in Loki',timeout=45)
    print('PASS: imported',len(rows),'sanitized log rows (manual bounded snapshot; may duplicate on repeat)')

def obs_test():
    traffic()
    wait(lambda: bool(query('sum(codementor_http_requests_total)')),'HTTP request counter populated',timeout=60)
    wait(lambda: bool(query('sum(codementor_http_request_duration_seconds_count)')),'Latency histogram populated',timeout=60)
    collect_logs()
    # Test delivery to local Alertmanager, not external email or rule firing.
    stamp=dt.datetime.now(dt.timezone.utc); end=stamp+dt.timedelta(seconds=90)
    get('http://127.0.0.1:9193/api/v2/alerts',[{'labels':{'alertname':'CodeMentorOpsSmoke','severity':'info'},'annotations':{'summary':'Disposable local alert delivery check'},'startsAt':stamp.isoformat(),'endsAt':end.isoformat()}])
    wait(lambda: any(a.get('labels',{}).get('alertname')=='CodeMentorOpsSmoke' for a in json.loads(get('http://127.0.0.1:9193/api/v2/alerts'))),'Local Alertmanager API delivery',timeout=30)

def backup():
    staging.private_state(); staging.validate_config()
    base=STATE/'backups'; require(not base.is_symlink(),'Unsafe backup directory'); base.mkdir(mode=0o700,exist_ok=True)
    stamp=dt.datetime.now(dt.timezone.utc).strftime('%Y%m%dT%H%M%S%fZ'); dest=base/('backup-'+stamp); dest.mkdir(mode=0o700)
    info=staging.backup_restore(dest)
    (dest/'verified.json').write_text(json.dumps(info,indent=2)+'\n')
    # Delete only verified backups from this directory, older than 7 days, keeping at least 3.
    dirs=sorted([p for p in base.iterdir() if re.fullmatch(r'backup-\d{8}T\d{12}Z',p.name) and p.is_dir() and not p.is_symlink() and (p/'verified.json').is_file() and not (p/'verified.json').is_symlink() and (p/'staging.pgcustom').is_file() and not (p/'staging.pgcustom').is_symlink()],reverse=True)
    for p in dirs[3:]:
        created=dt.datetime.strptime(p.name,'backup-%Y%m%dT%H%M%S%fZ').replace(tzinfo=dt.timezone.utc)
        if dt.datetime.now(dt.timezone.utc)-created>dt.timedelta(days=7) and set(x.name for x in p.iterdir())=={'verified.json','staging.pgcustom'}:
            (p/'verified.json').unlink(); (p/'staging.pgcustom').unlink(); p.rmdir()
    print('PASS: isolated backup, checksum and restore',json.dumps(info),flush=True)
    print('Private backup:',dest)

def bench():
    root=ROOT/'execution-engine/v2'
    stage=cmd(['multipass','exec',VM,'--','mktemp','-d','/home/ubuntu/codementor-v2-bench.XXXXXXXX'],capture_output=True,text=True).stdout.strip()
    require(re.fullmatch(r'/home/ubuntu/codementor-v2-bench\.[A-Za-z0-9]+',stage),'Invalid VM staging path')
    try:
        for name in ['images.lock.json','worker.py','lifecycle.py','benchmark.py']:
            cmd(['multipass','transfer',str(root/name),f'{VM}:{stage}/{name}'])
        cmd(['multipass','exec',VM,'--','sudo','flock','-n','/run/lock/codementor-v2-poc.lock','python3','-B',stage+'/benchmark.py'],timeout=240)
    finally: cmd(['multipass','exec',VM,'--','rm','-rf','--',stage])

def scan():
    report=STATE/('scan-'+dt.datetime.now(dt.timezone.utc).strftime('%Y%m%dT%H%M%S%fZ')); report.mkdir(mode=0o700)
    lock=json.loads((ROOT/'execution-engine/v2/images.lock.json').read_text())
    results={}
    def run(name,args,cwd=ROOT,timeout=600):
        if shutil.which(args[0]) is None:
            results[name]='BLOCKED: tool missing'; return
        try:
            with (report/(name+'.log')).open('x') as f:
                env={k:v for k,v in os.environ.items() if not k.startswith(('DOCKER_','TRIVY_'))}
                env['DOCKER_HOST']='unix:///var/run/docker.sock'
                p=subprocess.run(args,cwd=cwd,stdout=f,stderr=subprocess.STDOUT,timeout=timeout,env=env)
            results[name]='PASS' if p.returncode==0 else 'REVIEW REQUIRED: nonzero exit '+str(p.returncode)
        except (OSError,subprocess.TimeoutExpired): results[name]='BLOCKED: tool failed or timed out'
    for lang, cfg in lock['images'].items():
        run('runtime-'+lang,['trivy','image','--image-src','remote','--scanners','vuln','--severity','HIGH,CRITICAL','--exit-code','1','--format','json','--timeout','8m',cfg['image']])
    for name in ['codementor-f13-backend:local','codementor-f13-ai:local','codementor-f13-edge:local','pgvector/pgvector:pg16','prom/prometheus:v3.17.0','prom/alertmanager:v0.35.1','grafana/loki:3.7.11','grafana/grafana:13.4.0-ubuntu']:
        run(name.split(':')[0].replace('/','-'),['trivy','image','--image-src','docker','--scanners','vuln','--severity','HIGH,CRITICAL','--exit-code','1','--format','json','--timeout','8m',name])
    run('go',['govulncheck','./...'],ROOT/'backend')
    run('npm',['npm','audit','--audit-level=high','--json'],ROOT/'frontend')
    run('python',['pip-audit','-r','requirements.txt','-r','requirements-rag.txt','--format','json'],ROOT/'ai-service')
    (report/'summary.json').write_text(json.dumps(results,indent=2)+'\n'); print(json.dumps(results,indent=2)); print('Private scan report:',report)
    require(all(v=='PASS' for v in results.values()),'Security scan gate blocked: review missing tools, findings or scanner errors')

def main():
    p=argparse.ArgumentParser(); p.add_argument('action',choices=['start','test','logs','backup','bench','scan','all','stop']); a=p.parse_args(); private_state()
    with os.fdopen(os.open(STATE/'ops.lock',os.O_CREAT|os.O_RDWR|os.O_NOFOLLOW,0o600),'w') as lock:
        fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
        actions={'start':obs_start,'test':obs_test,'logs':collect_logs,'backup':backup,'bench':bench,'scan':scan,'stop':lambda:compose('down')}
        if a.action!='all': actions[a.action](); return
        failures=[]
        for name in ['start','test','backup','bench','scan']:
            try: actions[name]()
            except Exception as e:
                print('BLOCKED/FAIL:',name,str(e) if type(e) is RuntimeError else type(e).__name__,flush=True); failures.append(name)
        print('OPS RESULT:',json.dumps({'failed_or_blocked':failures,'scope':'isolated local rehearsal only'})); require(not failures,'Review failed or blocked checks')
if __name__=='__main__':
    try: main()
    except (RuntimeError,OSError,subprocess.SubprocessError) as e:
        # Do not print subprocess command or captured credentials.
        print('FAIL:',str(e) if type(e) is RuntimeError else type(e).__name__,file=sys.stderr); raise SystemExit(1)
