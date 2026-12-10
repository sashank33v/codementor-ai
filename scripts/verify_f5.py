"""Runs in the real AI container. External inference requires explicit opt-in."""
import asyncio
import json
import os
import secrets
from uuid import uuid4
import asyncpg
import httpx
from app.rag.embedding import MODEL, REVISION, vector_literal
from app.rag.documents import Section, Chunk
from app.rag.store import ingest

async def main():
    token=os.environ['LLM_INTERNAL_TOKEN']
    auth={'Authorization':'Bearer '+token}
    pool=await asyncpg.create_pool(os.environ['DATABASE_URL'],min_size=1,max_size=2,command_timeout=10)
    email='f5-smoke-'+uuid4().hex+'@example.com'
    try:
        assert await pool.fetchval('SELECT current_database()')=='codementor_ai'
        assert await pool.fetchval("SELECT to_regclass('public.knowledge_chunks_content_fts_idx') IS NOT NULL")
        models=await pool.fetchval('SELECT count(*) FROM embedding_models WHERE provider=$1 AND model_name=$2 AND model_revision=$3 AND dimensions=384 AND is_active','local-onnx',MODEL,REVISION)
        assert models==1
        print('PASS: Database migration, embedding registry and full-text index',flush=True)
        # Temporary operator-owned synthetic fixture; cleanup is scoped to its unique source.
        fixture_url='https://example.invalid/f5-smoke/'+uuid4().hex
        meta={'language':'swift','base_url':fixture_url,'document_url':fixture_url,'name':'F5 synthetic regression','title':'Versioning fixture','source_type':'licensed_reference','license_name':'Synthetic test fixture','license_url':fixture_url,'approved':True,'version':'1'}
        v=vector_literal([1.0]+[0.0]*383)
        try:
            section=[Section('Fixture','Revision one','')]; chunk=[Chunk('Fixture','Revision one','',2)]
            try:
                await ingest(pool,meta|{'approved':False},section,chunk,[v])
            except ValueError:
                pass
            else:raise AssertionError('unapproved ingestion was accepted')
            first=await ingest(pool,meta,section,chunk,[v])
            repeat=await ingest(pool,meta,section,chunk,[v]);assert first==repeat
            second=await ingest(pool,meta|{'version':'2'},[Section('Fixture','Revision two','')],[Chunk('Fixture','Revision two','',2)],[v])
            assert first['document_id']!=second['document_id']
            rows=await pool.fetch('SELECT is_active,content FROM knowledge_documents WHERE document_url=$1 ORDER BY content',fixture_url)
            assert len(rows)==2 and sum(row['is_active'] for row in rows)==1
            assert next(row for row in rows if row['is_active'])['content'].endswith('Revision two')
            assert await pool.fetchval('SELECT count(*) FROM knowledge_chunks WHERE document_id=$1::text::uuid',first['document_id'])==1
            print('PASS: Approval enforcement, idempotence, version rollover and preserved history',flush=True)
        finally:
            await pool.execute('DELETE FROM knowledge_sources WHERE base_url=$1',fixture_url)

        async with httpx.AsyncClient(base_url='http://127.0.0.1:8000',timeout=90,trust_env=False) as c:
            assert (await c.get('/internal/rag/status')).status_code==401
            status=await c.get('/internal/rag/status',headers=auth)
            assert status.status_code==200,status.status_code
            assert status.json()['status']=='indexed' and status.json()['chunks']>=12,status.json()
            print('PASS: Internal authentication and indexed corpus',flush=True)
            queries=[('go','How does a mutex protect shared state from concurrent writes?','Mutex'),('python','Why does a mutable default list keep values across calls?','Mutable defaults'),('javascript','Does await block the entire event loop?','Promises')]
            passed=0
            for lang,query,expected in queries:
                r=await c.post('/internal/rag/retrieve',headers=auth,json={'language':lang,'query':query,'k':3})
                assert r.status_code==200,(lang,r.status_code,r.json().get('error'))
                hits=r.json()['hits']; assert hits and any(expected.lower() in h['heading'].lower() for h in hits),(lang,[h['heading'] for h in hits])
                assert all(-1<=h['similarity']<=1 and h['rank']==i and h['chunk_id'] and h['document_url'].startswith('https://') for i,h in enumerate(hits,1))
                for h in hits:
                    assert await pool.fetchval('''SELECT l.slug FROM knowledge_chunks c JOIN knowledge_documents d ON d.id=c.document_id JOIN knowledge_sources s ON s.id=d.source_id JOIN programming_languages l ON l.id=s.language_id WHERE c.id=$1::text::uuid''',h['chunk_id'])==lang
                print('PASS: real 384-dimensional retrieval',lang,'top headings:',[h['heading'] for h in hits],flush=True);passed+=1
            print(f'PASS: Starter retrieval evaluation Recall@3={passed/len(queries):.2f} ({passed}/{len(queries)})',flush=True)
            r=await c.post('/internal/rag/retrieve',headers=auth,json={'query':'x','language':'go','k':99});assert r.status_code==400
            # Empty language is a deterministic no-evidence test, unless operator has indexed that language.
            swift=await pool.fetchval('''SELECT count(*) FROM knowledge_chunks c JOIN knowledge_documents d ON d.id=c.document_id JOIN knowledge_sources s ON s.id=d.source_id JOIN programming_languages l ON l.id=s.language_id WHERE l.slug='swift' AND d.is_active AND s.is_active AND s.ingestion_allowed''')
            if swift==0:
                r=await c.post('/internal/rag/answer',headers=auth,json={'language':'swift','query':'Explain Swift optionals.'});assert r.status_code==200 and r.json()['status']=='insufficient_context'
                print('PASS: No-evidence request returns without provider inference',flush=True)
            else:print('SKIPPED: Swift corpus already exists; no-evidence unit test covers this',flush=True)
            if os.getenv('F5_REAL_SMOKE')=='true':
                r=await c.post('/internal/rag/answer',headers=auth,json={'language':'go','query':'What does a mutex do to protect shared state? Answer in one short paragraph with citations.','k':2})
                if r.status_code!=200:raise RuntimeError(f'grounded provider request failed: {r.status_code} {r.json().get("error")}')
                result=r.json(); assert result['status']=='answered' and result['citations'] and result['answer'],result.get('status')
                for citation in result['citations']:
                    assert '['+citation['label']+']' in result['answer']
                    stored=await pool.fetchval('SELECT content FROM knowledge_chunks WHERE id=$1::text::uuid',citation['chunk_id']);assert stored==citation['content']
                ledger=await pool.fetchval("SELECT count(*) FROM llm_usage_attempts WHERE request_id=$1::text::uuid AND task='rag_answer' AND prompt_version='f5-rag-v1' AND status='success'",result['llm_request_id']);assert ledger==1
                print('PASS: Real grounded inference and citation identity:',result['provider'],flush=True)
                print('Answer:',result['answer'],flush=True)
                print('Provider usage:',json.dumps(result['usage']),flush=True)
            else:print('SKIPPED: real grounded LLM inference (use --live explicitly)',flush=True)
        async with httpx.AsyncClient(base_url='http://backend:8080',timeout=20,trust_env=False) as c:
            assert (await c.get('/api/v1/rag/status')).status_code==401
            pw=secrets.token_urlsafe(24)
            r=await c.post('/api/v1/auth/register',json={'display_name':'F5 Smoke Test','email':email,'password':pw});assert r.status_code==201,r.status_code
            r=await c.post('/api/v1/auth/login',json={'email':email,'password':pw});assert r.status_code==200,r.status_code
            r=await c.get('/api/v1/rag/status',headers={'Authorization':'Bearer '+r.json()['access_token']});assert r.status_code==200 and r.json()['status']=='indexed',r.status_code
            print('PASS: JWT-protected Go RAG status endpoint',flush=True)
    finally:
        await pool.execute('DELETE FROM users WHERE email=$1',email)
        await pool.close()
    print('ALL F5 LOCAL INTEGRATION CHECKS PASSED',flush=True)

asyncio.run(main())
