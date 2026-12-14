#!/usr/bin/env python3
"""Candidate-only package patch and scan; never deploy or waive findings."""
import argparse
import datetime as dt
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

DOCKER = ['docker', '--host=unix:///var/run/docker.sock']
ENV = {k:v for k,v in os.environ.items() if not k.startswith(('DOCKER_', 'TRIVY_'))}
ENV['DOCKER_HOST'] = 'unix:///var/run/docker.sock'
ID_RE = re.compile(r'sha256:[0-9a-f]{64}')
# Only these preselected local images; no implicit upstream tag upgrades.
TARGETS = ('runtime-python','runtime-javascript','postgres','grafana')
UPGRADE = {
    'apt': 'apt-get update && DEBIAN_FRONTEND=noninteractive apt-get upgrade -y && rm -rf /var/lib/apt/lists/*',
    'apk': 'apk upgrade --no-cache',
}

def run(args, timeout=60, **kw):
    return subprocess.run(args, timeout=timeout, env=ENV, **kw)

def inspect(ref):
    d=json.loads(run(DOCKER+['image','inspect',ref],check=True,capture_output=True).stdout)[0]
    if not ID_RE.fullmatch(d['Id']) or (d['Os'],d['Architecture'])!=('linux','amd64'):
        raise ValueError('Invalid image identity/platform')
    return d

def vulnerabilities(data, identity):
    if data.get('Metadata',{}).get('ImageID') != identity:
        raise ValueError('Scan identity missing or mismatch')
    result=data.get('Results')
    if not isinstance(result,list) or not result: raise ValueError('Missing scan results')
    return [(r,v) for r in result for v in r.get('Vulnerabilities') or [] if v.get('Severity') in ('HIGH','CRITICAL')]

def count(rows):
    return dict(high=sum(v['Severity']=='HIGH' for _,v in rows),critical=sum(v['Severity']=='CRITICAL' for _,v in rows),fix_listed=sum(bool(v.get('FixedVersion')) for _,v in rows),no_fix_listed=sum(not v.get('FixedVersion') for _,v in rows))

def scan(identity, label, report):
    with (report/(label+'.json')).open('wb') as out,(report/(label+'.scan.log')).open('wb') as err:
        p=run(['trivy','image','--image-src','docker','--scanners','vuln','--severity','HIGH,CRITICAL','--exit-code','1','--format','json','--timeout','8m',identity],stdout=out,stderr=err,timeout=600)
    rows=vulnerabilities(json.loads((report/(label+'.json')).read_text()),identity)
    if p.returncode != (1 if rows else 0): raise RuntimeError('Scanner exit inconsistent with findings')
    return rows

def recipe(base_tag, manager, user):
    if manager not in UPGRADE or not re.fullmatch(r'codementor-f13-security-base:[a-z0-9-]+',base_tag): raise ValueError('Invalid build policy')
    if not isinstance(user,str) or (user and not re.fullmatch(r'[A-Za-z0-9_.-]+(?::[A-Za-z0-9_.-]+)?',user)): raise ValueError('Unsupported image user')
    return 'FROM '+base_tag+'\nUSER 0\nRUN '+UPGRADE[manager]+'\nUSER '+(user or '0')+'\n'

def metadata_matches(before, after):
    # Original image user (empty implies root) and service launch settings preserved.
    a,b=before['Config'],after['Config']
    return (a.get('User') or '0')==(b.get('User') or '0') and all(a.get(k)==b.get(k) for k in ('Entrypoint','Cmd','Env','WorkingDir','ExposedPorts','Volumes','Healthcheck','StopSignal'))

