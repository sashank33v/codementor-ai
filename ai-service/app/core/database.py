import asyncio

import asyncpg


async def open_pool(
    database_url: str,
) -> asyncpg.Pool:

    if not database_url.strip():
        raise RuntimeError(
            "DATABASE_URL is required"
        )

    try:

        async with asyncio.timeout(10):

            pool = await asyncpg.create_pool(
                dsn=database_url,
                min_size=1,
                max_size=5,
                timeout=5,
                command_timeout=5,
                max_inactive_connection_lifetime=300,
            )

        return pool

    except Exception:

        # Do not expose connection credentials.
        raise RuntimeError(
            "PostgreSQL pool initialization failed"
        ) from None


async def close_pool(
    pool: asyncpg.Pool,
) -> None:

    try:

        async with asyncio.timeout(5):

            await pool.close()

    except TimeoutError:

        # Force cleanup if graceful close times out.
        pool.terminate()
