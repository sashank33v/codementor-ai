"""Target-machine smoke: never leak hidden cases, solutions, or credentials to stdout."""
import asyncio
import json
import os
import secrets
from uuid import UUID, uuid4
import asyncpg
import httpx

async def main():
    live = os.environ.get('F7_REAL_SMOKE') == 'true'
    all_languages = os.environ.get('F7_ALL_LANGUAGES') == 'true'
    pool = await asyncpg.create_pool(os.environ['DATABASE_URL'], min_size=1, max_size=2, command_timeout=10)
    emails = []
    try:
        assert await pool.fetchval('SELECT current_database()') == 'codementor_ai'
        assert await pool.fetchval("SELECT to_regclass('public.question_generation_attempts') IS NOT NULL")
        async with httpx.AsyncClient(base_url='http://backend:8080', timeout=440, trust_env=False) as c:
            base = '/api/v1/questions'
            assert (await c.get(base)).status_code == 401
            assert (await c.get(base+'/topics')).status_code == 401
            assert (await c.post(base+'/generate',json={})).status_code == 401
            async def account():
                email='f7-smoke-'+uuid4().hex+'@example.com';emails.append(email);pw=secrets.token_urlsafe(24)
                r=await c.post('/api/v1/auth/register',json={'display_name':'F7 Smoke Test','email':email,'password':pw});assert r.status_code==201,r.status_code
                r=await c.post('/api/v1/auth/login',json={'email':email,'password':pw});assert r.status_code==200,r.status_code
                return {'Authorization':'Bearer '+r.json()['access_token']},await pool.fetchval('SELECT id FROM users WHERE email=$1',email)
            auth,user=await account();other,_=await account()
            r=await c.get(base+'/topics',headers=auth);assert r.status_code==200 and len(r.json()['topics'])==6
            assert (await c.get(base,headers=auth)).json()['questions']==[]
            p={'language':'python','topic':'sum_multiples','difficulty':'easy','consent_external_ai':False}
            assert (await c.post(base+'/generate',headers=auth,json=p)).status_code==400
            assert (await c.post(base+'/generate',headers=auth,json=p|{'consent_external_ai':True,'difficulty':'hard'})).status_code==400
            assert (await c.get(base+'/not-a-uuid',headers=auth)).status_code==400
            print('PASS: JWT protection, topic catalog, empty history, consent and invalid-request checks',flush=True)
            if not live:
                print('SKIPPED: real provider generation and reference execution (--live)',flush=True)
                return
            assert (await c.get('/api/v1/execution/ready',headers=auth)).status_code==200,'trusted-local execution gateway unavailable'
            for language in (['python','go','javascript'] if all_languages else ['python']):
                req=p|{'language':language,'consent_external_ai':True}
                r=await c.post(base+'/generate',headers=auth,json=req)
                if r.status_code!=201:raise RuntimeError(f'{language} generation failed: HTTP {r.status_code}, {r.json().get("error")}')
                q=r.json();qid=UUID(q['id']);assert q['status']=='validated' and q['language']==language and len(q['examples'])==2 and q['hidden_case_count']==3
                for forbidden in ['reference_solution','source_code','generation_metadata','llm_request_id','test_cases']:
                    assert forbidden not in q
                saved=await pool.fetchrow('SELECT status, fingerprint, llm_request_id, generation_metadata FROM questions WHERE id=$1 AND requested_by=$2',qid,user)
                assert saved['status']=='validated';meta=json.loads(saved['generation_metadata']);assert meta['tests_passed']==5 and meta['oracle_generated_hidden']==3 and meta['case_generation']=='server_oracle_v2'
                assert await pool.fetchval('SELECT is_verified FROM question_reference_solutions WHERE question_id=$1',qid)
                cases=await pool.fetch('SELECT input_data,expected_output,is_hidden FROM question_test_cases WHERE question_id=$1 ORDER BY case_number',qid)
                assert len(cases)==5 and sum(x['is_hidden'] for x in cases)==3
                # Independent smoke-test oracle in Python for sum_multiples.
                divisor=meta['parameter']
                for tc in cases:
                    numbers=list(map(int,tc['input_data'].split()));assert numbers[0]==len(numbers)-1
                    assert str(sum(x for x in numbers[1:] if x%divisor==0))==tc['expected_output']
                assert await pool.fetchval("SELECT count(*) FROM llm_usage_attempts WHERE request_id=$1 AND user_id=$2 AND task='question_generate' AND prompt_version='f7-question-v2' AND status='success'",saved['llm_request_id'],user)==1
                assert await pool.fetchval("SELECT count(*) FROM question_generation_attempts WHERE question_id=$1 AND status='completed'",qid)==1
                assert (await c.get(base+'/'+str(qid),headers=other)).status_code==404
                assert (await c.get(base,headers=other)).json()['questions']==[]
                assert (await c.get(base+'/'+str(qid),headers=auth)).json()==q
                assert any(x['id']==str(qid) for x in (await c.get(base,headers=auth)).json()['questions'])
                print(f'PASS: {language} real AI question, independent oracle (5/5), reference execution, persistence, usage and hidden-case protection',flush=True)
                print('Question:',q['title'],'|',q['description'],flush=True)
                print('Provider:',meta['provider'],'Usage:',meta['usage'],flush=True)
                # Strict-mode guard; no additional model call is allowed.
                sid=await pool.fetchval("INSERT INTO practice_sessions(user_id,question_id,mode,expires_at) VALUES($1,$2,'strict',now()+interval '5 minutes') RETURNING id",user,qid)
                try:
                    assert (await c.post(base+'/generate',headers=auth,json=req)).status_code==409
                finally:
                    await pool.execute("UPDATE practice_sessions SET status='abandoned',completed_at=now() WHERE id=$1",sid)
            print('PASS: strict-practice guard; live provider use blocked during strict session',flush=True)
    finally:
        for email in emails:await pool.execute('DELETE FROM users WHERE email=$1',email)
        await pool.close()
    print('ALL F7 LIVE INTEGRATION CHECKS PASSED',flush=True)

asyncio.run(main())
