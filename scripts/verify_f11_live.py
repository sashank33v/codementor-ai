"""Interactive opt-in actual GitHub test. No remote write without exact confirmation.
Use your existing CodeMentor account. Never supply credentials as command arguments.
"""
import argparse, getpass, json, urllib.request, urllib.error, urllib.parse, uuid
p=argparse.ArgumentParser();p.add_argument('--publish',action='store_true');p.add_argument('--port',type=int,default=8080);args=p.parse_args()
if not 1<=args.port<=65535:raise SystemExit('invalid port')
base=f'http://127.0.0.1:{args.port}/api/v1';auth='';connected=False
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self,*a,**kw):return None
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}),NoRedirect())
def req(method,path,body=None):
    headers={'Accept':'application/json'}
    if auth:headers['Authorization']='Bearer '+auth
    data=None if body is None else json.dumps(body).encode()
    if data is not None:headers['Content-Type']='application/json'
    try:
        with opener.open(urllib.request.Request(base+path,data=data,headers=headers,method=method),timeout=100) as r:return json.loads(r.read())
    except urllib.error.HTTPError as e:raise SystemExit(f'{method} {path.split("?")[0]}: HTTP {e.code}; check app/GitHub permissions and status. No automatic retry.')
email=input('CodeMentor account email: ').strip();pw=getpass.getpass('CodeMentor password: ')
auth=req('POST','/auth/login',{'email':email,'password':pw})['access_token'];del pw
status=req('GET','/github/connection');assert status['configured'],'F11 key not configured'
if status['connection'] and status['connection']['status']=='active':
    print('Using existing connected GitHub account:',status['connection']['github_username'])
else:
    token=getpass.getpass('Fine-grained GitHub PAT (hidden): ')
    req('POST','/github/connection',{'token':token,'consent_github_access':True});del token;connected=True
print('PASS: actual GitHub account connection')
print('Repository sync:',req('POST','/github/repositories/sync'))
repos=req('GET','/github/repositories')['repositories']
for r in repos:print(r['full_name'],'write permission:',r['can_push'])
name=input('Exact disposable repository owner/name: ').strip();repo=next((r for r in repos if r['full_name']==name),None)
if repo is None:raise SystemExit('Repository not visible to this token')
rid=repo['id'];path=input('Existing source or README path to import: ').strip()
file=req('GET',f'/github/repositories/{rid}/file?'+urllib.parse.urlencode({'path':path}));assert file['sent_to_ai'] is False
print('PASS: actual file import',file['path'],'bytes:',len(file['source_code'].encode()),'commit:',file['commit_sha'])
print('PASS: actual activity sync',req('POST',f'/github/repositories/{rid}/activity/sync'))
if args.publish:
    print('Use only a disposable repository with an existing default branch. This creates a new branch, commit and draft PR; no merge or automatic deletion.')
    kind=input('Source kind (solution or review_fix): ').strip();source=input('Owned accepted submission UUID or verified review UUID: ').strip();path=input('New file path under codementor/ (e.g. codementor/demo.py): ').strip()
    job=req('POST','/github/publish-jobs',{'repository_id':rid,'kind':kind,'source_id':source,'path':path,'idempotency_key':str(uuid.uuid4())})
    print('PREVIEW:',job['repository'],job['target_branch'],job['target_path'],job['metadata']['base_sha']);print('Exact content:',job['content'],sep='\n')
    if input('Type PUBLISH '+name+' to create the draft PR: ')!='PUBLISH '+name:
        req('POST','/github/publish-jobs/'+job['id']+'/cancel');raise SystemExit('Cancelled: no remote write')
    result=req('POST','/github/publish-jobs/'+job['id']+'/approve',{'approve':True,'approval_digest':job['metadata']['approval_digest']});print('PASS: actual approved draft PR:',result['result']['pull_request_url'])
    assert req('GET','/github/publish-jobs/'+job['id'])['status']=='succeeded'
else:print('SKIP: real remote publishing (requires --publish and explicit approval)')
if input('Disconnect local GitHub credential now? [y/N] ').strip().lower()=='y':
    req('DELETE','/github/connection');print('Local token removed; revoke the PAT in GitHub settings if no longer needed.')
print('F11 INTERACTIVE GITHUB CHECKS PASSED')
