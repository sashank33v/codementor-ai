import asyncio
import json
from types import SimpleNamespace
from uuid import uuid4
import httpx
import pytest
from fastapi import FastAPI
from app.llm.models import Generation, LLMError
from app.llm.settings import ProviderConfig, LLMSettings, load_llm_settings
from app.llm.service import LLMService
from app.llm.routes import router

TOKEN = "ab" * 32


class MemoryLedger:
    def __init__(self):
        self.rows = []
    async def reserve(self, rid, number, req, provider, system):
        self.rows.append([rid, number, provider.name, "started"])
    async def finish(self, rid, number, status, error, usage, latency):
        self.rows[-1][3:] = [status, error, usage, latency]


def gemini(text='{"answer":"42"}', reason="STOP"):
    return {"candidates":[{"finishReason":reason,"content":{"parts":[{"text":"private thought","thought":True},{"text":text}]}}],"usageMetadata":{"promptTokenCount":20,"candidatesTokenCount":5,"thoughtsTokenCount":3,"cachedContentTokenCount":2,"totalTokenCount":28}}


def groq(text='{"answer":"42"}'):
    return {"choices":[{"finish_reason":"stop","message":{"content":text}}],"usage":{"prompt_tokens":10,"completion_tokens":6,"total_tokens":16,"completion_tokens_details":{"reasoning_tokens":2}}}


def ollama():
    return {"done":True,"done_reason":"stop","message":{"content":"42"},"prompt_eval_count":8,"eval_count":2}


def req(**kwargs):
    return Generation(task="probe",user_input="20+22",output="json",**kwargs)


def run_test(handler, providers, test, ledger=None):
    async def main():
        ledger_obj = ledger or MemoryLedger()
        client = httpx.AsyncClient(transport=httpx.MockTransport(handler), trust_env=False)
        svc = LLMService(LLMSettings(TOKEN,tuple(providers),100),None,client,ledger_obj)
        try:
            await test(svc,ledger_obj)
        finally:
            await svc.close()
    asyncio.run(main())


@pytest.mark.parametrize("name", ["gemini","groq","ollama"])
def test_provider_adapters(name):
    def handler(request):
        body=json.loads(request.content)
        if name=="gemini":
            assert request.headers["x-goog-api-key"]=="fake"
            assert request.url.host=="generativelanguage.googleapis.com"
            assert body["generationConfig"]["responseMimeType"]=="application/json"
            return httpx.Response(200,json=gemini())
        if name=="groq":
            assert request.headers["authorization"]=="Bearer fake"
            assert body["max_completion_tokens"]==512
            assert body["response_format"]=={"type":"json_object"}
            return httpx.Response(200,json=groq())
        assert request.url.path=="/api/chat" and body["stream"] is False
        return httpx.Response(200,json=ollama())
    async def verify(svc,ledger):
        result=await svc.complete(req() if name!="ollama" else Generation(task="probe",user_input="20+22"))
        assert result["provider"]==name
        assert result["known_total_tokens"]=={"gemini":28,"groq":16,"ollama":10}[name]
        assert result["usage_complete"] and ledger.rows[0][3]=="success"
        if name=="gemini":
            assert result["usage"]["reasoning_tokens"]==3 and result["structured"]=={"answer":"42"}
    run_test(handler,[ProviderConfig(name,"test","fake","http://localhost:11434")],verify)


def test_fallback_and_unknown_usage():
    calls=[]
    def handler(request):
        calls.append(request.url.host)
        if request.url.host.startswith("generativelanguage"):
            return httpx.Response(429,headers={"retry-after":"60"})
        return httpx.Response(200,json=groq())
    async def verify(svc,ledger):
        result=await svc.complete(req())
        assert result["provider"]=="groq" and len(calls)==2
        assert not result["usage_complete"] and result["known_total_tokens"]==16
        assert ledger.rows[0][4]=="rate_limited"
    run_test(handler,[ProviderConfig("gemini","test","fake"),ProviderConfig("groq","test","fake")],verify)


def test_invalid_json_usage_retained():
    def handler(request):
        if request.url.host.startswith("generativelanguage"):
            return httpx.Response(200,json=gemini('{"answer":"a","answer":"b"}'))
        return httpx.Response(200,json=groq())
    async def verify(svc,ledger):
        result=await svc.complete(req())
        assert result["known_total_tokens"]==44 and result["usage_complete"]
        assert ledger.rows[0][4]=="invalid_structured_output"
    run_test(handler,[ProviderConfig("gemini","test","fake"),ProviderConfig("groq","test","fake")],verify)


