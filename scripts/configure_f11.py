"""Explicit operator action: add only the F11 encryption key; never print it."""
from pathlib import Path
import os, re, secrets, tempfile, subprocess
p=Path(__file__).resolve().parents[1]/'infrastructure/.env'
if not p.is_file() or p.is_symlink():raise SystemExit('STOP: expected existing regular infrastructure/.env')
if subprocess.run(['git','-C',str(p.parents[1]),'check-ignore','-q','infrastructure/.env']).returncode != 0:raise SystemExit('STOP: actual .env must be gitignored before storing a secret')
s=p.read_text();lines=re.findall(r'^\s*(?:export\s+)?GITHUB_TOKEN_KEY\s*=\s*(.*?)\s*$',s,re.M)
if len(lines)>1:raise SystemExit('STOP: duplicate GITHUB_TOKEN_KEY entries')
if lines:
    if not re.fullmatch(r'[0-9a-fA-F]{64}',lines[0]):raise SystemExit('STOP: invalid existing key; do not rotate a key with encrypted credentials')
    print('PASS: existing F11 key preserved');raise SystemExit(0)
fd,name=tempfile.mkstemp(prefix='.f11-key-',dir=p.parent)
try:
    with os.fdopen(fd,'w') as f:f.write(s.rstrip('\n')+'\n\n# F11 token encryption key; back up securely.\nGITHUB_TOKEN_KEY='+secrets.token_hex(32)+'\n')
    os.chmod(name,0o600);os.replace(name,p)
finally:
    if os.path.exists(name):os.unlink(name)
print('PASS: F11 key created; all other configuration values preserved')
