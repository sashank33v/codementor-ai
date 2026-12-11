"""F8 smoke test. --live uses configured providers and trusted-local execution; isolated synthetic accounts only."""
import asyncio
import json
import os
import secrets
from uuid import UUID, uuid4

import asyncpg
import httpx

async def main():
    live=os.getenv('F8_REAL_SMOKE')=='true'
    pool=await asyncpg.create_pool(os.environ['DATABASE_URL'],min_size=1,max_size=2,command_timeout=10)
    emails=[]
    try:
        assert await pool.fetchval('SELECT current_database()')=='codementor_ai'
        assert await pool.fetchval("SELECT to_regclass('public.practice_one_managed_active_idx') IS NOT NULL")
        async with httpx.AsyncClient(base_url='http://backend:8080',timeout=440,trust_env=False) as c:
            base='/api/v1/practice/sessions'
            async def expect(method,path,status,headers=None,body=None):
                r=await c.request(method,path,headers=headers,json=body)
                if r.status_code==429 and method=='POST' and path in ('/api/v1/auth/register','/api/v1/auth/login'):
                    delay=r.headers.get('Retry-After','')
                    if delay.isdecimal() and 1<=int(delay)<=60:
                        print(f'Auth rate limit reached; respecting Retry-After ({delay}s)',flush=True)
                        await asyncio.sleep(int(delay)+1)
                        r=await c.request(method,path,headers=headers,json=body)
                if r.status_code!=status:
                    # Only display sanitized error codes, never bodies with code or secrets.
                    raise RuntimeError(f'{method} {path.split("/")[-1]} expected {status}, got {r.status_code}: {r.json().get("error","unknown")}')
                return r.json()
            await expect('GET',base,401)
            await expect('POST',base,401,body={})
            async def account():
                email='f8-smoke-'+uuid4().hex+'@example.com';emails.append(email);pw=secrets.token_urlsafe(24)
                await expect('POST','/api/v1/auth/register',201,body={'display_name':'F8 Smoke Test','email':email,'password':pw})
                r=await expect('POST','/api/v1/auth/login',200,body={'email':email,'password':pw})
                return {'Authorization':'Bearer '+r['access_token']},await pool.fetchval('SELECT id FROM users WHERE email=$1',email)
            h,user=await account();other,otherid=await account()
            assert (await expect('GET',base,200,h))['sessions']==[]
            await expect('GET',base+'/bad',400,h)
            await expect('POST',base,400,h,{'question_id':str(uuid4()),'mode':'strict','duration_minutes':4})
            print('PASS: JWT authentication, empty history, timer and request validation',flush=True)
            if not live:
                print('SKIPPED: real question generation and practice execution (--live required)',flush=True)
                return
            # Backend handles at most one candidate repair; no smoke-test retries.
            req={'language':'python','topic':'sum_multiples','difficulty':'easy','consent_external_ai':True}
            r=await c.post('/api/v1/questions/generate',headers=h,json=req)
            if r.status_code!=201:raise RuntimeError(f'F7 prerequisite failed: HTTP {r.status_code}, {r.json().get("error")}')
            question=r.json();qid=UUID(question['id']);assert question['status']=='validated' and len(question['examples'])==2 and question['hidden_case_count']==3
            # Independent solution written for canonical contract; no access to the model reference solution.
            meta=json.loads(await pool.fetchval('SELECT generation_metadata FROM questions WHERE id=$1 AND requested_by=$2',qid,user))
            divisor=int(meta['parameter']);assert 2<=divisor<=9
            code=f'import sys\na=list(map(int,sys.stdin.read().split()))\nprint(sum(x for x in a[1:] if x%{divisor}==0))\n'
            assert all(key not in question for key in ('reference_solution','test_cases','generation_metadata'))
            q={'question_id':str(qid),'mode':'guided'}
            await expect('POST',base,404,other,q)
            s=await expect('POST',base,201,h,q);sid=s['id'];p=base+'/'+sid
            assert s['status']=='active' and s['mode']=='guided' and s['expires_at'] is None and s['remaining_seconds'] is None
            await expect('GET',p,404,other)
            await expect('POST',p+'/sample',404,other,{'source_code':code,'case_number':1})
            # Other user's final request must not claim the session.
            await expect('POST',p+'/submit',404,other,{'source_code':code})
            await expect('POST',base,409,h,q)
            # Legacy submission endpoint cannot consume a managed session.
            await expect('POST','/api/v1/execution/submissions',404,h,{'session_id':sid,'source_code':code})
            sample=await expect('POST',p+'/sample',200,h,{'source_code':code,'case_number':1})
            assert sample['status']=='passed' and sample['verdict']=='accepted'
            await expect('POST',p+'/sample',404,h,{'source_code':code,'case_number':3})
            assert (await expect('GET',p,200,h))['status']=='active'
            final=await expect('POST',p+'/submit',201,h,{'source_code':code})
            assert final['verdict']=='accepted' and final['passed']==final['total']==5
            assert not any(k in final for k in ('cases','expected_output','stdout','source_code'))
            got=await expect('GET',p,200,h);assert got['status']=='submitted' and got['submission']['id']==final['id']
            assert (await expect('GET','/api/v1/execution/submissions/'+final['id'],200,h))==final
            await expect('GET','/api/v1/execution/submissions/'+final['id'],404,other)
            await expect('POST',p+'/submit',409,h,{'source_code':code})
            assert await pool.fetchval('SELECT count(*) FROM submissions WHERE session_id=$1',UUID(sid))==1
            assert await pool.fetchval('SELECT count(*) FROM submission_test_results r JOIN question_test_cases t ON t.id=r.test_case_id WHERE r.submission_id=$1 AND t.is_hidden AND r.actual_output IS NULL',UUID(final['id']))==3
            print('PASS: F7 -> guided practice -> sample -> 5/5 final grading, hidden outputs protected, owner isolation and duplicate prevention',flush=True)
            # Fresh account with cloned fixture for strict test, avoid consuming per-user F3 request budget.
            strictq=await pool.fetchval("""INSERT INTO questions(requested_by,language_id,title,topic,difficulty,description,constraints,input_format,output_format,starter_code,generation_model,fingerprint,status,validated_at,generation_metadata) SELECT $1,language_id,title,topic,difficulty,description,constraints,input_format,output_format,starter_code,generation_model,fingerprint,'validated',now(),generation_metadata FROM questions WHERE id=$2 RETURNING id""",otherid,qid)
            await pool.execute('INSERT INTO question_test_cases(question_id,case_number,input_data,expected_output,is_hidden,timeout_ms,memory_limit_mb) SELECT $1,case_number,input_data,expected_output,is_hidden,timeout_ms,memory_limit_mb FROM question_test_cases WHERE question_id=$2',strictq,qid)
            # Fixture uses independently written reference solution, not model reference.
            await pool.execute('INSERT INTO question_reference_solutions(question_id,source_code,is_verified,verified_at) VALUES($1,$2,true,now())',strictq,code)
            sr={'question_id':str(strictq),'mode':'strict','duration_minutes':5}
            s=await expect('POST',base,201,other,sr);sid=s['id'];p=base+'/'+sid
            assert s['status']=='active' and 0<s['remaining_seconds']<=300 and s['expires_at'] and s['server_now']
            # All three existing assistance endpoints blocked before inference or arbitrary execution.
            await expect('POST','/api/v1/execution/run',409,other,{'language':'python','source_code':'print(42)','stdin':''})
            await expect('POST','/api/v1/reviews',409,other,{'language':'python','source_code':code,'explanation_language':'english','consent_external_ai':True})
            await expect('POST','/api/v1/questions/generate',409,other,req)
            await expect('GET','/api/v1/reviews',409,other)
            await expect('POST',p+'/sample',404,other,{'source_code':code,'case_number':3})
            sample=await expect('POST',p+'/sample',200,other,{'source_code':code,'case_number':2});assert sample['status']=='passed'
            bad=await expect('POST',p+'/submit',201,other,{'source_code':'print("not-an-integer")'})
            assert bad['verdict']=='wrong_answer' and bad['passed']==0 and bad['total']==5
            assert (await expect('GET',p,200,other))['status']=='submitted'
            print('PASS: strict timer, free-run/review/generation guards, visible-only sample and real wrong-answer grading',flush=True)
            # Use a third account for expiry and abandon checks; no wall-clock waiting.
            third,thirdid=await account()
            newq=await pool.fetchval("""INSERT INTO questions(requested_by,language_id,title,topic,difficulty,description,generation_model,fingerprint,status,validated_at,generation_metadata) SELECT $1,language_id,title,topic,difficulty,description,generation_model,fingerprint,'validated',now(),generation_metadata FROM questions WHERE id=$2 RETURNING id""",thirdid,qid)
            await pool.execute('INSERT INTO question_test_cases(question_id,case_number,input_data,expected_output,is_hidden,timeout_ms,memory_limit_mb) SELECT $1,case_number,input_data,expected_output,is_hidden,timeout_ms,memory_limit_mb FROM question_test_cases WHERE question_id=$2',newq,qid)
            await pool.execute('INSERT INTO question_reference_solutions(question_id,source_code,is_verified,verified_at) VALUES($1,$2,true,now())',newq,code)
            r={'question_id':str(newq),'mode':'strict','duration_minutes':5}
            s=await expect('POST',base,201,third,r);p=base+'/'+s['id']
            await pool.execute("UPDATE practice_sessions SET started_at=now()-interval '6 minutes',expires_at=now()-interval '1 minute' WHERE id=$1 AND user_id=$2",UUID(s['id']),thirdid)
            state=await expect('GET',p,200,third);assert state['status']=='expired' and state['remaining_seconds']==0
            await expect('POST',p+'/submit',409,third,{'source_code':code})
            await expect('POST',p+'/sample',404,third,{'source_code':code,'case_number':1})
            s=await expect('POST',base,201,third,r);p=base+'/'+s['id']
            assert (await expect('POST',p+'/abandon',200,third))['status']=='abandoned'
            await expect('POST',p+'/abandon',409,third)
            hist=(await expect('GET',base,200,third))['sessions'];assert {x['status'] for x in hist}=={'expired','abandoned'}
            assert not any(k in x for x in hist for k in ('source_code','reference_solution','hidden_cases'))
            print('PASS: server expiry, expired-submit rejection, abandonment and owner-specific attempt history',flush=True)
            # Exercise the same F8 lifecycle with both other F3/F7 languages using isolated deterministic fixtures.
            programs={
                'go': 'package main\nimport "fmt"\nfunc main(){var n,x,sum int;fmt.Scan(&n);for i:=0;i<n;i++{fmt.Scan(&x);if x%'+str(divisor)+'==0{sum+=x}};fmt.Println(sum)}\n',
                'javascript': "const fs=require('fs');const a=fs.readFileSync(0,'utf8').trim().split(/\\s+/).map(Number);console.log(a.slice(1).filter(x=>x%"+str(divisor)+"===0).reduce((s,x)=>s+x,0));\n",
            }
            for lang,program in programs.items():
                hh,uid=await account()
                qq=await pool.fetchval("""INSERT INTO questions(requested_by,language_id,title,topic,difficulty,description,generation_model,fingerprint,status,validated_at,generation_metadata) SELECT $1,l.id,q.title,q.topic,q.difficulty,q.description,q.generation_model,q.fingerprint,'validated',now(),q.generation_metadata FROM questions q CROSS JOIN programming_languages l WHERE q.id=$2 AND l.slug=$3 RETURNING questions.id""",uid,qid,lang)
                await pool.execute('INSERT INTO question_test_cases(question_id,case_number,input_data,expected_output,is_hidden,timeout_ms,memory_limit_mb) SELECT $1,case_number,input_data,expected_output,is_hidden,timeout_ms,memory_limit_mb FROM question_test_cases WHERE question_id=$2',qq,qid)
                await pool.execute('INSERT INTO question_reference_solutions(question_id,source_code,is_verified,verified_at) VALUES($1,$2,true,now())',qq,program)
                ss=await expect('POST',base,201,hh,{'question_id':str(qq),'mode':'guided'});pp=base+'/'+ss['id'];assert ss['language']==lang
                assert (await expect('POST',pp+'/sample',200,hh,{'source_code':program,'case_number':1}))['status']=='passed'
                ff=await expect('POST',pp+'/submit',201,hh,{'source_code':program});assert ff['verdict']=='accepted' and ff['passed']==ff['total']==5
                print(f'PASS: {lang} managed practice sample + 5/5 final grading (isolated deterministic fixture)',flush=True)

    finally:
        for email in emails:await pool.execute('DELETE FROM users WHERE email=$1',email)
        await pool.close()
    print('ALL F8 LIVE INTEGRATION CHECKS PASSED',flush=True)

asyncio.run(main())
