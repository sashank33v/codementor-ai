import logging

from contextlib import asynccontextmanager

from fastapi import FastAPI

from app.api.health import router as health_router
from app.api.readiness import router as readiness_router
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

        application.state.llm = LLMService(load_llm_settings(), pool)
        application.state.rag = RAGService(pool, application.state.llm)
        # Application serves requests here.
        yield

    finally:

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

    application.include_router(health_router)
    application.include_router(readiness_router)
    application.include_router(llm_router)
    application.include_router(rag_router)

    return application


app = create_app()
