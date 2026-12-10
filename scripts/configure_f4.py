"""Store only F4-specific settings in ignored infrastructure/.env."""
import argparse
import getpass
import os
import re
import secrets
import subprocess
import tempfile
from pathlib import Path

parser=argparse.ArgumentParser()
parser.add_argument('--configure',action='store_true')
args=parser.parse_args()
root=Path(__file__).resolve().parent.parent
path=root/'infrastructure/.env'
if not path.is_file() or subprocess.run(['git','-C',str(root),'check-ignore','-q','infrastructure/.env']).returncode:
    raise SystemExit('STOP: missing or unignored infrastructure/.env')
keys=['LLM_ENABLED','LLM_INTERNAL_TOKEN','LLM_PROVIDER_ORDER','LLM_DAILY_ATTEMPT_LIMIT','GEMINI_API_KEY','GEMINI_MODEL','GROQ_API_KEY','GROQ_MODEL','OLLAMA_BASE_URL','OLLAMA_MODEL']
source=path.read_text()
values={}
for line in source.splitlines():
    m=re.match(r'^([A-Z_]+)=(.*)$',line)
    if m and m[1] in keys:
        if m[1] in values: raise SystemExit('STOP: duplicate F4 environment setting')
        values[m[1]]=m[2]
token=values.get('LLM_INTERNAL_TOKEN') or secrets.token_hex(32)
if not re.fullmatch('[0-9a-fA-F]{64}',token): raise SystemExit('STOP: invalid existing internal token')
values['LLM_INTERNAL_TOKEN']=token
values.setdefault('LLM_ENABLED','false')
values.setdefault('LLM_PROVIDER_ORDER','gemini,groq,ollama')
values.setdefault('LLM_DAILY_ATTEMPT_LIMIT','100')
if args.configure:
    print('Only configure providers with a permitted free quota or a local model. Requests can incur charges depending on account settings.')
    if input('Configure provider credentials now? [y/N] ').strip().lower()=='y':
        for name in ('GEMINI','GROQ'):
            if input(f'Enable {name}? [y/N] ').strip().lower()=='y':
                key=getpass.getpass(f'{name} API key (blank keeps existing): ') or values.get(name+'_API_KEY','')
                model=input(f'{name} model ID (blank keeps existing): ').strip() or values.get(name+'_MODEL','')
                pattern = r'[A-Za-z0-9._-]{1,150}' if name == 'GEMINI' else r'[A-Za-z0-9._:/-]{1,150}'
                if not re.fullmatch(r'[A-Za-z0-9._-]{1,512}',key) or not re.fullmatch(pattern,model) or '..' in model:
                    raise SystemExit('STOP: invalid or missing API key/model')
                values[name+'_API_KEY']=key;values[name+'_MODEL']=model
            else:
                values[name+'_API_KEY']='';values[name+'_MODEL']=''
        if input('Enable an already running Ollama instance? [y/N] ').strip().lower()=='y':
            url=input('Ollama URL reachable from AI container: ').strip()
            model=input('Installed Ollama model ID: ').strip()
            if not re.fullmatch(r'https?://[A-Za-z0-9.:-]+',url) or not re.fullmatch(r'[A-Za-z0-9._:/-]{1,150}',model): raise SystemExit('STOP: invalid Ollama configuration')
            values['OLLAMA_BASE_URL']=url;values['OLLAMA_MODEL']=model
        else:
            values['OLLAMA_MODEL']=''
        values['LLM_ENABLED']='true' if any(values.get(k) for k in ('GEMINI_MODEL','GROQ_MODEL','OLLAMA_MODEL')) else 'false'
# Do not allow shell/Compose interpolation characters or ambiguous quoting in these specific values.
for k,v in values.items():
    if not re.fullmatch(r'[A-Za-z0-9._:/,-]*',v): raise SystemExit(f'STOP: unsupported characters in {k}')
lines=[line for line in source.splitlines() if not any(line.startswith(k+'=') for k in keys)]
new='\n'.join(lines).rstrip()+'\n\n'+'\n'.join(f'{k}={v}' for k,v in values.items())+'\n'
fd,temp=tempfile.mkstemp(prefix='.env.f4-',dir=path.parent)
try:
    with os.fdopen(fd,'w') as f: f.write(new)
    os.chmod(temp,0o600);os.replace(temp,path)
finally:
    if os.path.exists(temp): os.unlink(temp)
print('PASS: F4-only settings saved; database/JWT/execution credentials preserved')
print('LLM_ENABLED='+values['LLM_ENABLED'])
