"""Read prior private reports; no image pull, waiver or security gate change."""
import argparse, collections, csv, json, os, re
from pathlib import Path

def rows(data):
    results=data.get('Results')
    if not isinstance(results,list) or not results: raise ValueError('missing scan results')
    return [v for r in results for v in (r.get('Vulnerabilities') or []) if v.get('Severity') in ('HIGH','CRITICAL')]

def main():
    p=argparse.ArgumentParser(); p.add_argument('report',type=Path); a=p.parse_args()
    os.umask(0o077)
    root=a.report.resolve(); summary=json.loads((root/'summary.json').read_text())
    if not root.name.startswith('image-review-'): raise SystemExit('Supply candidate image review directory')
    combined=[]; missing=[]
    for name,s in sorted(summary.items()):
        if not re.fullmatch('[a-z0-9-]+',name): raise ValueError('bad label')
        try:
            d=json.loads((root/(name+'.json')).read_text()); findings=rows(d)
            if d.get('Metadata',{}).get('ImageID') and d['Metadata']['ImageID']!=s.get('id'): raise ValueError('image identity mismatch')
            if s.get('status') not in ('PASS','FINDINGS') or len(findings)!=s.get('high',0)+s.get('critical',0): raise ValueError('summary mismatch')
            print(name,json.dumps({'high':sum(v['Severity']=='HIGH' for v in findings),'critical':sum(v['Severity']=='CRITICAL' for v in findings),'fix_listed':sum(bool(v.get('FixedVersion')) for v in findings),'no_fix_listed':sum(not v.get('FixedVersion') for v in findings)}))
            for v in findings:
                combined.append([name,s.get('id',''),v.get('Severity',''),v.get('VulnerabilityID',''),v.get('PkgName',''),v.get('InstalledVersion',''),v.get('FixedVersion',''),v.get('Status',''), 'PATCH_CANDIDATE' if v.get('FixedVersion') else 'VENDOR_OR_APPLICABILITY_REVIEW'])
        except (OSError,ValueError,KeyError) as e: missing.append(name); print('BLOCKED:',name,type(e).__name__)
    dest=root/'triage.tsv'
    if dest.is_symlink(): raise ValueError('unsafe output')
    with dest.open('w') as f:
        w=csv.writer(f,delimiter='\t'); w.writerow(['image','image_id','severity','advisory','package','installed','fixed','vendor_status','action']); w.writerows(sorted(combined,key=lambda r:(not r[6],r[2]!='CRITICAL',r[0],r[3])))
    print('TRIAGE:',json.dumps({'findings':len(combined),'fix_listed':sum(bool(r[6]) for r in combined),'no_fix_listed':sum(not r[6] for r in combined),'missing':missing,'report':str(dest),'release_gate':'BLOCKED' if combined or missing else 'review required; not deployment approval'}))
    return 1 if missing else 0
if __name__=='__main__': raise SystemExit(main())
