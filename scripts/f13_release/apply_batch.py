#!/usr/bin/env python3
"""Install only the additive F13 release toolkit; never overwrite differing files."""
import os, sys, tempfile
from pathlib import Path
HERE=Path(__file__).resolve().parent
FILES=['README.md','run.sh','run.py','browser.py','apply_batch.py','test_final_batch.py','recipes/backend.Dockerfile','recipes/ai.Dockerfile','recipes/postgres.Dockerfile','recipes/grafana.Dockerfile','recipes/alertmanager.Dockerfile']
def install(root):
    root=Path(root).resolve()
    if not (root/'backend/go.mod').is_file() or not (root/'frontend/package.json').is_file():raise SystemExit('Wrong repository')
    target=root/'scripts/f13_release'
    if HERE==target:return target
    for rel in FILES:
        dest=target/rel; src=HERE/rel
        if not src.is_file() or src.is_symlink():raise SystemExit('Missing batch source: '+rel)
        for p in (dest,*dest.parents):
            if p==root:break
            if p.is_symlink():raise SystemExit('Refusing symlink: '+str(p))
        if dest.exists() and (not dest.is_file() or dest.read_bytes()!=src.read_bytes()):raise SystemExit('Conflicting existing file: '+str(dest))
    for rel in FILES:
        dest=target/rel
        if not dest.exists():
            dest.parent.mkdir(parents=True,exist_ok=True)
            with tempfile.NamedTemporaryFile(dir=dest.parent,delete=False) as f:
                f.write((HERE/rel).read_bytes());temp=Path(f.name)
            temp.chmod(0o644);os.replace(temp,dest)
    print('PASS: additive release toolkit installed at scripts/f13_release (no runtime config changed)',flush=True)
    return target
if __name__=='__main__':
    if len(sys.argv)!=2:raise SystemExit('Usage: apply_batch.py REPO')
    install(sys.argv[1])
