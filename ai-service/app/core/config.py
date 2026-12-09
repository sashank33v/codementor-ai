import os
from dataclasses import dataclass


@dataclass(frozen=True)
class Settings:
    service_name: str
    version: str
    environment: str
    database_url: str


def load_settings() -> Settings:

    environment = os.getenv(
        "APP_ENV", "development"
    )

    allowed_environments = {
        "development",
        "production",
        "test",
    }

    if environment not in allowed_environments:
        raise ValueError(
            f"Invalid APP_ENV: {environment}"
        )

    return Settings(
        service_name="codementor-ai-service",
        version="0.1.0",
        environment=environment,
        database_url=os.getenv(
            "DATABASE_URL", ""
        ),
    )
