"""Live local HTTP/JWT and database checks. No external GitHub requests."""
import asyncio, os, secrets
from uuid import uuid4
import asyncpg, httpx

async def main():
    pool=await asyncpg.create_pool(os.environ['DATABASE_URL'], min_size=1,max_size=2,command_timeout=10)
    email='f11-smoke-'+uuid4().hex+'@example.com';pw=secrets.token_urlsafe(24)
    try:
        assert await pool.fetchval('SELECT current_database()')=='codementor_ai'
        assert await pool.fetchval('SELECT max(version_id) FROM goose_db_version WHERE is_applied')==14
        async with httpx.AsyncClient(base_url='http://backend:8080',timeout=30,trust_env=False) as c:
            async def expect(method,path,status,h=None,body=None):
                r=await c.request(method,path,headers=h,json=body)
                if r.status_code==429 and path in ('/api/v1/auth/register','/api/v1/auth/login'):
                    d=r.headers.get('Retry-After','')
                    if d.isdecimal() and 1<=int(d)<=60:
                        await asyncio.sleep(int(d)+1);r=await c.request(method,path,headers=h,json=body)
                assert r.status_code==status,(method,path,r.status_code,r.json().get('error'))
                return r.json()
            base='/api/v1/github'
            await expect('GET',base+'/connection',401)
            await expect('POST',base+'/connection',401,body={})
            await expect('POST','/api/v1/auth/register',201,body={'display_name':'F11 Local Smoke','email':email,'password':pw})
            login=await expect('POST','/api/v1/auth/login',200,body={'email':email,'password':pw});h={'Authorization':'Bearer '+login['access_token']}
            status=await expect('GET',base+'/connection',200,h);assert status['connection'] is None
            assert (await expect('GET',base+'/repositories',200,h))['repositories']==[]
            assert (await expect('GET',base+'/publish-jobs',200,h))['jobs']==[]
            activity=await expect('GET',base+'/activity',200,h);assert activity['commits']==activity['pull_requests']==0
            if status['configured']:
                await expect('POST',base+'/connection',400,h,{'token':'invalid','consent_github_access':True})
                await expect('POST',base+'/repositories/sync',404,h)
            else:
                await expect('POST',base+'/connection',503,h,{'token':'invalid','consent_github_access':True})
            assert (await expect('DELETE',base+'/connection',200,h))['remote_token_revoked'] is False
            print('PASS: F11 live local JWT, empty state, credential configuration, invalid input and disconnect',flush=True)
            # An already claimed publish operation must block a new strict session.
            user=await pool.fetchval('SELECT id FROM users WHERE email=$1',email)
            q=await pool.fetchval("""INSERT INTO questions(requested_by,language_id,title,topic,difficulty,description,generation_model,fingerprint,status,validated_at,generation_metadata) SELECT $1,id,'F11 guard fixture','sum_multiples','easy','Fixture','test',repeat('e',64),'validated',now(),'{"contract_version":"f7-contract-v1"}'::jsonb FROM programming_languages WHERE slug='python' RETURNING id""",user)
            ghid=await pool.fetchval('SELECT (random()*1000000000000)::bigint+2000000000000')
            conn=await pool.fetchval("INSERT INTO github_connections(user_id,github_user_id,github_username,access_token_ciphertext,encryption_key_id) VALUES($1,$2,'fixture',$3,'fixture') RETURNING id",user,ghid,b'fixture-only')
            repo=await pool.fetchval("INSERT INTO github_repositories(connection_id,user_id,github_repository_id,owner_login,repository_name,full_name,repository_url,default_branch) VALUES($1,$2,123,'fixture','fixture','fixture/fixture','https://github.com/fixture/fixture','main') RETURNING id",conn,user)
            await pool.execute("INSERT INTO github_publish_jobs(user_id,connection_id,repository_id,publish_type,target_branch,target_path,commit_message,content,idempotency_key,status,approved_at) VALUES($1,$2,$3,'progress','main','codementor/test.txt','Fixture','Fixture',$4,'running',now())",user,conn,repo,uuid4())
            await expect('POST','/api/v1/practice/sessions',409,h,{'question_id':str(q),'mode':'strict','duration_minutes':5})
            await expect('DELETE',base+'/connection',409,h)
            print('PASS: in-flight publish blocks strict-session start and credential disconnection',flush=True)
    finally:
        await pool.execute('DELETE FROM users WHERE email=$1',email);await pool.close()
    print('ALL F11 LOCAL HTTP CHECKS PASSED (no external GitHub writes)',flush=True)

asyncio.run(main())
