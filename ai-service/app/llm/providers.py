import json
from datetime import datetime, timezone
from email.utils import parsedate_to_datetime
import httpx
from .models import Completion, Generation, LLMError, Usage
from .settings import ProviderConfig

MAX_RESPONSE = 262144


def count(value):
    return value if type(value) is int and 0 <= value <= 10**9 else None


def obj(value):
    return value if isinstance(value, dict) else {}


def retry_delay(value):
    try:
        return max(0.0, min(3600.0, float(value)))
    except (ValueError, TypeError):
        if not value:
            return 0.0
        try:
            timestamp = parsedate_to_datetime(value)
            if timestamp.tzinfo is None:
                timestamp = timestamp.replace(tzinfo=timezone.utc)
            return max(0.0, min(3600.0, (timestamp - datetime.now(timezone.utc)).total_seconds()))
        except (ValueError, TypeError, OverflowError):
            return 3600.0


async def post(client, url, headers, payload):
    try:
        async with client.stream("POST", url, headers=headers, json=payload) as response:
            status = response.status_code
            if status != 200:
                if status in (429, 503):
                    delay = retry_delay(response.headers.get("retry-after"))
                    raise LLMError("rate_limited" if status == 429 else "unavailable", fallback=True, retry=delay <= 2, delay=delay)
                if status in (401, 403, 404):
                    raise LLMError("provider_configuration", fallback=True)
                if status >= 500:
                    raise LLMError("upstream_failure", fallback=True)
                raise LLMError("provider_rejected")
            body = bytearray()
            async for chunk in response.aiter_bytes():
                body.extend(chunk)
                if len(body) > MAX_RESPONSE:
                    raise LLMError("response_too_large", fallback=True)
            try:
                data = json.loads(body)
            except (ValueError, UnicodeError):
                raise LLMError("invalid_response", fallback=True) from None
            if not isinstance(data, dict):
                raise LLMError("invalid_response", fallback=True)
            return data
    except httpx.TimeoutException:
        raise LLMError("provider_timeout", fallback=True) from None
    except httpx.RequestError:
        raise LLMError("connection_failure", fallback=True) from None


async def generate(client: httpx.AsyncClient, provider: ProviderConfig, req: Generation, system: str, user: str) -> Completion:
    messages = [{"role": "system", "content": system}, {"role": "user", "content": user}]
    if provider.name == "gemini":
        config = {"maxOutputTokens": req.max_output_tokens}
        if req.output == "json":
            config["responseMimeType"] = "application/json"
        data = await post(client, f"https://generativelanguage.googleapis.com/v1beta/models/{provider.model}:generateContent", {"x-goog-api-key": provider.key}, {
            "systemInstruction": {"parts": [{"text": system}]},
            "contents": [{"role": "user", "parts": [{"text": user}]}],
            "generationConfig": config,
        })
        u = obj(data.get("usageMetadata"))
        usage = Usage(count(u.get("promptTokenCount")), count(u.get("candidatesTokenCount")), count(u.get("totalTokenCount")), count(u.get("thoughtsTokenCount")), count(u.get("cachedContentTokenCount")))
        if obj(data.get("promptFeedback")).get("blockReason"):
            raise LLMError("content_blocked", usage=usage)
        try:
            candidate = data["candidates"][0]
            reason = candidate.get("finishReason")
            if reason in {"SAFETY", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII", "RECITATION"}:
                raise LLMError("content_blocked", usage=usage)
            if reason != "STOP":
                raise LLMError("incomplete_response", usage=usage)
            text = "".join(p["text"] for p in candidate["content"]["parts"] if isinstance(p, dict) and not p.get("thought") and isinstance(p.get("text"), str))
        except (KeyError, IndexError, TypeError, AttributeError):
            raise LLMError("invalid_response", fallback=True, usage=usage) from None
    elif provider.name == "groq":
        payload = {"model": provider.model, "messages": messages, "max_completion_tokens": req.max_output_tokens, "stream": False}
        if req.output == "json":
            payload["response_format"] = {"type": "json_object"}
        data = await post(client, "https://api.groq.com/openai/v1/chat/completions", {"Authorization": "Bearer " + provider.key}, payload)
        u = obj(data.get("usage"))
        usage = Usage(count(u.get("prompt_tokens")), count(u.get("completion_tokens")), count(u.get("total_tokens")), count(obj(u.get("completion_tokens_details")).get("reasoning_tokens")), count(obj(u.get("prompt_tokens_details")).get("cached_tokens")))
        try:
            choice = data["choices"][0]
            if choice.get("finish_reason") == "content_filter" or obj(choice.get("message")).get("refusal"):
                raise LLMError("content_blocked", usage=usage)
            if choice.get("finish_reason") != "stop":
                raise LLMError("incomplete_response", usage=usage)
            text = choice["message"]["content"]
        except (KeyError, IndexError, TypeError, AttributeError):
            raise LLMError("invalid_response", fallback=True, usage=usage) from None
    else:
        payload = {"model": provider.model, "messages": messages, "stream": False, "options": {"num_predict": req.max_output_tokens, "num_ctx": 4096}, "keep_alive": 0}
        if req.output == "json":
            payload["format"] = "json"
        data = await post(client, provider.base_url + "/api/chat", {}, payload)
        a, b = count(data.get("prompt_eval_count")), count(data.get("eval_count"))
        usage = Usage(a, b, a + b if a is not None and b is not None else None)
        if data.get("done") is not True or data.get("done_reason") not in (None, "stop"):
            raise LLMError("incomplete_response", usage=usage)
        text = obj(data.get("message")).get("content")
    try:
        valid_text = isinstance(text, str) and bool(text.strip()) and len(text.encode()) <= 65536
    except UnicodeError:
        valid_text = False
    if not valid_text:
        raise LLMError("invalid_response", fallback=True, usage=usage)
    return Completion(text, usage)
