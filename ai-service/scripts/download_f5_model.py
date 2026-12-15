"""Download only immutable, official model artifacts; never download executable Python."""
import hashlib
import os
import sys
import urllib.request
from pathlib import Path

REV='5c38ec7c405ec4b44b94cc5a9bb96e735b38267a'
BASE='https://huggingface.co/BAAI/bge-small-en-v1.5/resolve/'+REV+'/'
FILES=[('onnx/model.onnx','model.onnx','828e1496d7fabb79cfa4dcd84fa38625c0d3d21da474a00f08db0f559940cf35',150_000_000),('tokenizer.json','tokenizer.json','d241a60d5e8f04cc1b2b3e9ef7a4921b27bf526d9f6050ab90f9267a1f9e5c66',2_000_000)]

def digest(path):
    with path.open('rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()

def main():
    root=Path(sys.argv[1]);root.mkdir(parents=True,exist_ok=True)
    for remote,name,expected,maxsize in FILES:
        path=root/name; stamp=root/(name+'.sha256')
        if path.is_file() and ((expected and digest(path)==expected) or (not expected and stamp.is_file() and digest(path)==stamp.read_text().strip())):
            print('PASS: cached',name,flush=True);continue
        tmp=root/(name+'.part')
        try:
            with urllib.request.urlopen(urllib.request.Request(BASE+remote,headers={'User-Agent':'CodeMentor-model-installer/1.0'}),timeout=60) as response, tmp.open('wb') as f:
                size=0
                while data:=response.read(1024*1024):
                    size+=len(data)
                    if size>maxsize:raise RuntimeError('download exceeds expected size')
                    f.write(data)
            sha=digest(tmp)
            if expected and sha!=expected:raise RuntimeError('model SHA256 mismatch')
            if not expected:
                import json
                json.loads(tmp.read_text())
            tmp.chmod(0o644);tmp.replace(path);stamp.write_text(sha+'\n')
            print('PASS: downloaded',name,sha,flush=True)
        finally:
            tmp.unlink(missing_ok=True)

if __name__=='__main__':main()
