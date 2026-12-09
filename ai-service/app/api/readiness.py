import asyncio
import time

from datetime import datetime, timezone

from fastapi import APIRouter, Request
from fastapi.responses import JSONResponse


router = APIRouter()

DATABASE_TIMEOUT = 2


@router.get("/ready")
async def readiness(request: Request):

    start = time.perf_counter()

    pool = request.app.state.database_pool

    database_status = "down"

    try:

        if pool is not None:

            async with asyncio.timeout(
                DATABASE_TIMEOUT
            ):

                result = await pool.fetchval(
                    "SELECT 1"
                )

                if result == 1:
                    database_status = "up"

    except Exception:

        # Never return raw database errors.
        database_status = "down"

    is_ready = database_status == "up"

    latency_ms = round(
        (time.perf_counter() - start) * 1000,
        2,
    )

    return JSONResponse(
        status_code=200 if is_ready else 503,
        headers={
            "Cache-Control": "no-store"
        },
        content={
            "status": (
                "ready" if is_ready
                else "not_ready"
            ),
            "service": "codementor-ai-service",
            "dependencies": {
                "postgresql": {
                    "status": database_status,
                    "latency_ms": latency_ms,
                }
            },
            "timestamp": datetime.now(
                timezone.utc
            ).isoformat(),
        },
    )
