import logging

from contextlib import asynccontextmanager

from fastapi import FastAPI

from app.api.health import router as health_router
from app.api.readiness import router as readiness_router
from app.cloud_telemetry import CloudTelemetry, CloudHTTPMiddleware
from app.core.config import load_settings
from app.core.database import open_pool, close_pool
from app.llm.routes import router as llm_router
from app.llm.service import LLMService
from app.llm.settings import load_llm_settings
from app.rag.routes import router as rag_router
from app.rag.service import RAGService


logger = logging.getLogger("uvicorn.error")


@asynccontextmanager
async def lifespan(application: FastAPI):

    settings = application.state.settings

    # Startup: initialize database resources.
    pool = await open_pool(
        settings.database_url
    )

    application.state.database_pool = pool

    logger.info(
        "PostgreSQL connection pool initialized successfully"
    )

    try:

        try:
            application.state.cloud_telemetry = CloudTelemetry.start()
            if application.state.cloud_telemetry is not None:
                logger.info("cloud telemetry enabled")
        except Exception:
            application.state.cloud_telemetry = None
            logger.warning("cloud telemetry unavailable; application continuing")
        application.state.llm = LLMService(load_llm_settings(), pool, telemetry=application.state.cloud_telemetry)
        application.state.rag = RAGService(pool, application.state.llm)
        # Application serves requests here.
        yield

    finally:

        # Flush bounded telemetry outside the event loop before database teardown.
        telemetry = getattr(application.state, "cloud_telemetry", None)
        if telemetry is not None:
            import asyncio
            try:
                await asyncio.to_thread(telemetry.close)
            except Exception:
                logger.warning("cloud telemetry shutdown incomplete")
        # Shutdown: release database resources.
        try:
            if getattr(application.state, "llm", None) is not None:
                await application.state.llm.close()
                application.state.llm = None
        finally:
            await close_pool(pool)

        application.state.database_pool = None

        logger.info(
            "PostgreSQL connection pool closed"
        )


def create_app() -> FastAPI:

    settings = load_settings()

    application = FastAPI(
        title="CodeMentor AI Service",
        description="AI intelligence engine for CodeMentor AI",
        version=settings.version,
        lifespan=lifespan,
    )

    application.state.settings = settings
    application.state.database_pool = None

    application.add_middleware(CloudHTTPMiddleware)
    application.include_router(health_router)
    application.include_router(readiness_router)
    application.include_router(llm_router)
    application.include_router(rag_router)

    return application


app = create_app()
