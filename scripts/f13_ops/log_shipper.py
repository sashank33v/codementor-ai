"""Bounded staging-only incremental Docker log polling, no socket mounted in Loki."""
import datetime as dt, fcntl, json, math, os, re, time
from pathlib import Path
import ops

def sanitized(line):
    try: item=json.loads(line)
    except ValueError: return None
    if not isinstance(item,dict) or set(item)!={'event','method','route','status','duration_ms'} or item['event']!='f13_http': return None
    if item['method'] not in ('GET','POST','PUT','PATCH','DELETE','OPTIONS','HEAD','OTHER'): return None
    if not isinstance(item['route'],str) or not re.fullmatch(r'(?:unmatched|/[A-Za-z0-9_/:.*-]{0,180})',item['route']): return None
    if type(item['status']) is not int or not 100<=item['status']<=599: return None
    n=item['duration_ms']
    if type(n) not in (int,float) or not math.isfinite(n) or n<0: return None
    return item

def timestamp_ns(stamp):
    m=re.fullmatch(r'(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(?:\.(\d{1,9}))?Z',stamp)
    if not m: raise ValueError('invalid Docker timestamp')
    d=dt.datetime.fromisoformat(m[1]+'+00:00')
    return int(d.timestamp())*10**9+int((m[2] or '').ljust(9,'0'))

def docker_time(n):
    sec,ns=divmod(n,10**9)
    return dt.datetime.fromtimestamp(sec,dt.timezone.utc).strftime('%Y-%m-%dT%H:%M:%S')+f'.{ns:09d}Z'

def select_rows(raw):
    rows=[]
    for line in raw.splitlines():
        stamp,sep,body=line.partition(' ')
        if not sep: continue
        item=sanitized(body)
        if item is None: continue
        rows.append([str(timestamp_ns(stamp)),json.dumps(item,separators=(',',':'))])
    return sorted(rows,key=lambda r:int(r[0]))

def ship():
    ops.private_state(); ops.staging.private_state(); ops.staging.validate_config()
    with os.fdopen(os.open(ops.STATE/'shipper.lock',os.O_CREAT|os.O_RDWR|os.O_NOFOLLOW,0o600),'w') as lock:
        fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
        cid=ops.staging.compose('ps','-q','backend',capture_output=True,text=True).stdout.strip()
        ops.require(re.fullmatch('[0-9a-f]{64}',cid),'Expected exactly one running staging backend')
        labels=json.loads(ops.cmd(ops.DOCKER+['inspect','--format','{{json .Config.Labels}}',cid],capture_output=True,text=True).stdout)
        ops.require(labels.get('com.docker.compose.project')=='codementor-f13-staging' and labels.get('com.docker.compose.service')=='backend','Wrong container')
        path=ops.STATE/'log-cursor.json'; ops.require(not path.is_symlink(),'Unsafe log cursor')
        now=time.time_ns()-2_000_000_000
        old=json.loads(path.read_text()) if path.exists() else {}
        since=old.get('until') if old.get('container')==cid else now-60_000_000_000
        ops.require(type(since) is int and 0<since<=now,'Invalid cursor or clock rollback')
        ops.require(now-since<=24*3600*10**9,'Log cursor too old; operator review needed')
        raw=ops.cmd(ops.DOCKER+['logs','--timestamps','--since',docker_time(since),'--until',docker_time(now),'--tail','1001',cid],timeout=30,capture_output=True,text=True).stdout
        ops.require(len(raw.splitlines())<=1000,'Log window exceeds 1000 lines; cursor retained')
        entries=select_rows(raw)
        if entries:
            ops.get('http://127.0.0.1:9191/loki/api/v1/push',{'streams':[{'stream':{'service':'codementor-backend','environment':'staging','collector':'scheduled'},'values':entries}]})
        tmp=ops.STATE/'log-cursor.next'; ops.require(not tmp.is_symlink(),'Unsafe cursor temp')
        tmp.write_text(json.dumps({'container':cid,'until':now})); os.replace(tmp,path)
        print('PASS: scheduled log poll',json.dumps({'rows':len(entries),'until_ns':now}))
if __name__=='__main__':
    try: ship()
    except Exception as e: print('FAIL: log poll',type(e).__name__, str(e) if type(e) is RuntimeError else ''); raise SystemExit(1)
