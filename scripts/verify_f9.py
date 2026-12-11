"""F9 target-host test. Synthetic accounts; actual provider use only with --live via environment."""
import asyncio
import json
import os
import secrets
from uuid import UUID, uuid4
import asyncpg
import httpx

async def main():
    live=os.getenv('F9_REAL_SMOKE')=='true'
    pool=await asyncpg.create_pool(os.environ['DATABASE_URL'], min_size=1,max_size=2,command_timeout=10)
    emails=[]
    try:
        assert await pool.fetchval('SELECT current_database()')=='codementor_ai'
        assert await pool.fetchval("SELECT max(version_id) FROM goose_db_version WHERE is_applied") in (13,14)
        async with httpx.AsyncClient(base_url='http://backend:8080',timeout=130,trust_env=False) as c:
            base='/api/v1/mentor';practice='/api/v1/practice/sessions'
            async def expect(method,path,status,h=None,body=None):
                r=await c.request(method,path,headers=h,json=body)
                if r.status_code==429 and method=='POST' and path in ('/api/v1/auth/register','/api/v1/auth/login'):
                    delay=r.headers.get('Retry-After','')
                    if delay.isdecimal() and 1<=int(delay)<=60:
                        await asyncio.sleep(int(delay)+1);r=await c.request(method,path,headers=h,json=body)
                if r.status_code!=status:raise RuntimeError(f'{method} {path.split("/")[-1]} expected {status}, got {r.status_code}: {r.json().get("error","unknown")}')
                return r.json()
            async def account():
                email='f9-smoke-'+uuid4().hex+'@example.com';emails.append(email);pw=secrets.token_urlsafe(24)
                await expect('POST','/api/v1/auth/register',201,body={'display_name':'F9 Smoke Test','email':email,'password':pw})
                r=await expect('POST','/api/v1/auth/login',200,body={'email':email,'password':pw})
                return {'Authorization':'Bearer '+r['access_token']},await pool.fetchval('SELECT id FROM users WHERE email=$1',email)
            await expect('GET',base+'/conversations',401);await expect('POST',base+'/messages',401,body={})
            h,user=await account();other,otherid=await account()
            assert (await expect('GET',base+'/conversations',200,h))['conversations']==[]
            await expect('GET',base+'/conversations/bad',400,h)
            req={'language':'python','kind':'explain','message':'What problem do Python mutable default arguments cause?','consent_external_ai':True}
            await expect('POST',base+'/messages',400,h,req|{'consent_external_ai':False})
            await expect('POST',base+'/messages',400,h,req|{'hint_level':3})
            await expect('POST',base+'/messages',404,h,req|{'conversation_id':str(uuid4())})
            print('PASS: JWT, empty history, consent and invalid requests',flush=True)
            # Deterministic F7 fixture only for context and strict practice state. No hidden tests or reference are read by mentor.
            q=await pool.fetchval("""INSERT INTO questions(requested_by,language_id,title,topic,difficulty,description,generation_model,fingerprint,status,validated_at,generation_metadata) SELECT $1,id,'F9 fixture','sum_multiples','easy','Sum all even integers in the array.','test',repeat('9',64),'validated',now(),'{"contract_version":"f7-contract-v1"}'::jsonb FROM programming_languages WHERE slug='python' RETURNING id""",user)
            for n in range(1,6):await pool.execute('INSERT INTO question_test_cases(question_id,case_number,input_data,expected_output,is_hidden) VALUES($1,$2,$3,$4,$5)',q,n,'2\n2 3','2\n',n>2)
            await pool.execute('INSERT INTO question_reference_solutions(question_id,source_code,is_verified,verified_at) VALUES($1,$2,true,now())',q,'# PRIVATE_REFERENCE_F9\nprint(2)')
            # In-flight turn must prevent strict session start, even without provider access.
            turn=await pool.fetchval("INSERT INTO mentor_turns(conversation_id,user_id,language_id,kind,explanation_language) SELECT gen_random_uuid(),$1,id,'explain','english' FROM programming_languages WHERE slug='python' RETURNING id",user)
            await expect('POST',practice,409,h,{'question_id':str(q),'mode':'strict','duration_minutes':5})
            await pool.execute("UPDATE mentor_turns SET status='failed',error_code='fixture',completed_at=now() WHERE id=$1",turn)
            strict=await expect('POST',practice,201,h,{'question_id':str(q),'mode':'strict','duration_minutes':5})
            before=await pool.fetchval('SELECT count(*) FROM mentor_turns WHERE user_id=$1',user)
            await expect('POST',base+'/messages',409,h,req)
            await expect('GET',base+'/conversations',409,h)
            await expect('GET',base+'/conversations/'+str(uuid4()),409,h)
            assert await pool.fetchval('SELECT count(*) FROM mentor_turns WHERE user_id=$1',user)==before
            await expect('POST',practice+'/'+strict['id']+'/abandon',200,h)
            print('PASS: strict-practice and in-flight mentor guard; no inference or new turn during strict mode',flush=True)
            if not live:
                print('SKIPPED: real mentor inference; --live required',flush=True);return
            async def ask(payload):
                r=await expect('POST',base+'/messages',201,h,payload)
                assert r['status']=='completed' and r['answer'].strip()
                tid=UUID(r['turn_id']);stored=await pool.fetchrow('SELECT llm_request_id,status FROM mentor_turns WHERE id=$1 AND user_id=$2',tid,user)
                assert stored['status']=='completed'
                assert await pool.fetchval("SELECT count(*) FROM llm_usage_attempts WHERE request_id=$1 AND user_id=$2 AND task=$3 AND prompt_version='f9-mentor-v1' AND status='success'",stored['llm_request_id'],user,'mentor_'+payload['kind'])==1
                assert await pool.fetchval('SELECT count(*) FROM mentor_messages WHERE turn_id=$1 AND user_id=$2',tid,user)==2
                for cite in r['metadata']['citations']:
                    content=await pool.fetchval('SELECT content FROM knowledge_chunks WHERE id=$1',UUID(cite['chunk_id']));assert content.startswith(cite['excerpt'])
                print('Provider:',r['metadata']['provider'],'kind:',payload['kind'],'usage:',r['metadata']['usage'],flush=True)
                return r
            first=await ask(req);cid=first['conversation_id']
            assert first['metadata']['citations'],'expected citation for indexed Python mutable defaults fixture'
            await expect('GET',base+'/conversations/'+cid,404,other)
            await expect('POST',base+'/messages',404,other,req|{'conversation_id':cid})
            second=await ask(req|{'conversation_id':cid,'message':'Explain the previous problem in simpler words.'});assert second['conversation_id']==cid
            saved=await expect('GET',base+'/conversations/'+cid,200,h);assert len(saved['turns'])==2 and all(len(t['messages'])==2 for t in saved['turns'])
            assert (await expect('GET',base+'/conversations',200,other))['conversations']==[]
            print('PASS: contextual mentor, real RAG citations, ownership, persisted messages and token ledger',flush=True)
            # Completed review summary fixture. F6 handles actual verified correction independently.
            review=await pool.fetchval("INSERT INTO code_reviews(user_id,language_id,source_code,status,summary,completed_at) SELECT $1,id,'print(1)','completed','An incorrect variable is being referenced.',now() FROM programming_languages WHERE slug='python' RETURNING id",user)
            d=req|{'kind':'debug','message':'Why does this fail with NameError?','source_code':'print(total)','review_id':str(review),'explanation_language':'telgish'}
            await expect('POST',base+'/messages',404,other,d)
            debug=await ask(d);assert debug['metadata']['answer_verification']=='not_executed'
            print('PASS: contextual debugging (Telgish requested), no fabricated execution status',flush=True)
            guided=await expect('POST',practice,201,h,{'question_id':str(q),'mode':'guided'});sid=guided['id']
            p=req|{'kind':'hint','session_id':sid,'message':'Give a hint without the full solution.'}
            await expect('POST',base+'/messages',404,other,p)
            hint=await ask(p);assert hint['hint_level']==1
            for n in (2,3):
                hnext=await ask(p|{'conversation_id':hint['conversation_id'],'message':'Give the next hint, not the solution.'});assert hnext['hint_level']==n and 'PRIVATE_REFERENCE_F9' not in hnext['answer']
            await expect('POST',base+'/messages',409,h,p|{'conversation_id':hint['conversation_id']})
            assert await pool.fetchval('SELECT hints_used FROM practice_sessions WHERE id=$1',UUID(sid))==3
            await expect('POST',practice+'/'+sid+'/abandon',200,h)
            strict=await expect('POST',practice,201,h,{'question_id':str(q),'mode':'strict','duration_minutes':5})
            await expect('GET',base+'/conversations/'+cid,409,h)
            await expect('POST',base+'/messages',409,h,req)
            await expect('POST',practice+'/'+strict['id']+'/abandon',200,h)
            print('PASS: guided hint progression 1/2/3, fourth rejected, strict history blocked',flush=True)
    finally:
        for email in emails:await pool.execute('DELETE FROM users WHERE email=$1',email)
        await pool.close()
    print('ALL F9 LIVE INTEGRATION CHECKS PASSED',flush=True)

asyncio.run(main())
