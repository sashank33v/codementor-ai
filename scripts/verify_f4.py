"""Run inside ai-service container via stdin. Mock providers, real PostgreSQL ledger and optional real calls."""
import asyncio
import os
import secrets
import json
from uuid import uuid4
import httpx
import asyncpg
from app.llm.models import Generation, LLMError
from app.llm.settings import load_llm_settings, LLMSettings, ProviderConfig
from app.llm.service import LLMService
from app.llm.ledger import Ledger


class TestLedger(Ledger):
    def __init__(self,pool):
        super().__init__(pool,1000000)
        self.ids=set()
    async def reserve(self,rid,*args):
        self.ids.add(rid)
        await super().reserve(rid,*args)


async def main():
    pool=await asyncpg.create_pool(os.environ['DATABASE_URL'],min_size=1,max_size=2,command_timeout=5)
    if await pool.fetchval('SELECT current_database()')!='codementor_ai':
        await pool.close();raise RuntimeError('unexpected test database')
    ledger=TestLedger(pool)
    settings=load_llm_settings()
    fake=ProviderConfig('groq','f4-regression-test','fake')
    req=Generation(task='probe',user_input='20+22',output='json',max_output_tokens=64)
    def handler(request):
        return httpx.Response(200,json={'choices':[{'finish_reason':'stop','message':{'content':'{"answer":"42"}'}}], 'usage':{'prompt_tokens':10,'completion_tokens':5,'total_tokens':15}})
    client=httpx.AsyncClient(transport=httpx.MockTransport(handler))
    service=LLMService(LLMSettings('ab'*32,(fake,),1000000),pool,client,ledger)
    try:
        result=await service.complete(req)
        row=await pool.fetchrow('SELECT status,total_tokens,input_bytes,context_bytes,prompt_version FROM llm_usage_attempts WHERE request_id=$1',next(iter(ledger.ids)))
        assert result['structured']=={'answer':'42'} and row['status']=='success' and row['total_tokens']==15 and row['input_bytes']==5 and row['context_bytes']==0 and row['prompt_version']=='f4-v1'
        print('PASS: Real PostgreSQL usage ledger with mock provider',flush=True)
        # Check quota reservation rejects before provider invocation.
        try:
            await Ledger(pool,1).reserve(uuid4(),1,req,fake,'test')
        except LLMError as e:
            assert e.code=='daily_budget_exhausted'
        else:
            raise AssertionError('daily attempt limit not enforced')
        print('PASS: Database daily attempt budget',flush=True)
    finally:
        await service.close()
        for rid in ledger.ids:
            await pool.execute('DELETE FROM llm_usage_attempts WHERE request_id=$1',rid)
        print('PASS: Mock usage fixtures cleaned up',flush=True)
        await pool.close()
    # HTTP API on the live application, with no real inference by default.
    token=os.environ['LLM_INTERNAL_TOKEN']
    async with httpx.AsyncClient(base_url='http://127.0.0.1:8000',timeout=85,trust_env=False) as c:
        assert (await c.get('/internal/llm/status')).status_code==401
        auth={'Authorization':'Bearer '+token}
        status=await c.get('/internal/llm/status',headers=auth)
        assert status.status_code==200 and status.json()['providers']==[p.name for p in settings.providers]
        invalid=await c.post('/internal/llm/generate',headers=auth,json={'task':'probe','user_input':'x','api_key':'test'})
        assert invalid.status_code==400
        print('PASS: Live internal API authentication and request validation',flush=True)
        if not settings.providers:
            r=await c.post('/internal/llm/generate',headers=auth,json={'task':'probe','user_input':'20+22'})
            assert r.status_code==503
            print('PASS: No-provider graceful failure',flush=True)
        if os.getenv('F4_REAL_SMOKE')=='true':
            if not settings.providers:
                raise RuntimeError('No real provider configured')
            r=await c.post('/internal/llm/generate',headers=auth,json={'task':'probe','user_input':'What is 20 + 22? Return 42 as the answer.','output':'json','max_output_tokens':512})
            if r.status_code!=200:
                print('REAL PROVIDER FAILED:',r.status_code,r.json().get('error','unknown'),flush=True)
                raise SystemExit(2)
            result=r.json()
            assert '42' in result['structured']['answer']
            print('PASS: Real configured provider chain:',result['provider'],result['model'],flush=True)
            print('Provider-reported usage:',json.dumps(result['usage']),flush=True)
        else:
            print('SKIPPED: real provider inference (explicit --live required)',flush=True)
    # Confirm JWT-protected status through the actual Go backend, not only direct Python calls.
    email='f4-smoke-'+uuid4().hex+'@example.com'
    password=secrets.token_urlsafe(24)
    pool=await asyncpg.create_pool(os.environ['DATABASE_URL'],min_size=1,max_size=2,command_timeout=5)
    try:
        async with httpx.AsyncClient(base_url='http://backend:8080',timeout=15,trust_env=False) as c:
            assert (await c.get('/api/v1/llm/status')).status_code==401
            r=await c.post('/api/v1/auth/register',json={'display_name':'F4 Smoke Test','email':email,'password':password})
            assert r.status_code==201, f'registration status {r.status_code}'
            r=await c.post('/api/v1/auth/login',json={'email':email,'password':password})
            assert r.status_code==200, f'login status {r.status_code}'
            r=await c.get('/api/v1/llm/status',headers={'Authorization':'Bearer '+r.json()['access_token']})
            assert r.status_code==200 and r.json()['status']==('configured' if settings.providers else 'disabled')
            print('PASS: JWT-protected Go LLM status endpoint',flush=True)
    finally:
        await pool.execute('DELETE FROM users WHERE email=$1',email)
        await pool.close()
    print('ALL F4 LOCAL INTEGRATION CHECKS PASSED',flush=True)

asyncio.run(main())
