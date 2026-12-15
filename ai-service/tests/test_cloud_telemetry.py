import asyncio
from types import SimpleNamespace
import pytest
from app.cloud_telemetry import authorization, request_labels, CloudTelemetry, CloudHTTPMiddleware, safe_attempt


def test_auth_and_disabled(monkeypatch):
    assert authorization('Authorization=Basic%20MTIzOnNlY3JldA==') == 'Basic MTIzOnNlY3JldA=='
    for raw in ('', 'Authorization=Basic2lk=', 'Authorization=Bearer xyz', 'Authorization=Basic%20YWJj'):
        with pytest.raises(ValueError):
            authorization(raw)
    monkeypatch.setenv('CODEMENTOR_OTEL_ENABLED', 'false')
    assert CloudTelemetry.start() is None


def test_route_template_not_raw_path():
    scope = {'path': '/private/SECRET', 'query_string': b'token=SECRET', 'method': 'GET', 'route': SimpleNamespace(path='/private/{id}')}
    assert request_labels(scope, 200) == {'route': '/private/{id}', 'method': 'GET', 'status': '200'}
    del scope['route']
    assert request_labels(scope, 404)['route'] == 'unmatched'


def test_middleware_and_attempt_fail_open():
    seen = []
    telemetry = SimpleNamespace(http=lambda scope, status, elapsed: seen.append((request_labels(scope, status), elapsed)))
    async def app(scope, receive, send):
        scope['route'] = SimpleNamespace(path='/test/{id}')
        await send({'type': 'http.response.start', 'status': 201})
    async def send(_):
        pass
    scope = {'type': 'http', 'app': SimpleNamespace(state=SimpleNamespace(cloud_telemetry=telemetry)), 'method': 'POST', 'path': '/test/SECRET'}
    asyncio.run(CloudHTTPMiddleware(app)(scope, None, send))
    assert seen[0][0] == {'route': '/test/{id}', 'method': 'POST', 'status': '201'}
    safe_attempt(SimpleNamespace(attempt=lambda *a: 1/0), 'gemini')


def test_otlp_protobuf_exports_without_network(monkeypatch):
    import requests
    from opentelemetry.proto.collector.metrics.v1.metrics_service_pb2 import ExportMetricsServiceRequest
    from opentelemetry.proto.collector.logs.v1.logs_service_pb2 import ExportLogsServiceRequest
    sent = []
    def send(self, request, **kwargs):
        sent.append((request.url, request.body, request.headers.get('Authorization')))
        response = requests.Response()
        response.status_code = 200
        response._content = b''
        response.request = request
        response.url = request.url
        return response
    monkeypatch.setattr(requests.sessions.Session, 'send', send)
    t = CloudTelemetry('Basic MTIzOnNlY3JldA==')
    try:
        t.http({'route': SimpleNamespace(path='/test/{id}'), 'method': 'GET', 'path': '/test/SECRET'}, 200, .04)
        t.attempt('groq', 'success', None, SimpleNamespace(input_tokens=10, output_tokens=2, total_tokens=12), 100)
        t.attempt('gemini', 'failed', 'provider_configuration', SimpleNamespace(input_tokens=None, output_tokens=None, total_tokens=None), 10)
        t.mp.force_flush(timeout_millis=5000)
        t.lp.force_flush(timeout_millis=5000)
        assert any(url.endswith('/v1/metrics') for url, _, _ in sent)
        assert any(url.endswith('/v1/logs') for url, _, _ in sent)
        names = set()
        for url, body, auth in sent:
            assert auth == 'Basic MTIzOnNlY3JldA=='
            assert b'SECRET' not in body
            if url.endswith('/v1/metrics'):
                data = ExportMetricsServiceRequest.FromString(body)
                names.update(m.name for r in data.resource_metrics for s in r.scope_metrics for m in s.metrics)
            else:
                data = ExportLogsServiceRequest.FromString(body)
                assert data.resource_logs
        assert {'codementor_http_requests', 'codementor_llm_attempts', 'codementor_llm_known_tokens', 'codementor_llm_unknown_usage'} <= names
    finally:
        t.close()
