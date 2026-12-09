from datetime import datetime

from fastapi.testclient import TestClient

from app.main import create_app


def test_health_endpoint():
    client = TestClient(create_app())

    response = client.get("/health")

    assert response.status_code == 200

    data = response.json()

    assert data["status"] == "healthy"
    assert data["service"] == "codementor-ai-service"
    assert data["version"] == "0.1.0"

    datetime.fromisoformat(data["timestamp"])


def test_unknown_endpoint():
    client = TestClient(create_app())

    response = client.get("/unknown")

    assert response.status_code == 404


def test_openapi_endpoint():
    client = TestClient(create_app())

    response = client.get("/openapi.json")

    assert response.status_code == 200
    assert "/health" in response.json()["paths"]
