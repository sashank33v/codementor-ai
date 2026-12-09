from datetime import datetime
from unittest.mock import AsyncMock

import pytest

from fastapi.testclient import TestClient

from app.main import create_app


@pytest.fixture
def client(monkeypatch):

    pool = AsyncMock()

    pool.fetchval.return_value = 1

    monkeypatch.setenv(
        "DATABASE_URL",
        "postgres://test:test@localhost/testdb",
    )

    monkeypatch.setattr(
        "app.main.open_pool",
        AsyncMock(return_value=pool),
    )

    with TestClient(create_app()) as test_client:

        yield test_client

    pool.close.assert_awaited_once()


def test_health_endpoint(client):

    response = client.get("/health")

    assert response.status_code == 200

    data = response.json()

    assert data["status"] == "healthy"
    assert data["service"] == "codementor-ai-service"
    assert data["version"] == "0.1.0"

    datetime.fromisoformat(
        data["timestamp"]
    )


def test_unknown_endpoint(client):

    response = client.get("/unknown")

    assert response.status_code == 404


def test_openapi_endpoint(client):

    response = client.get("/openapi.json")

    assert response.status_code == 200

    paths = response.json()["paths"]

    assert "/health" in paths
    assert "/ready" in paths
