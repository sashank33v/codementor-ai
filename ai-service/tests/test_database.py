import asyncio

from unittest.mock import AsyncMock

import pytest

from app.core.database import (
    open_pool,
    close_pool,
)


def test_missing_database_url():

    with pytest.raises(
        RuntimeError,
        match="DATABASE_URL is required",
    ):

        asyncio.run(open_pool(""))


def test_database_pool_creation(monkeypatch):

    pool = AsyncMock()

    create_pool = AsyncMock(
        return_value=pool
    )

    monkeypatch.setattr(
        "app.core.database.asyncpg.create_pool",
        create_pool,
    )

    result = asyncio.run(
        open_pool(
            "postgres://test:test@localhost/testdb"
        )
    )

    assert result is pool

    create_pool.assert_awaited_once()

    arguments = create_pool.call_args.kwargs

    assert arguments["min_size"] == 1
    assert arguments["max_size"] == 5


def test_database_connection_error(monkeypatch):

    monkeypatch.setattr(
        "app.core.database.asyncpg.create_pool",
        AsyncMock(
            side_effect=RuntimeError(
                "private-database-error"
            )
        ),
    )

    with pytest.raises(RuntimeError) as error:

        asyncio.run(
            open_pool(
                "postgres://test:test@localhost/testdb"
            )
        )

    assert str(error.value) == (
        "PostgreSQL pool initialization failed"
    )

    assert error.value.__suppress_context__


def test_close_database_pool():

    pool = AsyncMock()

    asyncio.run(close_pool(pool))

    pool.close.assert_awaited_once()