def test_no_fallback_on_safety():
    calls=[]
    def handler(request):
        calls.append(request)
        return httpx.Response(200,json=gemini(reason="SAFETY"))
    async def verify(svc,ledger):
        with pytest.raises(LLMError,match="content_blocked"):
            await svc.complete(req())
        assert len(calls)==1 and ledger.rows[0][5].total_tokens==28
    run_test(handler,[ProviderConfig("gemini","test","fake"),ProviderConfig("groq","test","fake")],verify)


def test_bounded_retry():
    calls=[]
    def handler(request):
        calls.append(request)
        return httpx.Response(503) if len(calls)==1 else httpx.Response(200,json=gemini())
    async def verify(svc,ledger):
        result=await svc.complete(req())
        assert len(calls)==2 and len(result["attempts"])==2
    run_test(handler,[ProviderConfig("gemini","test","fake")],verify)


def test_budget_prevents_provider_request():
    class Exhausted(MemoryLedger):
        async def reserve(self,*args):
            raise LLMError("daily_budget_exhausted")
    def handler(request):
        pytest.fail("provider should not be called")
    async def verify(svc,ledger):
        with pytest.raises(LLMError,match="daily_budget_exhausted"):
            await svc.complete(req())
    run_test(handler,[ProviderConfig("gemini","test","fake")],verify,Exhausted())


def test_configuration(monkeypatch):
    monkeypatch.setenv("LLM_ENABLED","false")
    assert not load_llm_settings().providers
    monkeypatch.setenv("LLM_ENABLED","true")
    monkeypatch.setenv("LLM_INTERNAL_TOKEN","bad")
    with pytest.raises(ValueError): load_llm_settings()
    monkeypatch.setenv("LLM_INTERNAL_TOKEN",TOKEN)
    monkeypatch.setenv("LLM_PROVIDER_ORDER","gemini")
    monkeypatch.setenv("GEMINI_MODEL","test")
    monkeypatch.setenv("GEMINI_API_KEY","fake")
    assert load_llm_settings().providers[0].name=="gemini"


def test_internal_api_auth_and_validation():
    def handler(request): return httpx.Response(200,json=gemini())
    async def verify(svc,ledger):
        app=FastAPI();app.state.llm=svc;app.include_router(router)
        async with httpx.AsyncClient(transport=httpx.ASGITransport(app=app),base_url="http://test") as client:
            headers={"Authorization":"Bearer "+TOKEN}
            path="/internal/llm/generate"
            assert (await client.post(path,json={})).status_code==401
            assert (await client.get("/internal/llm/status",headers=headers)).json()["status"]=="configured"
            assert (await client.post(path,headers=headers,json={"task":"probe","user_input":"x","api_key":"secret"})).status_code==400
            assert (await client.post(path,headers=headers|{"Content-Type":"application/json"},content='{"task":"probe","user_input":"x","user_input":"y"}')).status_code==400
            assert (await client.post(path,headers=headers|{"Content-Type":"application/json"},content=b"x"*65537)).status_code==413
            result=await client.post(path,headers=headers,json={"task":"probe","user_input":"20+22","output":"json","user_id":str(uuid4())})
            assert result.status_code==200 and result.json()["structured"]=={"answer":"42"}
    run_test(handler,[ProviderConfig("gemini","test","fake")],verify)


def test_groq_403_fallback_to_local():
    def handler(request):
        if request.url.host == 'api.groq.com':
            return httpx.Response(403)
        return httpx.Response(200,json=ollama())
    async def verify(svc,ledger):
        result=await svc.complete(Generation(task='probe',user_input='20+22'))
        assert result['provider']=='ollama' and ledger.rows[0][4]=='provider_configuration'
    run_test(handler,[ProviderConfig('groq','test','fake'),ProviderConfig('ollama','test','','http://localhost:11434')],verify)


def test_timeout_fallback():
    def handler(request):
        if request.url.host.startswith('generativelanguage'):
            raise httpx.ReadTimeout('simulated timeout',request=request)
        return httpx.Response(200,json=groq())
    async def verify(svc,ledger):
        result=await svc.complete(req())
        assert result['provider']=='groq' and ledger.rows[0][4]=='provider_timeout'
    run_test(handler,[ProviderConfig('gemini','test','fake'),ProviderConfig('groq','test','fake')],verify)


def test_no_provider():
    def handler(request): pytest.fail('no provider call expected')
    async def verify(svc,ledger):
        with pytest.raises(LLMError,match='no_provider_configured'):
            await svc.complete(req())
        assert not ledger.rows
    run_test(handler,[],verify)
