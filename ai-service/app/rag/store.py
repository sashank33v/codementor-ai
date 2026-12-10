import hashlib
import json
import re
from urllib.parse import urlsplit
from .embedding import MODEL, REVISION


def sha(text):
    return hashlib.sha256(text.encode()).hexdigest()


def https_url(url):
    p = urlsplit(url)
    if p.scheme != 'https' or not p.hostname or p.username or p.password or len(url) > 2000:
        raise ValueError('invalid source URL')
    return url


async def ingest(pool, meta, sections, chunks, vectors):
    if len(chunks) != len(vectors) or not chunks:
        raise ValueError('invalid embedding batch')
    for key in ('base_url', 'document_url', 'license_url'):
        https_url(meta[key])
    if meta.get('approved') is not True or not meta.get('license_name', '').strip():
        raise ValueError('source permission required')
    if meta.get('source_type') not in ('official_documentation', 'official_tutorial', 'licensed_reference'):
        raise ValueError('invalid source type')
    content = '\n\n'.join(s.heading+'\n'+s.text for s in sections)
    digest = sha(content)
    async with pool.acquire() as conn, conn.transaction():
        await conn.execute('SELECT pg_advisory_xact_lock(hashtext($1))', meta['language']+'|'+meta['base_url'])
        language = await conn.fetchval('SELECT id FROM programming_languages WHERE slug=$1', meta['language'])
        if language is None:
            raise ValueError('unknown language')
        model = await conn.fetchval('''INSERT INTO embedding_models(provider,model_name,model_revision,dimensions,is_active)
            VALUES('local-onnx',$1,$2,384,true) ON CONFLICT(provider,model_name,model_revision)
            DO UPDATE SET is_active=true RETURNING id''', MODEL, REVISION)
        source = await conn.fetchrow('SELECT id,ingestion_allowed,is_active,license_name,license_url FROM knowledge_sources WHERE language_id=$1 AND base_url=$2', language, meta['base_url'])
        if source:
            if not source['ingestion_allowed'] or not source['is_active'] or source['license_name'] != meta['license_name'] or source['license_url'] != meta['license_url']:
                raise ValueError('existing source disabled or license mismatch; review administratively')
            sid = source['id']
        else:
            sid = await conn.fetchval('''INSERT INTO knowledge_sources(language_id,name,base_url,source_type,license_name,license_url,ingestion_allowed)
                VALUES($1,$2,$3,$4,$5,$6,true) RETURNING id''', language, meta['name'], meta['base_url'], meta['source_type'], meta['license_name'], meta['license_url'])
        doc = await conn.fetchval('''INSERT INTO knowledge_documents(source_id,title,document_url,document_version,content,content_hash,metadata)
            VALUES($1,$2,$3,$4,$5,$6,$7::jsonb) ON CONFLICT(source_id,document_url,content_hash)
            DO UPDATE SET is_active=true RETURNING id''', sid, meta['title'], meta['document_url'], meta.get('version'), content, digest, json.dumps({'parser':'f5-v1','references':meta.get('references',[])}))
        await conn.execute('UPDATE knowledge_documents SET is_active=false WHERE source_id=$1 AND document_url=$2 AND id<>$3', sid, meta['document_url'], doc)
        for i,(chunk,vector) in enumerate(zip(chunks,vectors)):
            await conn.execute('''INSERT INTO knowledge_chunks(document_id,embedding_model_id,chunk_index,heading,anchor_url,content,content_hash,token_count,embedding,metadata)
                VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9::text::vector,$10::jsonb)
                ON CONFLICT(document_id,embedding_model_id,chunk_index) DO NOTHING''', doc, model, i, chunk.heading, meta['document_url'], chunk.text, sha(chunk.text), chunk.tokens, vector, json.dumps({'location':chunk.location,'chunker':'f5-v1'}))
        await conn.execute('UPDATE knowledge_sources SET last_synced_at=now() WHERE id=$1',sid)
        return {'document_id':str(doc),'chunks':len(chunks)}


BASE = '''FROM knowledge_chunks c JOIN knowledge_documents d ON d.id=c.document_id
 JOIN knowledge_sources s ON s.id=d.source_id JOIN programming_languages l ON l.id=s.language_id
 JOIN embedding_models m ON m.id=c.embedding_model_id
 WHERE l.slug=$2 AND m.provider='local-onnx' AND m.model_name=$3 AND m.model_revision=$4
 AND m.is_active AND d.is_active AND s.is_active AND s.ingestion_allowed'''
SELECT = '''SELECT c.id::text AS chunk_id,c.heading,c.content,c.metadata::text AS metadata,d.title,
 d.document_url,s.name AS source_name,s.license_name,1-(c.embedding <=> $1::text::vector) AS similarity '''


def terms(text):
    stop = {'the','and','for','with','from','does','what','how','why','when','where','are','this','that','can','could','would','should','you','your','into','have','has','not','but','about','explain'}
    return [word for word in dict.fromkeys(re.findall(r'[a-z0-9_]{2,40}', text.lower())) if word not in stop][:32]


def rerank(vector_rows, lexical_rows, query, k):
    byid, scores = {}, {}
    for rows in (vector_rows, lexical_rows):
        for rank,row in enumerate(rows,1):
            key=row['chunk_id']; byid[key]=dict(row)
            scores[key]=scores.get(key,0)+1/(60+rank)
    q=set(terms(query)); result=[]; seen=set()
    for key in sorted(scores,key=lambda x:(-scores[x],x)):
        row=byid[key]
        similarity=float(row['similarity'])
        overlap=len(q & set(re.findall(r'[a-z0-9_]{2,40}',row['content'].lower())))
        if similarity < .60 or (similarity < .70 and overlap < 1):
            continue
        digest=sha(row['content'])
        if digest in seen: continue
        seen.add(digest)
        row['similarity']=max(-1.,min(1.,similarity)); row['rank']=len(result)+1
        row['fusion_score']=round(scores[key],6)
        row['location']=json.loads(row.pop('metadata')).get('location','')
        result.append(row)
        if len(result)>=k: break
    return result


async def retrieve(pool, vector, language, query, k):
    args=(vector, language, MODEL, REVISION)
    # Exact search over the filtered corpus for deterministic small-corpus recall.
    # Existing HNSW index retained for later large-corpus ANN tuning.
    async with pool.acquire() as conn, conn.transaction():
        await conn.execute('SET LOCAL statement_timeout=5000')
        await conn.execute('SET LOCAL enable_indexscan=off')
        vectors=await conn.fetch(SELECT+BASE+' ORDER BY c.embedding <=> $1::text::vector,c.id LIMIT 24',*args)
        lexical=[]
        words=terms(query)
        if words:
            lexical=await conn.fetch(SELECT+BASE+" AND to_tsvector('simple',c.content) @@ to_tsquery('simple',$5) ORDER BY ts_rank_cd(to_tsvector('simple',c.content),to_tsquery('simple',$5)) DESC,c.id LIMIT 24",*args,' | '.join(words))
    return rerank(vectors,lexical,query,k)
