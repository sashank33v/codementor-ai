import asyncio
import math
import os

import pytest

from app.core.database import (
    open_pool,
    close_pool,
)


@pytest.fixture
def database_url():

    url = os.getenv(
        "CODEMENTOR_TEST_DATABASE_URL"
    )

    if not url:

        pytest.skip(
            "Integration database URL not configured"
        )

    return url


def test_postgresql_connectivity(database_url):

    async def run():

        pool = await open_pool(database_url)

        try:

            result = await pool.fetchval(
                "SELECT 1"
            )

            assert result == 1

        finally:

            await close_pool(pool)

    asyncio.run(run())


def test_database_identity(database_url):

    async def run():

        pool = await open_pool(database_url)

        try:

            name = await pool.fetchval(
                "SELECT current_database()"
            )

            assert name == "codementor_ai"

        finally:

            await close_pool(pool)

    asyncio.run(run())


def test_pgvector_extension(database_url):

    async def run():

        pool = await open_pool(database_url)

        try:

            exists = await pool.fetchval(
                """
                SELECT EXISTS (
                    SELECT 1
                    FROM pg_extension
                    WHERE extname = $1
                )
                """,
                "vector",
            )

            assert exists is True

        finally:

            await close_pool(pool)

    asyncio.run(run())


def test_vector_distance(database_url):

    async def run():

        pool = await open_pool(database_url)

        try:

            distance = await pool.fetchval(
                """
                SELECT
                    $1::text::vector
                    <->
                    $2::text::vector
                """,
                "[1,2,3]",
                "[4,5,6]",
            )

            assert math.isclose(
                distance,
                math.sqrt(27),
            )

        finally:

            await close_pool(pool)

    asyncio.run(run())


def test_cosine_similarity(database_url):

    async def run():

        pool = await open_pool(database_url)

        try:

            similarity = await pool.fetchval(
                """
                SELECT 1 - (
                    $1::text::vector
                    <=>
                    $2::text::vector
                )
                """,
                "[1,2,3]",
                "[1,2,3]",
            )

            assert math.isclose(
                similarity,
                1.0,
            )

        finally:

            await close_pool(pool)

    asyncio.run(run())
