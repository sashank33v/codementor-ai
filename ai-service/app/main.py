import logging

from contextlib import asynccontextmanager

from fastapi import FastAPI

from app.api.health import router as health_router
from app.api.readiness import router as readiness_router
from app.core.config import load_settings
from app.core.database import open_pool, close_pool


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

        # Application serves requests here.
        yield

    finally:

        # Shutdown: release database resources.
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

    return application


app = create_app()
