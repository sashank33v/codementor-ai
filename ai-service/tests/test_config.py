import pytest

from app.core.config import load_settings


def test_default_environment(monkeypatch):
    monkeypatch.delenv(
        "APP_ENV",
        raising=False,
    )

    settings = load_settings()

    assert settings.environment == "development"


def test_custom_environment(monkeypatch):
    monkeypatch.setenv(
        "APP_ENV",
        "production",
    )

    settings = load_settings()

    assert settings.environment == "production"


def test_invalid_environment(monkeypatch):
    monkeypatch.setenv(
        "APP_ENV",
        "invalid",
    )

    with pytest.raises(ValueError):
        load_settings()
