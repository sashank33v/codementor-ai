import asyncio

from unittest.mock import AsyncMock

import pytest

from fastapi.testclient import TestClient

from app.main import create_app


@pytest.fixture
def service(monkeypatch):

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

    with TestClient(create_app()) as client:

        yield client, pool


def test_database_ready(service):

    client, pool = service

    response = client.get("/ready")

    assert response.status_code == 200

    data = response.json()

    assert data["status"] == "ready"

    assert (
        data["dependencies"]["postgresql"]["status"]
        == "up"
    )

    assert response.headers["cache-control"] == "no-store"

    pool.fetchval.assert_awaited_once_with(
        "SELECT 1"
    )


def test_database_unavailable(service):

    client, pool = service

    pool.fetchval.side_effect = RuntimeError(
        "private-database-error"
    )

    response = client.get("/ready")

    assert response.status_code == 503

    assert response.json()["status"] == "not_ready"

    assert "private-database-error" not in response.text


def test_database_timeout(service, monkeypatch):

    client, pool = service

    monkeypatch.setattr(
        "app.api.readiness.DATABASE_TIMEOUT",
        0.05,
    )

    async def slow_query(*args, **kwargs):

        await asyncio.sleep(1)

        return 1

    pool.fetchval.side_effect = slow_query

    response = client.get("/ready")

    assert response.status_code == 503


def test_health_without_database(service):

    client, pool = service

    pool.fetchval.side_effect = RuntimeError(
        "database unavailable"
    )

    response = client.get("/health")

    assert response.status_code == 200

    pool.fetchval.assert_not_awaited()
