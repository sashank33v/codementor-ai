from fastapi import FastAPI


def create_app() -> FastAPI:
    application = FastAPI(
        title="CodeMentor AI Service",
        description="AI intelligence engine for CodeMentor AI",
        version="0.1.0",
    )

    return application


app = create_app()
