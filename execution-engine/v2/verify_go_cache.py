"""Trusted, VM-local regression. Requires the explicit scanned candidate pin."""
import concurrent.futures
import hashlib
import json
import time
import uuid
from unittest.mock import patch
import lifecycle as lc
import verify_live


def main():
    if not lc.GO_CACHE_IMAGE_ID:
        raise RuntimeError('Explicit candidate pin required')
    w=lc.Worker(); w.ready()
    def clean():
        if w.docker('ps','-aq','--filter','label=codementor.executor=v2').strip():
            raise RuntimeError('Unexpected job inventory; inspect manually')
    clean()
    version=w.docker('run','--rm','--runtime=runsc','--network=none','--pull=never','--user=65532:65532','--cap-drop=ALL','--read-only','--security-opt=no-new-privileges=true','--memory=256m','--memory-swap=256m','--cpus=1','--pids-limit=64','--entrypoint=go',lc.GO_CACHE_IMAGE_ID,'version').decode().strip()
    if version != 'go version go'+lc.LOCK['images']['go']['version']+' linux/amd64':
        raise RuntimeError('Candidate runtime version mismatch: '+version)
    # Actual multi-MiB binary transfer plus stdin, under the existing candidate policy.
    original=lc.args_for
    def diagnostic_args(lang,phase,job,memory):
        args=original(lang,phase,job,memory)
        i=args.index('--entrypoint')
        args[i+4]=lc.GO_RECEIVE+'sha256sum /work/main\ncat /work/input\n'
        return args
    payload=bytes(range(256))*8192+b'END'
    with patch.object(lc,'args_for',diagnostic_args):
        st,_=w.phase('go','run',uuid.uuid4().hex,payload,b'STDIN_SENTINEL\n',5000,256)
    lines=st['stdout'].splitlines()
    if st['status']!='OK' or len(lines)!=2 or lines[0].split()[0]!=hashlib.sha256(payload).hexdigest() or lines[1]!='STDIN_SENTINEL':
        raise RuntimeError('Candidate framing regression: '+json.dumps(st))
    clean(); print('PASS: exact binary and stdin framing',flush=True)
    # Existing cross-language, isolation, failure recovery and TLS regression.
    verify_live.main()
    def job(i):
        src='package main\nimport ("fmt"; "strings")\nfunc main(){var s string; fmt.Scan(&s); fmt.Println(strings.ToUpper(s), '+str(i)+')}\n'
        start=time.monotonic(); r=w.execute('go',src,'hello\n',5000,256)
        run=r.get('run',{}); comp=r.get('compile',{})
        ok=comp.get('status')=='OK' and run.get('status')=='OK' and run.get('stdout')=='HELLO '+str(i)+'\n'
        print(json.dumps({'job':i,'ok':ok,'compile_ms':comp.get('wall_time'),'run_ms':run.get('wall_time'),'elapsed_ms':round((time.monotonic()-start)*1000,2),'compile_status':comp.get('status'),'run_status':run.get('status')}),flush=True)
        return ok
    sequential=[job(i) for i in (1,2)]; clean()
    with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
        parallel=list(pool.map(job,(3,4)))
    clean()
    ok=all(sequential+parallel)
    print('GO CACHE INTEGRATION:',json.dumps({'sequential_pass':sum(sequential),'concurrent_pass':sum(parallel),'status':'PASS' if ok else 'FAIL'}),flush=True)
    return 0 if ok else 1

if __name__=='__main__': raise SystemExit(main())
