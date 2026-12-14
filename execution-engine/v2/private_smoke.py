"""Synthetic loopback TLS smoke; never print credentials or accept arbitrary source."""
import json, ssl, time, urllib.request, urllib.error, subprocess
from pathlib import Path
ROOT=Path('/etc/codementor-v2-private')

def require(ok,msg):
    if not ok: raise RuntimeError(msg)

def main():
    token=(ROOT/'token').read_text().strip()
    ctx=ssl.create_default_context(cafile=str(ROOT/'cert.pem'))
    opener=urllib.request.build_opener(urllib.request.ProxyHandler({}),urllib.request.HTTPSHandler(context=ctx))
    def request(path,body=None,auth=True):
        headers={'Content-Type':'application/json'}
        if auth: headers['Authorization']='Bearer '+token
        req=urllib.request.Request('https://127.0.0.1:24444'+path,data=None if body is None else json.dumps(body).encode(),headers=headers)
        try: response=opener.open(req,timeout=45)
        except urllib.error.HTTPError as exc: response=exc
        with response: return response.status,json.load(response)
    for _ in range(30):
        try:
            if request('/health')[0]==200: break
        except OSError: pass
        time.sleep(1)
    else: raise RuntimeError('Private service not ready')
    listeners=subprocess.run(['ss','-H','-ltn','sport = :24444'],check=True,capture_output=True,text=True).stdout.splitlines()
    require(len(listeners)==1 and listeners[0].split()[3]=='127.0.0.1:24444','Unexpected listener')
    require(request('/health',auth=False)[0]==401,'Authentication failed')
    require(request('/packages')[0]==404,'Route restriction failed')
    for lang,source in [('python','print(input())'),('javascript','console.log(require("fs").readFileSync(0,"utf8").trim())'),('go','package main\nimport "fmt"\nfunc main(){var s string;fmt.Scan(&s);fmt.Println(s)}')]:
        status,result=request('/execute',{'language':lang,'source_code':source,'stdin':'PRIVATE_OK\n','timeout_ms':5000,'memory_mb':256})
        require(status==200 and result.get('run',{}).get('status')=='OK' and result['run']['stdout'].strip()=='PRIVATE_OK',lang+' failed')
        print('PASS: private gateway',lang,'execution',flush=True)
    inventory=subprocess.run(['docker','--host=unix:///var/run/docker.sock','ps','-aq','--filter','label=codementor.executor=v2'],check=True,capture_output=True,text=True,timeout=10).stdout
    require(not inventory.strip(),'Unexpected remaining v2 jobs')
    print('PASS: loopback listener, TLS, auth, route restrictions and cleanup')
if __name__=='__main__': main()
