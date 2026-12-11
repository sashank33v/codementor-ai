"""Independent F10 HTTP+PostgreSQL tests. Synthetic accounts only; no LLM inference."""
import asyncio
import json
import os
import secrets
from datetime import timedelta
from uuid import uuid4
import asyncpg
import httpx

async def main():
    pool=await asyncpg.create_pool(os.environ['DATABASE_URL'],min_size=1,max_size=2,command_timeout=15)
    emails=[]
    try:
        assert await pool.fetchval('SELECT current_database()')=='codementor_ai'
        assert await pool.fetchval('SELECT max(version_id) FROM goose_db_version WHERE is_applied') in (13,14)
        now=await pool.fetchval('SELECT now()'); recent=now-timedelta(seconds=10)
        async with httpx.AsyncClient(base_url='http://backend:8080',timeout=120,trust_env=False) as c:
            base='/api/v1/progress'; practice='/api/v1/practice/sessions'
            async def expect(method,path,status,h=None,body=None):
                r=await c.request(method,path,headers=h,json=body)
                if r.status_code==429 and method=='POST' and path in ('/api/v1/auth/register','/api/v1/auth/login'):
                    delay=r.headers.get('Retry-After','')
                    if delay.isdecimal() and 1<=int(delay)<=60:
                        await asyncio.sleep(int(delay)+1);r=await c.request(method,path,headers=h,json=body)
                if r.status_code!=status:
                    raise RuntimeError(f'{method} {path.split("?")[0]} expected {status}, got {r.status_code}: {r.json().get("error","unknown")}')
                return r.json()
            async def account():
                email='f10-smoke-'+uuid4().hex+'@example.com';emails.append(email);pw=secrets.token_urlsafe(24)
                await expect('POST','/api/v1/auth/register',201,body={'display_name':'F10 Smoke','email':email,'password':pw})
                r=await expect('POST','/api/v1/auth/login',200,body={'email':email,'password':pw})
                return {'Authorization':'Bearer '+r['access_token']},await pool.fetchval('SELECT id FROM users WHERE email=$1',email)
            await expect('GET',base+'/dashboard',401)
            await expect('GET',base+'/heatmap',401)
            await expect('PATCH',base+'/mistakes',401,body={})
            h,u=await account();other,v=await account()
            async def heatmap(headers=h):
                return await expect('GET',base+'/heatmap',200,headers)
            hm=await heatmap()
            assert hm['window']['days']==365 and hm['window']['timezone']=='UTC'
            assert len(hm['daily'])==365 and all(x['activity_count']==x['level']==0 for x in hm['daily'])
            assert all(x==0 for x in hm['summary'].values()),hm['summary']
            for query in ['?user_id='+str(v),'?days=366','?language=python']:
                await expect('GET',base+'/heatmap'+query,400,h)
            async def dashboard(headers=h,query=''):
                return await expect('GET',base+'/dashboard'+query,200,headers)
            empty=await dashboard();assert empty['summary']['graded_attempts']==0 and empty['summary']['acceptance_rate'] is None
            assert empty['topics']==[] and empty['mistakes']==[] and empty['weak_topics']==[] and len(empty['daily'])==30
            assert all(x['attempts']==0 for x in empty['daily']) and empty['reviews']['average_ai_quality_score'] is None
            for query in ['?days=0','?days=7&days=30','?language=rust','?user_id='+str(v),'?language=go&extra=1']:
                await expect('GET',base+'/dashboard'+query,400,h)
            await expect('PATCH',base+'/mistakes',400,h,{'language':'python','topic':'sum_multiples','verdict':'accepted','status':'resolved'})
            await expect('PATCH',base+'/mistakes',400,h,{'user_id':str(v)})
            print('PASS: JWT, empty dashboard, strict filter validation and protected state input',flush=True)
            async def question(uid,lang,topic,difficulty):
                return await pool.fetchval("""INSERT INTO questions(requested_by,language_id,title,topic,difficulty,description,generation_model,fingerprint,status,validated_at,generation_metadata)
                    SELECT $1,id,'PRIVATE_F10_QUESTION', $2,$3,'PRIVATE_F10_DESCRIPTION','fixture',$4,'validated',now(),'{"contract_version":"f7-contract-v1"}'::jsonb FROM programming_languages WHERE slug=$5 RETURNING id""",uid,topic,difficulty,uuid4().hex*2,lang)
            async def attempt(uid,q,mode,verdict,when=recent,hints=0,managed=True):
                sid=await pool.fetchval("""INSERT INTO practice_sessions(user_id,question_id,mode,status,hints_used,started_at,expires_at,completed_at,f8_managed)
                    VALUES($1,$2,$3,'submitted',$4,$5,$6,$7,$8) RETURNING id""",uid,q,mode,hints,when-timedelta(minutes=2),when+timedelta(minutes=3) if mode=='strict' else None,when,managed)
                return await pool.fetchval("""INSERT INTO submissions(session_id,user_id,question_id,source_code,status,verdict,submitted_at,completed_at,error_message)
                    VALUES($1,$2,$3,'# PRIVATE_F10_SOURCE', $4,$5,$6,$7,$8) RETURNING id""",sid,uid,q,'completed' if verdict else 'failed',verdict,when-timedelta(seconds=1),when,None if verdict else 'fixture_infrastructure_failure')
            q=await question(u,'python','sum_multiples','easy');g=await question(u,'go','prefix_mod','medium');j=await question(u,'javascript','count_above','easy');oq=await question(v,'go','window_max','medium')
            for verdict in ('accepted','wrong_answer','wrong_answer'):await attempt(u,q,'strict',verdict,when=recent-timedelta(days=1))
            await attempt(u,q,'guided','accepted',hints=2);await attempt(u,q,'guided','runtime_error');await attempt(u,q,'guided',None)
            await attempt(u,q,'strict','accepted',when=recent-timedelta(days=40));await attempt(u,q,'guided','accepted',managed=False)
            for _ in range(3):await attempt(u,g,'strict','accepted')
            await attempt(u,j,'guided','accepted');await attempt(v,oq,'strict','accepted')
            # Completed AI-review fixtures (aggregate only; no inference).
            review=await pool.fetchval("""INSERT INTO code_reviews(user_id,language_id,source_code,status,summary,quality_score,completed_at)
              SELECT $1,id,'PRIVATE_F10_REVIEW_CODE','completed','PRIVATE_F10_REVIEW_TEXT',70,now() FROM programming_languages WHERE slug='python' RETURNING id""",u)
            for category in ('bug','bug','readability'):
                await pool.execute("INSERT INTO review_findings(review_id,category,severity,title,description) VALUES($1,$2,'medium','PRIVATE_F10_FINDING','PRIVATE_F10_FINDING_TEXT')",review,category)
            await pool.execute("INSERT INTO review_suggestions(review_id,title,explanation,suggested_code,verification_status,tests_total,tests_passed,verified_at) VALUES($1,'PRIVATE_F10_FIX','PRIVATE_F10_FIX_TEXT','print(1)','passed',1,1,now())",review)
            rid=uuid4()
            await pool.execute("""INSERT INTO mentor_turns(conversation_id,user_id,language_id,kind,explanation_language,status,llm_request_id,created_at,completed_at)
                SELECT gen_random_uuid(),$1,id,'explain','english','completed',$2,now(),now() FROM programming_languages WHERE slug='python'""",u,rid)
            for num,status,total,inp,out in [(1,'failed',None,None,None),(2,'success',30,20,10)]:
                await pool.execute("""INSERT INTO llm_usage_attempts(request_id,attempt_number,user_id,task,prompt_version,provider,model,input_bytes,context_bytes,system_bytes,max_output_tokens,status,error_code,input_tokens,output_tokens,total_tokens,completed_at)
                    VALUES($1,$2,$3,'mentor_explain','f9-mentor-v1','gemini','fixture',10,0,10,64,$4,$5,$6,$7,$8,now())""",rid,num,u,status,'fixture' if status=='failed' else None,inp,out,total)
            d=await dashboard();s=d['summary'];assert (s['graded_attempts'],s['accepted_attempts'],s['independent_attempts'],s['independent_accepted'],s['guided_attempts'],s['guided_accepted'],s['hinted_attempts'],s['grading_failures'],s['unique_accepted_questions'])==(9,6,6,4,3,2,1,1,3),s
            assert sum(x['attempts'] for x in d['daily'])==9 and sum(x['accepted'] for x in d['daily'])==6
            assert sum(x['attempts'] for x in d['difficulty'])==9
            topics={(x['language'],x['topic']):x for x in d['topics']}
            assert topics[('python','sum_multiples')]['level']=='needs_practice' and float(topics[('python','sum_multiples')]['mastery_score'])==33.33
            assert topics[('go','prefix_mod')]['level']=='strong' and topics[('go','prefix_mod')]['mastery_score']==100
            assert topics[('javascript','count_above')]['level']=='insufficient_data' and topics[('javascript','count_above')]['mastery_score'] is None
            assert len(d['weak_topics'])==1 and d['weak_topics'][0]['language']=='python'
            assert d['sessions_started']['hints_used']==2
            assert (await dashboard(query='?days=7&language=python'))['summary']['graded_attempts']==5
            assert (await dashboard(query='?days=90&language=python'))['summary']['graded_attempts']==6
            assert (await dashboard(query='?language=go'))['summary']['graded_attempts']==3
            assert (await dashboard(other))['summary']['graded_attempts']==1
            assert not (await dashboard(other))['mistakes']
            assert d['reviews']['completed']==1 and d['reviews']['average_ai_quality_score']==70 and d['reviews']['verified_suggestions']==1
            assert {f['category']:(f['findings'],f['reviews']) for f in d['reviews']['finding_categories']}=={'bug':(2,1),'readability':(1,1)}
            assert d['mentor_turns']==[{'kind':'explain','turns':1}],d['mentor_turns']
            usage=d['llm_usage'];assert usage['attempts']==2 and usage['known_total_tokens']==30 and usage['unknown_total_attempts']==1 and usage['usage_complete'] is False
            assert (await dashboard(query='?language=go'))['llm_usage']['scope']=='all_languages'
            assert 'PRIVATE_F10' not in json.dumps(d)
            print('PASS: exact aggregate totals, UTC trend, independent/guided separation, weak topics, insufficient data, time/language filters, owner isolation, review and mentor aggregates, unknown token usage and no source leakage',flush=True)
            key={'language':'python','topic':'sum_multiples','verdict':'wrong_answer','status':'resolved'}
            assert next(m for m in d['mistakes'] if m['verdict']=='wrong_answer')['occurrences']==2
            await expect('PATCH',base+'/mistakes',404,other,key)
            mark=await expect('PATCH',base+'/mistakes',200,h,key);assert mark['status']=='resolved' and mark['occurrence_count']==2 and mark['self_reported']
            mark2=await expect('PATCH',base+'/mistakes',200,h,key);assert mark2['id']==mark['id'] and mark2['occurrence_count']==2
            assert next(m for m in (await dashboard())['mistakes'] if m['verdict']=='wrong_answer')['status']=='resolved'
            print('PASS: notebook marking, owner isolation, idempotent row identity and derived occurrence count',flush=True)
            # Real F8 practice, deterministic test cases; no AI calls, no changes to execution infrastructure.
            for n in range(1,6):await pool.execute('INSERT INTO question_test_cases(question_id,case_number,input_data,expected_output,is_hidden) VALUES($1,$2,$3,$4,$5)',q,n,f'2\n{2*n} {2*n+1}\n',f'{2*n}\n',n>2)
            code='import sys\na=list(map(int,sys.stdin.read().split()))\nprint(sum(x for x in a[1:] if x%2==0))\n'
            await pool.execute('INSERT INTO question_reference_solutions(question_id,source_code,is_verified,verified_at) VALUES($1,$2,true,now())',q,code)
            ss=await expect('POST',practice,201,h,{'question_id':str(q),'mode':'guided'})
            ff=await expect('POST',practice+'/'+ss['id']+'/submit',201,h,{'source_code':code});assert ff['verdict']=='accepted' and ff['passed']==ff['total']==5
            after=await dashboard();assert after['summary']['graded_attempts']==10 and after['summary']['accepted_attempts']==7 and after['summary']['unique_accepted_questions']==3
            strict=await expect('POST',practice,201,h,{'question_id':str(q),'mode':'strict','duration_minutes':5})
            await expect('GET',base+'/dashboard',409,h);await expect('PATCH',base+'/mistakes',409,h,key)
            await expect('GET',base+'/heatmap',409,h)
            bad=await expect('POST',practice+'/'+strict['id']+'/submit',201,h,{'source_code':'print("wrong")'});assert bad['verdict']=='wrong_answer'
            after=await dashboard();m=next(m for m in after['mistakes'] if m['verdict']=='wrong_answer');assert m['occurrences']==3 and m['status']=='active',m
            assert after['summary']['graded_attempts']==11 and after['summary']['accepted_attempts']==7
            assert (await dashboard())['summary']==after['summary']
            # Re-mark from the latest evidence, not an incremented counter.
            assert (await expect('PATCH',base+'/mistakes',200,h,key))['occurrence_count']==3
            print('PASS: actual F8 5/5 grading reflected immediately; strict guard, wrong-answer recurrence reopens notebook, repeated reads do not increment counters',flush=True)
            # Analytics must not infer new content: only the two injected ledger rows exist.
            assert await pool.fetchval('SELECT count(*) FROM llm_usage_attempts WHERE user_id=$1',u)==2
            # Heatmap uses the same persisted facts, not new counters or provider calls.
            from datetime import date, datetime, time, timezone
            hm=await heatmap(); summary=hm['summary']
            assert (summary['graded_attempts'],summary['accepted_attempts'],summary['completed_reviews'],summary['total_activity'])==(12,8,1,13),summary
            assert (await heatmap(other))['summary']['total_activity']==1
            assert 'PRIVATE_F10' not in json.dumps(hm)
            today=date.fromisoformat(hm['window']['through'])
            days={date.fromisoformat(x['day']):x for x in hm['daily']}
            assert list(days)==[today-timedelta(days=n) for n in range(364,-1,-1)]
            def historical(n):
                return datetime.combine(today-timedelta(days=n),time(12),tzinfo=timezone.utc)
            # Include exact oldest day; exclude older and future submissions.
            await attempt(u,q,'guided','accepted',when=historical(364))
            await attempt(u,q,'guided','accepted',when=historical(365))
            await attempt(u,q,'guided','accepted',when=historical(-1))
            # A three-day isolated streak and all four intensity levels.
            for offset,count in [(10,1),(11,3),(12,7)]:
                for _ in range(count): await attempt(u,q,'guided','wrong_answer',when=historical(offset))
            for _ in range(4): await attempt(u,q,'guided','wrong_answer',when=historical(20))
            hm=await heatmap(); rows=hm['daily']; summary=hm['summary']
            assert (summary['graded_attempts'],summary['accepted_attempts'],summary['completed_reviews'],summary['total_activity'])==(28,9,1,29),summary
            days={date.fromisoformat(x['day']):x for x in rows}
            assert days[today-timedelta(days=364)]['activity_count']==1
            for offset,level in [(10,1),(11,2),(12,4),(20,3)]: assert days[today-timedelta(days=offset)]['level']==level
            assert all(x['activity_count']==x['attempts']+x['reviews'] and x['accepted']<=x['attempts'] for x in rows)
            active={day for day,x in days.items() if x['activity_count']>0}
            longest=run=0
            for day in days:
                run=run+1 if day in active else 0;longest=max(longest,run)
            cursor=today if today in active else today-timedelta(days=1);current=0
            while cursor in active: current+=1;cursor-=timedelta(days=1)
            assert summary['active_days']==len(active) and summary['longest_streak']==longest>=3 and summary['current_streak']==current
            assert (await heatmap())==hm
            assert await pool.fetchval('SELECT count(*) FROM llm_usage_attempts WHERE user_id=$1',u)==2
            print('PASS: CodeMentor heatmap: 365 UTC days, exact counts, zero-fill, owner isolation, streaks, levels, boundaries, strict guard and idempotent reads',flush=True)
    finally:
        for email in emails:
            await pool.execute('DELETE FROM llm_usage_attempts WHERE user_id=(SELECT id FROM users WHERE email=$1)',email)
            await pool.execute('DELETE FROM users WHERE email=$1',email)
        await pool.close()
    print('ALL F10 LIVE INTEGRATION CHECKS PASSED',flush=True)

asyncio.run(main())
