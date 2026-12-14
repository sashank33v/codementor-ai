"""Verify actual local timer ingestion and explicit scheduled backup service invocation."""
import hashlib, json, subprocess, time, urllib.parse
from pathlib import Path
import ops

def main():
    ops.private_state(); ops.staging.private_state(); ops.staging.validate_config()
    for timer in ('codementor-f13-log-shipper.timer','codementor-f13-staging-backup.timer'):
        subprocess.run(['systemctl','--user','is-active','--quiet',timer],check=True,timeout=10)
    start=time.time_ns()
    status,_,_=ops.staging.request('/api/v1/health'); ops.require(status==200,'Staging health failed')
    q='http://127.0.0.1:9191/loki/api/v1/query_range?'+urllib.parse.urlencode({'query':'{service="codementor-backend",environment="staging",collector="scheduled"} | json | route="/api/v1/health"','start':str(start),'limit':20})
    ops.wait(lambda: any(r.get('values') for r in json.loads(ops.get(q))['data']['result']),'New health log delivered by scheduled collector',timeout=90)
    base=ops.STATE/'backups'; previous=set(base.glob('backup-*'))
    subprocess.run(['systemctl','--user','start','codementor-f13-staging-backup.service'],check=True,timeout=1200)
    new=sorted(set(base.glob('backup-*'))-previous)
    ops.require(len(new)==1,'Expected one new scheduled-service backup')
    p=new[0]; data=json.loads((p/'verified.json').read_text())
    with (p/'staging.pgcustom').open('rb') as f: digest=hashlib.file_digest(f,'sha256').hexdigest()
    ops.require(digest==data['sha256'],'Backup checksum mismatch')
    print('PASS: backup service invocation and new verified checksum',p.name)
    print('SCHEDULED OPS PASSED (timer active; daily trigger not observed)')
if __name__=='__main__': main()