def patch_image(name, identity, stamp, report):
    before=inspect(identity)
    # Fixed trusted operator probe of the image, no mounts/network/secrets.
    probe=run(DOCKER+['run','--rm','--pull=never','--network=none','--read-only','--cap-drop=ALL','--security-opt=no-new-privileges=true','--memory=128m','--cpus=1','--pids-limit=32','--user=0','--entrypoint=/bin/sh',identity,'-c','if command -v apt-get >/dev/null; then echo apt; elif command -v apk >/dev/null; then echo apk; else exit 2; fi'],capture_output=True,check=True,timeout=30)
    manager=probe.stdout.decode().strip()
    base='codementor-f13-security-base:'+name+'-'+stamp
    tag='codementor-f13-security-candidate:'+name+'-'+stamp
    run(DOCKER+['tag',identity,base],check=True)
    try:
        if inspect(base)['Id']!=identity: raise ValueError('Base mismatch')
        df=recipe(base,manager,before['Config'].get('User') or '')
        (report/(name+'.Dockerfile')).write_text(df)
        with tempfile.TemporaryDirectory(prefix='cm-security-') as ctx,(report/(name+'.build.log')).open('wb') as log:
            run(DOCKER+['build','--platform=linux/amd64','--pull=false','--no-cache','-t',tag,'-f','-',ctx],input=df.encode(),stdout=log,stderr=subprocess.STDOUT,check=True,timeout=1200)
        after=inspect(tag)
        if inspect(base)['Id']!=identity or not metadata_matches(before,after): raise RuntimeError('Base or runtime metadata changed')
        rows=scan(after['Id'],name,report)
        return {'status':'PASS' if not rows else 'FINDINGS','base_id':identity,'image_id':after['Id'],'tag':tag,**count(rows)},rows
    finally:
        # Remove only this temporary tag; never force-delete images or prune.
        run(DOCKER+['image','rm',base],capture_output=True,timeout=30)

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument('review',type=Path); p.add_argument('go_report',type=Path); a=p.parse_args()
    os.umask(0o077)
    review=a.review.resolve(); go=a.go_report.resolve()
    root=Path.home()/'.codementor-f13-ops'
    if root.is_symlink() or not root.is_dir() or root.stat().st_uid!=os.getuid(): raise SystemExit('Unsafe private report directory')
    if review.parent!=root.resolve() or go.parent!=root.resolve(): raise SystemExit('Use existing private report directories')
    original=json.loads((review/'summary.json').read_text())
    stamp=dt.datetime.now(dt.timezone.utc).strftime('%Y%m%dT%H%M%S%fZ').lower()
    report=root/('security-remediation-'+stamp); report.mkdir(mode=0o700)
    summary={}; remaining=[]
    def remember(label,rows):
        for r,v in rows:
            remaining.append({'image':label,'target':r.get('Target'),'class':r.get('Class'),'type':r.get('Type'),'severity':v.get('Severity'),'id':v.get('VulnerabilityID'),'package':v.get('PkgName'),'installed':v.get('InstalledVersion'),'fixed':v.get('FixedVersion'),'vendor_status':v.get('Status'),'url':v.get('PrimaryURL')})
    def prior(label):
        s=original[label]; identity=s['id']
        if not ID_RE.fullmatch(identity): raise ValueError('Invalid prior identity')
        rows=vulnerabilities(json.loads((review/(label+'.json')).read_text()),identity)
        if len(rows)!=s['high']+s['critical']: raise ValueError('Prior scan count mismatch')
        return identity,rows
    def record(label, fn):
        print('CHECK:',label,flush=True)
        try:
            summary[label],rows=fn(); remember(label,rows)
        except (OSError,ValueError,KeyError,RuntimeError,subprocess.SubprocessError) as e:
            summary[label]={'status':'BLOCKED','reason':type(e).__name__}
        print(label,json.dumps(summary[label]),flush=True)
        (report/'summary.json').write_text(json.dumps(summary,indent=2)+'\n')
    for label in TARGETS:
        def patch(label=label):
            identity,rows=prior(label)
            result,new=patch_image(label,identity,stamp,report)
            result['before']=count(rows)
            return result,new
        record(label,patch)
    # Compare with the original locked JavaScript image and original Grafana image, if still local.
    lock=json.loads((Path(__file__).resolve().parents[2]/'execution-engine/v2/images.lock.json').read_text())
    for label,ref in [('runtime-javascript-original',lock['images']['javascript']['image']),('grafana-original','grafana/grafana:13.4.0-ubuntu')]:
        def old(label=label,ref=ref):
            identity=inspect(ref)['Id']; rows=scan(identity,label+'-before',report)
            result,new=patch_image(label,identity,stamp,report); result['before']=count(rows)
            return result,new
        record(label,old)
    # Reuse historical results, not fresh scans, for components whose candidate had no listed OS fix.
    for label in ('backend','ai-service','frontend','alertmanager'):
        def reuse(label=label):
            identity,rows=prior(label)
            return {'status':'PRIOR_FINDINGS' if rows else 'PRIOR_PASS','image_id':identity,**count(rows),'note':'Historical candidate scan only; not current running image'},rows
        record(label,reuse)
    def reuse_go():
        identity=(go/'image-id.txt').read_text().strip()
        if not ID_RE.fullmatch(identity): raise ValueError('Invalid Go ID')
        rows=vulnerabilities(json.loads((go/'scan.json').read_text()),identity)
        return {'status':'PRIOR_FINDINGS' if rows else 'PRIOR_PASS','image_id':identity,**count(rows)},rows
    record('runtime-go-cached',reuse_go)
    # Alternate image results are not additive; avoid misleading fleet totals.
    (report/'remaining.json').write_text(json.dumps(remaining,indent=2)+'\n')
    critical=[{k:r[k] for k in ('image','id','package','installed','fixed','vendor_status')} for r in remaining if r['severity']=='CRITICAL']
    print('CRITICAL REVIEW:',json.dumps(critical),flush=True)
    # Alertmanager binary dependency details for targeted next decision; no fake OS fix.
    print('ALERTMANAGER REVIEW:',json.dumps([r for r in remaining if r['image']=='alertmanager']),flush=True)
    print('SECURITY REMEDIATION RESULT:',json.dumps({'candidates':{k:v['status'] for k,v in summary.items()},'report':str(report),'release_gate':'BLOCKED','note':'candidate scans only; no runtime changes; alternates not additive'}),flush=True)
    return 1 if any(v['status']=='BLOCKED' for v in summary.values()) else 0
if __name__=='__main__': raise SystemExit(main())
