import logging
from fastapi import APIRouter, Request
from pydantic import ValidationError
from app.llm.routes import authorized,response
from app.llm.models import LLMError
from app.llm.service import unique_object
from .service import Ask,Search,RAGError
from .embedding import MODEL,REVISION
import json

router=APIRouter(prefix='/internal/rag',include_in_schema=False)
logger=logging.getLogger('uvicorn.error')

@router.get('/status')
async def status(request: Request):
    if not authorized(request): return response(401,{'error':'authentication_required'})
    try:
        count=await request.app.state.database_pool.fetchval('''SELECT count(*) FROM knowledge_chunks c JOIN embedding_models m ON c.embedding_model_id=m.id JOIN knowledge_documents d ON c.document_id=d.id JOIN knowledge_sources s ON d.source_id=s.id WHERE m.provider='local-onnx' AND m.model_name=$1 AND m.model_revision=$2 AND m.is_active AND d.is_active AND s.is_active AND s.ingestion_allowed''',MODEL,REVISION)
        return response(200,{'status':'indexed' if count else 'empty','chunks':count,'model':MODEL,'revision':REVISION})
    except Exception:
        return response(503,{'error':'rag_unavailable'})

async def handle(request,ask):
    if not authorized(request): return response(401,{'error':'authentication_required'})
    if request.headers.get('content-type','').split(';',1)[0].strip().lower()!='application/json': return response(415,{'error':'invalid_content_type'})
    data=bytearray()
    async for chunk in request.stream():
        data.extend(chunk)
        if len(data)>8192:return response(413,{'error':'request_too_large'})
    try:
        json.loads(data,object_pairs_hook=unique_object)
        req=(Ask if ask else Search).model_validate_json(data)
    except (ValueError,ValidationError):return response(400,{'error':'invalid_request'})
    try:
        svc=request.app.state.rag
        result=await svc.answer(req) if ask else {'hits':await svc.search(req)}
        return response(200,result)
    except RAGError as e:
        return response(429 if str(e)=='busy' else 400 if str(e)=='invalid_query' else 422,{'error':str(e)})
    except LLMError as e:
        return response(429 if e.code in {'busy','daily_budget_exhausted'} else 422 if e.code=='content_blocked' else 503,{'error':e.code})
    except Exception as e:
        logger.warning('RAG request failed: %s',type(e).__name__)
        return response(503,{'error':'rag_unavailable'})

@router.post('/retrieve')
async def search(request:Request):return await handle(request,False)

@router.post('/answer')
async def answer(request:Request):return await handle(request,True)
