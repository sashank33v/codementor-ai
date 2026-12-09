from datetime import datetime, timezone

from fastapi import APIRouter, Request


router = APIRouter()


@router.get("/health")
def health(request: Request):
    settings = request.app.state.settings

    return {
        "status": "healthy",
        "service": settings.service_name,
        "version": settings.version,
        "timestamp": datetime.now(
            timezone.utc
        ).isoformat(),
    }
