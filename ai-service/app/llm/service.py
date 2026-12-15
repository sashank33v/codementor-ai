import asyncio
import json
import time
from dataclasses import asdict
from uuid import uuid4
import httpx
from pydantic import ValidationError
from .models import Answer, LLMError, Usage
from .prompts import prompt_version, build_prompt
from .providers import generate
from .ledger import Ledger
from app.cloud_telemetry import safe_attempt


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate JSON key")
        result[key] = value
    return result


class LLMService:
    def __init__(self, settings, pool, client=None, ledger=None, telemetry=None):
        self.telemetry = telemetry
        self.settings = settings
        self.client = client or httpx.AsyncClient(timeout=httpx.Timeout(18, connect=5), follow_redirects=False, trust_env=False, limits=httpx.Limits(max_connections=4, max_keepalive_connections=2))
        self.ledger = ledger or Ledger(pool, settings.daily_limit)
        self.slots = asyncio.Semaphore(2)

    async def close(self):
        await self.client.aclose()

    async def complete(self, req):
        if not self.settings.providers:
            raise LLMError("no_provider_configured")
        if self.slots.locked():
            raise LLMError("busy")
        async with self.slots:
            return await self._complete(req)

    async def _complete(self, req):
        request_id = uuid4()
        system, user = build_prompt(req)
        attempts = []
        last = LLMError("all_providers_failed")
        deadline = time.monotonic() + 55
        for index, provider in enumerate(self.settings.providers):
            # Reserve capacity for other configured providers.
            max_here = 2 if len(self.settings.providers) - index < 3 - len(attempts) else 1
            for retry in range(max_here):
                if len(attempts) >= 3 or deadline - time.monotonic() < 2:
                    raise LLMError("all_providers_failed")
                number = len(attempts) + 1
                await self.ledger.reserve(request_id, number, req, provider, system)
                start = time.monotonic()
                usage = Usage()
                try:
                    async with asyncio.timeout(min(18, max(0.1, deadline - time.monotonic()))):
                        result = await generate(self.client, provider, req, system, user)
                    usage = result.usage
                    structured = None
                    if req.output == "json":
                        try:
                            parsed = json.loads(result.text, object_pairs_hook=unique_object)
                            structured = Answer.model_validate(parsed).model_dump()
                        except (ValueError, ValidationError):
                            raise LLMError("invalid_structured_output", fallback=True, usage=usage) from None
                except TimeoutError:
                    error = LLMError("provider_timeout", fallback=True)
                except LLMError as exc:
                    error = exc
                else:
                    latency = round((time.monotonic() - start) * 1000)
                    await self.ledger.finish(request_id, number, "success", None, usage, latency)
                    safe_attempt(self.telemetry, provider.name, "success", None, usage, latency)
                    attempts.append({"provider": provider.name, "model": provider.model, "status": "success", "usage": asdict(usage), "latency_ms": latency})
                    return {"request_id": str(request_id), "provider": provider.name, "model": provider.model,
                            "prompt_version": prompt_version(req), "text": result.text if structured is None else None,
                            "structured": structured, "usage": asdict(usage), "attempts": attempts,
                            "known_total_tokens": sum(a["usage"]["total_tokens"] or 0 for a in attempts),
                            "usage_complete": all(a["usage"]["total_tokens"] is not None for a in attempts)}
                latency = round((time.monotonic() - start) * 1000)
                await self.ledger.finish(request_id, number, "failed", error.code, error.usage, latency)
                safe_attempt(self.telemetry, provider.name, "failed", error.code, error.usage, latency)
                attempts.append({"provider": provider.name, "model": provider.model, "status": "failed", "error_code": error.code, "usage": asdict(error.usage), "latency_ms": latency})
                last = error
                if not error.fallback:
                    raise error
                if not error.retry or retry + 1 >= max_here:
                    break
                await asyncio.sleep(max(0.25, error.delay))
        raise LLMError("all_providers_failed" if last.fallback else last.code)
