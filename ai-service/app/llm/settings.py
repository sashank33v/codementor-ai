import os
import re
from dataclasses import dataclass
from urllib.parse import urlsplit


@dataclass(frozen=True)
class ProviderConfig:
    name: str
    model: str
    key: str = ""
    base_url: str = ""


@dataclass(frozen=True)
class LLMSettings:
    token: str
    providers: tuple[ProviderConfig, ...]
    daily_limit: int


def load_llm_settings() -> LLMSettings:
    token = os.getenv("LLM_INTERNAL_TOKEN", "")
    enabled = os.getenv("LLM_ENABLED", "false")
    if enabled not in {"true", "false"}:
        raise ValueError("invalid LLM_ENABLED")
    if enabled == "false":
        return LLMSettings(token, (), 100)
    if not re.fullmatch(r"[a-fA-F0-9]{64}", token):
        raise ValueError("invalid LLM_INTERNAL_TOKEN")
    order = os.getenv("LLM_PROVIDER_ORDER", "gemini,groq,ollama").split(",")
    order = [p.strip() for p in order]
    if not order or len(set(order)) != len(order) or any(p not in {"gemini", "groq", "ollama"} for p in order):
        raise ValueError("invalid LLM_PROVIDER_ORDER")
    providers = []
    for name in order:
        model = os.getenv(name.upper() + "_MODEL", "").strip()
        key = os.getenv(name.upper() + "_API_KEY", "").strip() if name != "ollama" else ""
        if not model and not key:
            continue
        if not model or (name != "ollama" and not key):
            raise ValueError("provider model/key configuration incomplete")
        if not re.fullmatch(r"[A-Za-z0-9._:/-]{1,150}", model) or ".." in model:
            raise ValueError("invalid provider model")
        if name == "gemini" and not re.fullmatch(r"[A-Za-z0-9._-]+", model):
            raise ValueError("Gemini model must be a bare model ID")
        base = ""
        if name == "ollama":
            base = os.getenv("OLLAMA_BASE_URL", "http://127.0.0.1:11434").rstrip("/")
            u = urlsplit(base)
            if u.scheme not in {"http", "https"} or not u.hostname or u.username or u.password or u.path or u.query or u.fragment:
                raise ValueError("invalid OLLAMA_BASE_URL")
        providers.append(ProviderConfig(name, model, key, base))
    limit = int(os.getenv("LLM_DAILY_ATTEMPT_LIMIT", "100"))
    if not 1 <= limit <= 1000:
        raise ValueError("invalid LLM_DAILY_ATTEMPT_LIMIT")
    return LLMSettings(token, tuple(providers), limit)
