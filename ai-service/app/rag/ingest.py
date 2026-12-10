"""Operator-only local ingestion; no URL fetching or public upload API."""
import argparse
import asyncio
import json
import os
from pathlib import Path
from .documents import parse,chunk_sections
from .embedding import Embedder,MODEL,REVISION
from .store import ingest

async def run(manifest):
    import asyncpg
    manifest=Path(manifest).resolve(); folder=manifest.parent
    entries=json.loads(manifest.read_text())
    if not isinstance(entries,list) or not 1<=len(entries)<=50:raise ValueError('invalid manifest size')
    pool=await asyncpg.create_pool(os.environ['DATABASE_URL'],min_size=1,max_size=2,command_timeout=15)
    try:
        embed=Embedder()
        for meta in entries:
            if meta.get('approved') is not True:raise ValueError('explicit license approval required')
            path=(folder/meta['file']).resolve()
            if not path.is_relative_to(folder):raise ValueError('file outside manifest directory')
            sections=parse(path); chunks=chunk_sections(sections,embed.count)
            vectors=embed.embed([c.text for c in chunks])
            result=await ingest(pool,meta,sections,chunks,vectors)
            repeat=await ingest(pool,meta,sections,chunks,vectors)
            actual=await pool.fetchval("SELECT count(*) FROM knowledge_chunks c JOIN embedding_models m ON m.id=c.embedding_model_id WHERE c.document_id=$1::text::uuid AND m.provider='local-onnx' AND m.model_name=$2 AND m.model_revision=$3",result['document_id'],MODEL,REVISION)
            if result!=repeat or actual!=len(chunks):raise RuntimeError('ingestion idempotence failed')
            print('PASS: ingested',meta['title'],result['chunks'],'chunks',flush=True)
    finally:
        await pool.close()

if __name__=='__main__':
    p=argparse.ArgumentParser();p.add_argument('manifest',nargs='?',default=str(Path(__file__).parent/'seed/manifest.json'))
    asyncio.run(run(p.parse_args().manifest))
