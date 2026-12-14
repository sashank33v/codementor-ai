"""Persistent private VM-local rehearsal gateway; never bind outside loopback."""
import json, os, re, ssl, subprocess
from pathlib import Path
from gateway import Gateway
from gateway_adapter import Adapter, RUNTIMES
from lifecycle import Worker, GO_CACHE_IMAGE_ID
from worker import LOCK
ROOT=Path('/etc/codementor-v2-private')

def main():
    if not GO_CACHE_IMAGE_ID: raise RuntimeError('Scanned cached Go image required')
    token=(ROOT/'token').read_text().strip()
    if not re.fullmatch('[a-f0-9]{64}',token): raise RuntimeError('Invalid token')
    version=subprocess.run(['runsc','--version'],check=True,capture_output=True,text=True,timeout=5).stdout
    if LOCK['gvisor_version'] not in version.split(): raise RuntimeError('Unexpected gVisor version')
    worker=Worker(); worker.ready()
    if worker.docker('ps','-aq','--filter','label=codementor.executor=v2').strip():
        raise RuntimeError('Existing v2 jobs: operator inspection required; no automatic deletion')
    tls=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); tls.minimum_version=ssl.TLSVersion.TLSv1_2
    tls.load_cert_chain(ROOT/'cert.pem',ROOT/'key.pem')
    server=Gateway(('127.0.0.1',24444),tls,token,'127.0.0.1',RUNTIMES,call=Adapter(worker))
    print('Private v2 gateway ready on VM loopback only',flush=True)
    server.serve_forever()
if __name__=='__main__': main()
