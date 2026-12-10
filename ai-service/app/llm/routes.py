import hmac
import json
from fastapi import APIRouter, Request
from fastapi.responses import JSONResponse
from pydantic import ValidationError
from .models import Generation, LLMError
from .service import unique_object

router = APIRouter(prefix="/internal/llm", include_in_schema=False)


def response(status, data):
    return JSONResponse(data, status_code=status, headers={"Cache-Control": "no-store"})


def authorized(request):
    service = getattr(request.app.state, "llm", None)
    token = service.settings.token if service else ""
    header = request.headers.getlist("authorization")
    return bool(token and len(header) == 1 and hmac.compare_digest(header[0].encode(), ("Bearer " + token).encode()))


@router.get("/status")
async def status(request: Request):
    if not authorized(request):
        return response(401, {"error": "authentication_required"})
    service = request.app.state.llm
    return response(200, {"status": "configured" if service.settings.providers else "disabled", "providers": [p.name for p in service.settings.providers]})


@router.post("/generate")
async def generate(request: Request):
    if not authorized(request):
        return response(401, {"error": "authentication_required"})
    if request.headers.get("content-type", "").split(";", 1)[0].strip().lower() != "application/json":
        return response(415, {"error": "invalid_content_type"})
    data = bytearray()
    async for chunk in request.stream():
        data.extend(chunk)
        if len(data) > 65536:
            return response(413, {"error": "request_too_large"})
    try:
        json.loads(data, object_pairs_hook=unique_object)
        req = Generation.model_validate_json(data)
    except (ValueError, ValidationError):
        return response(400, {"error": "invalid_request"})
    try:
        result = await request.app.state.llm.complete(req)
        return response(200, result)
    except LLMError as exc:
        status = 429 if exc.code in {"busy", "daily_budget_exhausted"} else 422 if exc.code in {"content_blocked", "provider_rejected", "incomplete_response"} else 503
        return response(status, {"error": exc.code})
