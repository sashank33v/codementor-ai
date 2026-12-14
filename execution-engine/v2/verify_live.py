"""Run inside the isolated v2 VM only; fixed benign regression snippets."""
import json
import secrets
import ssl
import subprocess
import tempfile
import threading
import urllib.error
import urllib.request
from pathlib import Path
from lifecycle import Worker
from gateway_adapter import Adapter, RUNTIMES


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def verify_gateway(adapter):
    # Real TLS and HTTP handler, loopback-only, disposable certificate and token.
    from gateway import Gateway
    with tempfile.TemporaryDirectory(prefix='codementor-tls-') as tmp:
        cert, key = Path(tmp)/'cert.pem', Path(tmp)/'key.pem'
        subprocess.run(['openssl','req','-x509','-newkey','rsa:2048','-nodes','-days','1',
                        '-subj','/CN=CodeMentor local smoke', '-addext','subjectAltName=IP:127.0.0.1',
                        '-keyout',str(key),'-out',str(cert)], check=True, capture_output=True, timeout=20)
        tls=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        tls.minimum_version=ssl.TLSVersion.TLSv1_2
        tls.load_cert_chain(cert,key)
        token=secrets.token_hex(32)
        server=Gateway(('127.0.0.1',0),tls,token,'127.0.0.1',RUNTIMES,call=adapter)
        thread=threading.Thread(target=server.serve_forever,daemon=True)
        thread.start()
        try:
            ctx=ssl.create_default_context(cafile=str(cert))
            opener=urllib.request.build_opener(urllib.request.ProxyHandler({}),urllib.request.HTTPSHandler(context=ctx))
            base=f'https://127.0.0.1:{server.server_port}'
            def request(path,auth=True,body=None):
                headers={'Content-Type':'application/json'}
                if auth: headers['Authorization']='Bearer '+token
                req=urllib.request.Request(base+path,headers=headers,data=None if body is None else json.dumps(body).encode())
                try: res=opener.open(req,timeout=40)
                except urllib.error.HTTPError as exc: res=exc
                with res: return res.status,json.load(res)
            require(request('/health',False)[0]==401,'gateway authentication')
            require(request('/health')==(200,{'service':'codementor-execution','status':'ready'}),'gateway readiness')
            require(request('/packages')[0]==404,'gateway route restriction')
            body={'language':'python','source_code':'print(input())','stdin':'TLS_OK\n','timeout_ms':5000,'memory_mb':256}
            status,result=request('/execute',body=body)
            require(status==200 and result['version']==RUNTIMES['python']['version'] and result['run']['stdout'].strip()=='TLS_OK','gateway execution')
            body['timeout_ms']=6000
            require(request('/execute',body=body)[0]==400,'gateway request validation')
            print('PASS: real loopback TLS gateway, authentication, route restrictions and execution contract',flush=True)
        finally:
            server.shutdown(); server.server_close(); thread.join(timeout=5)


def main():
    w = Worker()
    w.ready()
    require(not w.docker('ps', '-aq', '--filter', 'label=codementor.executor=v2').strip(),
            'Existing v2 job containers found; inspect manually before testing')
    print('PASS: locked runtime images and empty v2 job inventory', flush=True)
    adapter = Adapter(w)
    require(len(adapter('/runtimes')) == 3, 'adapter readiness')
    def run(lang, source, stdin='', timeout=5000, memory=256):
        payload = {'language': lang, 'version': RUNTIMES[lang]['version'],
                   'files': [{'content': source}], 'stdin': stdin, 'run_timeout': timeout,
                   'run_memory_limit': memory * 1024 * 1024}
        r = adapter('/execute', payload)
        s = r.get('run', r.get('compile'))
        require(s is not None, 'missing stage')
        require(not w.docker('ps', '-aq', '--filter', 'label=codementor.executor=v2').strip(), 'job cleanup failed')
        return s
    cases = [
        ('Python stdin', 'python', 'print(input()[::-1])', 'abc\n', 'cba'),
        ('JavaScript stdin', 'javascript', 'const fs=require("fs"); console.log(fs.readFileSync(0,"utf8").trim().toUpperCase())', 'abc\n', 'ABC'),
        ('Go compile and run', 'go', 'package main\nimport "fmt"\nfunc main(){var s string; fmt.Scan(&s);fmt.Println(s)}', 'hello\n', 'hello'),
        ('Non-root identity', 'python', 'import os; print(os.getuid())', '', '65532'),
        ('Read-only root', 'python', 'import os; print(bool(os.statvfs("/").f_flag & os.ST_RDONLY))', '', 'True'),
        ('No external network interfaces', 'python', 'import socket; print(sorted(n for _,n in socket.if_nameindex()))', '', "['lo']"),
        ('Fresh workspace', 'python', 'import os; print(os.path.exists("/work/marker")); open("/work/marker","w").write("test")', '', 'False'),
        ('Workspace isolation', 'python', 'import os; print(os.path.exists("/work/marker"))', '', 'False'),
    ]
    for name, lang, src, stdin, expected in cases:
        s=run(lang,src,stdin)
        require(s['status']=='OK' and s['stdout'].strip()==expected, name+' failed: '+json.dumps(s)[:1000])
        print('PASS: '+name, flush=True)
    s=run('python','import time; time.sleep(8); print("finished")',timeout=1500)
    require(s['status']=='TO' and 'finished' not in s['stdout'], 'wall deadline not enforced')
    print('PASS: wall deadline and cleanup',flush=True)
    s=run('python','print("X"*40000)')
    require(s['status']=='OL' and len(s['stdout'].encode())<=16384, 'output cap')
    print('PASS: output cap and cleanup',flush=True)
    s=run('python','x=bytearray(4*1024*1024); print("OK")',memory=64)
    require(s['status']=='OK' and s['stdout'].strip()=='OK','memory baseline')
    s=run('python','x=bytearray(96*1024*1024); print("ALLOCATED")',memory=64)
    require(s['status'] in ('ML','RE') and 'ALLOCATED' not in s['stdout'],'memory restriction not demonstrated')
    print('PASS: bounded memory probe (exact OOM classification may vary)',flush=True)
    s=run('python','raise ValueError("test")')
    require(s['status']=='RE' and 'ValueError' in s['stderr'], 'runtime error classification')
    print('PASS: runtime error',flush=True)
    s=run('go','package main\nfunc main(){ var = }')
    require(s['status']=='RE', 'compilation error classification')
    print('PASS: compilation error',flush=True)
    s=run('python','print("RECOVERED")')
    require(s['status']=='OK' and s['stdout'].strip()=='RECOVERED','recovery')
    print('PASS: recovery after failures',flush=True)
    verify_gateway(adapter)
    require(not w.docker('ps', '-aq', '--filter', 'label=codementor.executor=v2').strip(), 'gateway job cleanup failed')
    print('ALL V2 LIVE SMOKE CHECKS PASSED (not security certification)',flush=True)

if __name__=='__main__': main()
