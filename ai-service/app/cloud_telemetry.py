"""Opt-in bounded metrics and sanitized event logs; no prompt or source export."""
import base64
import logging
import os
import time
import uuid
from urllib.parse import unquote

ENDPOINT = "https://otlp-gateway-prod-ap-south-1.grafana.net/otlp"
BUCKETS = (.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 120, 480)
PROVIDERS = {"gemini", "groq", "ollama"}
METHODS = {"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}
ERRORS = {"rate_limited", "unavailable", "provider_configuration", "upstream_failure", "response_too_large", "invalid_response", "provider_timeout", "connection_failure", "content_blocked", "incomplete_response", "invalid_structured_output", "provider_rejected"}


def authorization(raw):
    key, sep, value = raw.strip().partition("=")
    auth = unquote(value)
    if not sep or key.lower() != "authorization" or not auth.startswith("Basic ") or "\r" in auth or "\n" in auth:
        raise ValueError("invalid OTLP authorization")
    try:
        user, secret = base64.b64decode(auth[6:], validate=True).split(b":", 1)
        if not user or not secret:
            raise ValueError
    except Exception:
        raise ValueError("invalid OTLP authorization") from None
    return auth


def rss_bytes():
    try:
        with open("/proc/self/status", encoding="ascii") as f:
            for line in f:
                if line.startswith("VmRSS:"):
                    return int(line.split()[1]) * 1024
    except (OSError, ValueError, IndexError):
        pass
    return None


def request_labels(scope, status):
    # The framework route object is populated during routing, not from the raw URL.
    route = getattr(scope.get("route"), "path", None)
    if not isinstance(route, str) or not route.startswith("/") or len(route) > 160:
        route = "unmatched"
    method = scope.get("method")
    return {"route": route, "method": method if method in METHODS else "OTHER", "status": str(status)}


class CloudTelemetry:
    @classmethod
    def start(cls):
        if os.getenv("CODEMENTOR_OTEL_ENABLED") != "true":
            return None
        if os.getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != ENDPOINT or os.getenv("OTEL_EXPORTER_OTLP_PROTOCOL") != "http/protobuf" or os.getenv("OTEL_SERVICE_NAME") != "codementor-ai-service":
            raise ValueError("invalid cloud telemetry configuration")
        return cls(authorization(os.getenv("OTEL_EXPORTER_OTLP_HEADERS", "")))

    def __init__(self, auth):
        from opentelemetry.sdk.resources import Resource
        from opentelemetry.sdk.metrics import MeterProvider
        from opentelemetry.sdk.metrics.export import PeriodicExportingMetricReader
        from opentelemetry.sdk.metrics.view import View, ExplicitBucketHistogramAggregation
        from opentelemetry.metrics import Observation
        from opentelemetry.sdk._logs import LoggerProvider
        from opentelemetry._logs import SeverityNumber
        from opentelemetry.sdk._logs.export import BatchLogRecordProcessor
        from opentelemetry.exporter.otlp.proto.http.metric_exporter import OTLPMetricExporter
        from opentelemetry.exporter.otlp.proto.http._log_exporter import OTLPLogExporter
        import requests

        class NoRedirectSession(requests.Session):
            def request(self, *args, **kwargs):
                kwargs["allow_redirects"] = False
                return super().request(*args, **kwargs)

        self.sessions = [NoRedirectSession(), NoRedirectSession()]
        for s in self.sessions:
            s.trust_env = False
        # Prevent exporter diagnostics from printing remote response bodies.
        logging.getLogger("opentelemetry.exporter.otlp.proto.http").setLevel(logging.CRITICAL + 1)
        resource = Resource({"service.name": "codementor-ai-service", "service.instance.id": uuid.uuid4().hex, "deployment.environment.name": "production"})
        headers = {"Authorization": auth}
        reader = PeriodicExportingMetricReader(OTLPMetricExporter(endpoint=ENDPOINT + "/v1/metrics", headers=headers, timeout=5, session=self.sessions[0]), export_interval_millis=60000, export_timeout_millis=5000)
        self.mp = MeterProvider(resource=resource, metric_readers=[reader], shutdown_on_exit=False, views=[
            View(instrument_name="codementor_http_duration", aggregation=ExplicitBucketHistogramAggregation(BUCKETS)),
            View(instrument_name="codementor_llm_duration", aggregation=ExplicitBucketHistogramAggregation(BUCKETS)),
        ])
        self.lp = LoggerProvider(resource=resource, shutdown_on_exit=False)
        self.lp.add_log_record_processor(BatchLogRecordProcessor(OTLPLogExporter(endpoint=ENDPOINT + "/v1/logs", headers=headers, timeout=5, session=self.sessions[1]), max_queue_size=256, max_export_batch_size=64, schedule_delay_millis=10000, export_timeout_millis=5000))
        self.logger = self.lp.get_logger("codementor.cloud")
        self.severity = SeverityNumber
        m = self.mp.get_meter("codementor.cloud")
        self.requests = m.create_counter("codementor_http_requests")
        self.latency = m.create_histogram("codementor_http_duration", unit="s")
        self.attempts = m.create_counter("codementor_llm_attempts")
        self.provider_latency = m.create_histogram("codementor_llm_duration", unit="s")
        self.tokens = m.create_counter("codementor_llm_known_tokens")
        self.unknown = m.create_counter("codementor_llm_unknown_usage")
        def rss(_):
            n = rss_bytes()
            return [] if n is None else [Observation(n)]
        m.create_observable_gauge("codementor_process_resident_memory", callbacks=[rss], unit="By")
        m.create_observable_counter("codementor_process_cpu", callbacks=[lambda _: [Observation(time.process_time())]], unit="s")

    def http(self, scope, status, elapsed):
        a = request_labels(scope, status)
        if a["route"] in {"/health", "/ready", "/readiness"} and status < 400:
            return
        self.requests.add(1, a)
        self.latency.record(elapsed, a)
        level = self.severity.ERROR if status >= 500 else self.severity.WARN if status >= 400 else self.severity.INFO
        self.logger.emit(timestamp=time.time_ns(), severity_number=level, severity_text=level.name, body="http_request", attributes={**a, "duration_ms": round(elapsed * 1000, 2)})

    def attempt(self, provider, status, error, usage, latency_ms):
        p = provider if provider in PROVIDERS else "other"
        s = status if status in {"success", "failed"} else "other"
        a = {"provider": p, "status": s}
        self.attempts.add(1, a)
        self.provider_latency.record(latency_ms / 1000, a)
        if usage.total_tokens is None:
            self.unknown.add(1, a)
        else:
            self.tokens.add(usage.total_tokens, {**a, "kind": "total"})
        for kind, n in (("input", usage.input_tokens), ("output", usage.output_tokens)):
            if n is not None:
                self.tokens.add(n, {**a, "kind": kind})
        level = self.severity.WARN if s == "failed" else self.severity.INFO
        self.logger.emit(timestamp=time.time_ns(), severity_number=level, severity_text=level.name, body="llm_attempt", attributes={**a, "error_code": error if error in ERRORS else "none" if error is None else "other", "duration_ms": latency_ms})

    def close(self):
        from concurrent.futures import ThreadPoolExecutor, wait
        executor = ThreadPoolExecutor(max_workers=2)
        jobs = [executor.submit(self.mp.shutdown, timeout_millis=5000), executor.submit(self.lp.shutdown)]
        wait(jobs, timeout=6)
        executor.shutdown(wait=False)
        for session in self.sessions:
            session.close()


def safe_attempt(telemetry, *args):
    if telemetry is not None:
        try:
            telemetry.attempt(*args)
        except Exception:
            logging.getLogger("uvicorn.error").warning("cloud telemetry recording failed")


class CloudHTTPMiddleware:
    def __init__(self, app):
        self.app = app

    async def __call__(self, scope, receive, send):
        if scope["type"] != "http":
            return await self.app(scope, receive, send)
        status = 500
        start = time.monotonic()
        async def capture(message):
            nonlocal status
            if message["type"] == "http.response.start":
                status = message["status"]
            await send(message)
        try:
            await self.app(scope, receive, capture)
        finally:
            telemetry = getattr(scope["app"].state, "cloud_telemetry", None)
            if telemetry is not None:
                try:
                    telemetry.http(scope, status, time.monotonic() - start)
                except Exception:
                    logging.getLogger("uvicorn.error").warning("cloud telemetry recording failed")
