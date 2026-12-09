from fastapi import FastAPI

from app.api.health import router as health_router
from app.core.config import load_settings


def create_app() -> FastAPI:
    settings = load_settings()

    application = FastAPI(
        title="CodeMentor AI Service",
        description="AI intelligence engine for CodeMentor AI",
        version=settings.version,
    )

    application.state.settings = settings

    application.include_router(health_router)

    return application


app = create_app()