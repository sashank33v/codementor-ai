import asyncio
import json
from types import SimpleNamespace
from zipfile import ZipFile
import pytest
import httpx
from fastapi import FastAPI
from app.rag.documents import markdown,parse,chunk_sections,Section
from app.rag.embedding import vector_literal
from app.rag.store import rerank,https_url,terms
from app.rag.service import grounded,RAGError,RAGService,Ask
from app.rag.routes import router
from app.llm.models import Generation
from app.llm.prompts import build_prompt,prompt_version


def counter(s):return len(s.split())

def hit(key,content='mutex shared state',similarity=.85):
    return {'chunk_id':key,'content':content,'similarity':similarity,'metadata':'{}','title':'notes','heading':'Mutex','document_url':'https://example.invalid/','source_name':'test','license_name':'test'}


def test_markdown_fence():
    s=markdown('# Intro\nParagraph\n```python\n# not a heading\nprint(1)\n```\n## Next\nDone')
    assert [x.heading for x in s]==['Intro','Next']
    assert '# not a heading' in s[0].text


def test_chunking_overlap():
    words=' '.join(f'word{i}' for i in range(300))
    chunks=chunk_sections([Section('heading',words,'page=1')],counter,limit=35,overlap=6)
    assert len(chunks)>1 and all(c.tokens<=35 and c.location=='page=1' for c in chunks)
    allwords=set(' '.join(c.text for c in chunks).split());assert set(words.split())<=allwords
    assert set(chunks[0].text.split()[1:])&set(chunks[1].text.split()[1:])


def test_docx(tmp_path):
    p=tmp_path/'a.docx'
    with ZipFile(p,'w') as z:z.writestr('word/document.xml','<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Title</w:t></w:r></w:p><w:p><w:r><w:t>Body text</w:t></w:r></w:p></w:body></w:document>')
    assert parse(p)[0].heading=='Title' and parse(p)[0].text=='Body text'


def test_plain_text(tmp_path):
    p=tmp_path/'x.txt';p.write_text('A sentence.');assert parse(p)[0].text=='A sentence.'
    p.write_text('');
    with pytest.raises(ValueError):parse(p)


def test_pdf_empty(tmp_path):
    from pypdf import PdfWriter
    p=tmp_path/'blank.pdf';w=PdfWriter();w.add_blank_page(width=100,height=100);w.write(p)
    with pytest.raises(ValueError,match='no extractable text'):parse(p)


@pytest.mark.parametrize('v',[[0]*384,[1,2],[float('nan')]*384])
def test_bad_vector(v):
    with pytest.raises(ValueError):vector_literal(v)


def test_vector():assert len(json.loads(vector_literal([1]+[0]*383)))==384


def test_ranking():
    a,b,c=hit('a'),hit('b','mutex lock'),hit('c','unrelated',.1)
    result=rerank([a,b,c],[b], 'mutex lock',3)
    assert [r['chunk_id'] for r in result]==['b','a']
    assert result[0]['rank']==1


def test_dedup():assert len(rerank([hit('a'),hit('b')],[],'mutex',6))==1


def test_source_validation():
    assert https_url('https://example.invalid/x')
    for url in ('file:///etc/passwd','http://example.invalid','https://user:pass@example.invalid'):
        with pytest.raises(ValueError):https_url(url)
    assert terms("x 'mutex' | SQL; mutex")==['mutex','sql']


def test_citations():
    h=[hit('a'),hit('b')]
    r=grounded('Mutex protects shared state. [S1]',h);assert r['citations'][0]['chunk_id']=='a'
    for answer in ('invented [S3]','missing citation','first [S1]\n\nsecond'):
        with pytest.raises(RAGError):grounded(answer,h)
    assert grounded('INSUFFICIENT_CONTEXT',h)['answer'] is None


def test_prompt():
    req=Generation(task='rag_answer',user_input='what is mutex?',output='json')
    assert prompt_version(req)=='f5-rag-v1' and 'ONLY' in build_prompt(req)[0]
    assert prompt_version(Generation(task='probe',user_input='x'))=='f4-v1'


def test_no_evidence_no_llm():
    class LLM:
        async def complete(self,*args):pytest.fail('no inference without evidence')
    class S(RAGService):
        async def search(self,req):return []
    r=asyncio.run(S(None,LLM()).answer(Ask(query='question',language='go')))
    assert r['status']=='insufficient_context'


def test_internal_auth():
    async def run():
        class Stub:
            async def search(self,req):return []
        app=FastAPI();app.state.llm=SimpleNamespace(settings=SimpleNamespace(token='ab'*32));app.state.rag=Stub();app.include_router(router)
        async with httpx.AsyncClient(transport=httpx.ASGITransport(app=app),base_url='http://test') as c:
            path='/internal/rag/retrieve';headers={'Authorization':'Bearer '+'ab'*32}
            assert (await c.post(path,json={})).status_code==401
            assert (await c.post(path,json={'query':'mutex','language':'go','k':20},headers=headers)).status_code==400
            assert (await c.post(path,json={'query':'mutex','language':'go','arbitrary_url':'https://example.invalid'},headers=headers)).status_code==400
            assert (await c.post(path,json={'query':'mutex','language':'go'},headers=headers)).json()=={'hits':[]}
    asyncio.run(run())


def test_answer_uses_only_server_selected_citations():
    class LLM:
        async def complete(self,req):
            assert req.task=='rag_answer' and json.loads(req.context)[0]['label']=='S1'
            return {'structured':{'answer':'Use a mutex. [S1]'},'request_id':'test','provider':'gemini','usage':{}}
    class S(RAGService):
        async def search(self,req):return [hit('a')]
    result=asyncio.run(S(None,LLM()).answer(Ask(query='question',language='go')))
    assert result['citations'][0]['chunk_id']=='a' and result['provider']=='gemini'
