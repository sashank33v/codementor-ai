"""Target-host smoke test. Real provider use and code execution are explicit opt-ins."""
import asyncio
import os
import secrets
from uuid import uuid4
import asyncpg
import httpx

async def main():
    live=os.environ.get('F6_REAL_SMOKE')=='true'
    verify=os.environ.get('F6_VERIFY_FIX')=='true'
    if verify and not live:raise RuntimeError('verification requires --live')
    pool=await asyncpg.create_pool(os.environ['DATABASE_URL'],min_size=1,max_size=2,command_timeout=10)
    emails=[]
    try:
        assert await pool.fetchval('SELECT current_database()')=='codementor_ai'
        assert await pool.fetchval("SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_name='code_reviews' AND column_name='review_metadata')")
        async with httpx.AsyncClient(base_url='http://backend:8080',timeout=320,trust_env=False) as c:
            base='/api/v1/reviews'
            assert (await c.get(base)).status_code==401
            assert (await c.post(base,json={})).status_code==401
            async def account():
                email='f6-smoke-'+uuid4().hex+'@example.com';emails.append(email);pw=secrets.token_urlsafe(24)
                r=await c.post('/api/v1/auth/register',json={'display_name':'F6 Smoke Test','email':email,'password':pw});assert r.status_code==201,r.status_code
                r=await c.post('/api/v1/auth/login',json={'email':email,'password':pw});assert r.status_code==200,r.status_code
                return {'Authorization':'Bearer '+r.json()['access_token']},await pool.fetchval('SELECT id FROM users WHERE email=$1',email)
            auth,user=await account();other,_=await account()
            r=await c.get(base,headers=auth);assert r.status_code==200 and r.json()['reviews']==[]
            source='def append_item(value, items=[]):\n    items.append(value)\n    return items\n\nprint(append_item(1))\nprint(append_item(2))\n'
            payload={'language':'python','source_code':source,'explanation_language':'english','consent_external_ai':False}
            assert (await c.post(base,headers=auth,json=payload)).status_code==400
            assert (await c.post(base,headers=auth,json=payload|{'consent_external_ai':True,'language':'rust'})).status_code==400
            assert (await c.get(base+'/not-a-uuid',headers=auth)).status_code==400
            print('PASS: JWT authentication, empty history, consent and input validation',flush=True)
            if not live:
                print('SKIPPED: real LLM review (--live) and real execution (--verify-fix)',flush=True)
                return
            if verify:
                ready=await c.get('/api/v1/execution/ready',headers=auth)
                assert ready.status_code==200,'trusted-local execution gateway unavailable; rerun without --verify-fix or repair gateway'
                payload.update(verify_fix=True,verification_cases=[{'stdin':'','expected_stdout':'[1]\n[2]\n'}])
            r=await c.post(base,headers=auth,json=payload|{'consent_external_ai':True})
            if r.status_code!=201:raise RuntimeError(f'real review failed: HTTP {r.status_code}, {r.json().get("error")}, review_id={r.json().get("review_id")}')
            result=r.json();rid=result['id'];assert result['status']=='completed' and result['findings'] and result['suggestions'],result.get('status')
            assert any(f['category']=='bug' for f in result['findings']), {'reason': 'missing_bug_classification', 'provider': result['ai_provider'], 'categories': [f['category'] for f in result['findings']]}
            assert any(x['rule']=='python_mutable_default' for x in result['review_metadata']['static_signals'])
            assert result['citations'],'expected at least one retrieved evidence citation for known starter fixture'
            for citation in result['citations']:
                assert await pool.fetchval('SELECT content FROM knowledge_chunks WHERE id=$1::text::uuid',citation['chunk_id'])==citation['quoted_excerpt']
            ledger=await pool.fetchval("SELECT count(*) FROM llm_usage_attempts WHERE request_id=$1::text::uuid AND user_id=$2 AND task='code_review' AND prompt_version='f6-review-v2' AND status='success'",result['llm_request_id'],user)
            assert ledger==1
            assert (await c.get(base+'/'+rid,headers=other)).status_code==404
            assert (await c.get(base,headers=other)).json()['reviews']==[]
            saved=await c.get(base+'/'+rid,headers=auth);assert saved.status_code==200 and saved.json()['id']==rid
            assert any(x['id']==rid for x in (await c.get(base,headers=auth)).json()['reviews'])
            print('PASS: Real AI review, static signal, RAG citations, usage ledger, owner isolation and persisted history',flush=True)
            print('Provider:',result['ai_provider'],result['ai_model'],flush=True)
            print('Review:',result['summary'],flush=True)
            print('Usage:',result['review_metadata']['usage'],flush=True)
            v=result['suggestions'][0]
            if verify:
                assert v['verification_status']=='passed' and v['tests_total']==1 and v['tests_passed']==1,v['verification_details']
                assert v['verification_details']['baseline_tested']==1 and v['verification_details']['baseline_passed']==0
                print('PASS: Actual F3 executor baseline failure -> corrected code passed supplied case',flush=True)
            else:
                assert v['verification_status']=='unverified'
                print('PASS: No execution without explicit opt-in; actual verification skipped',flush=True)
    finally:
        for email in emails:await pool.execute('DELETE FROM users WHERE email=$1',email)
        await pool.close()
    print('ALL F6 LIVE INTEGRATION CHECKS PASSED',flush=True)

asyncio.run(main())
