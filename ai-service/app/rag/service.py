import asyncio
import json
import re
from pydantic import BaseModel, ConfigDict, Field
from typing import Literal
from uuid import UUID
from app.llm.models import Generation, LLMError
from .embedding import Embedder
from .store import retrieve


class Search(BaseModel):
    model_config=ConfigDict(extra='forbid',strict=True)
    query: str=Field(min_length=1,max_length=1200)
    language: Literal['bash','c','cpp','csharp','go','java','javascript','kotlin','php','python','ruby','rust','sql','swift','typescript']
    k: int=Field(default=4,ge=1,le=6)


class Ask(Search):
    explanation_language: Literal['english','telgish']='english'
    user_id: UUID|None=None


class RAGError(Exception): pass


def grounded(answer,hits):
    if answer.strip()=='INSUFFICIENT_CONTEXT':
        return {'status':'insufficient_context','answer':None,'citations':[]}
    labels=re.findall(r'\[S(\d+)\]',answer)
    if not labels or any(int(x)<1 or int(x)>len(hits) for x in labels):
        raise RAGError('invalid_citations')
    # Require each nonempty paragraph to contain a valid marker.
    if any(not re.search(r'\[S\d+\]',p) for p in re.split(r'\n\s*\n',answer) if p.strip()):
        raise RAGError('invalid_citations')
    cited=[]
    for n in dict.fromkeys(map(int,labels)):
        hit=hits[n-1]
        cited.append({'label':f'S{n}',**hit})
    return {'status':'answered','answer':answer,'citations':cited}


class RAGService:
    def __init__(self,pool,llm,embedder=None):
        self.pool=pool; self.llm=llm; self.embedder=embedder or Embedder(); self.slots=asyncio.Semaphore(1)

    async def search(self,req):
        if not req.query.strip(): raise RAGError('invalid_query')
        if self.slots.locked(): raise RAGError('busy')
        async with self.slots:
            try:
                vector=(await asyncio.to_thread(self.embedder.embed,[req.query],True))[0]
                return await retrieve(self.pool,vector,req.language,req.query,req.k)
            except ValueError:
                raise RAGError('invalid_query') from None

    async def answer(self,req):
        hits=await self.search(req)
        if not hits: return {'status':'insufficient_context','answer':None,'citations':[]}
        context=json.dumps([{'label':f'S{i}','excerpt':h['content'],'title':h['title']} for i,h in enumerate(hits,1)],ensure_ascii=False)
        if len(context.encode())+len(req.query.encode())>32768:
            raise RAGError('context_budget_exceeded')
        result=await self.llm.complete(Generation(task='rag_answer',user_input=req.query,context=context,explanation_language=req.explanation_language,output='json',max_output_tokens=768,user_id=req.user_id))
        data=grounded(result['structured']['answer'],hits)
        data['llm_request_id']=result['request_id']; data['provider']=result['provider'];data['usage']=result['usage']
        return data
