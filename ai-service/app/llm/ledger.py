from .models import LLMError
from .prompts import prompt_version


class Ledger:
    def __init__(self, pool, daily_limit):
        self.pool = pool
        self.daily_limit = daily_limit

    async def reserve(self, request_id, attempt, req, provider, system):
        try:
            async with self.pool.acquire(timeout=5) as conn:
                async with conn.transaction():
                    # Serialize daily quota reservation across service instances.
                    await conn.execute("SELECT pg_advisory_xact_lock(741201884)")
                    used = await conn.fetchval("""SELECT count(*) FROM llm_usage_attempts
                        WHERE created_at >= (date_trunc('day', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC')""")
                    if used >= self.daily_limit:
                        raise LLMError("daily_budget_exhausted")
                    await conn.execute("""INSERT INTO llm_usage_attempts
                        (request_id, attempt_number, user_id, task, prompt_version, provider, model,
                         input_bytes, context_bytes, system_bytes, max_output_tokens)
                        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)""",
                        request_id, attempt, req.user_id, req.task, prompt_version(req), provider.name, provider.model,
                        len(req.user_input.encode()), len(req.context.encode()), len(system.encode()), req.max_output_tokens)
        except LLMError:
            raise
        except Exception:
            raise LLMError("ledger_unavailable") from None

    async def finish(self, request_id, attempt, status, error, usage, latency):
        try:
            result = await self.pool.execute("""UPDATE llm_usage_attempts SET
                status=$3,error_code=$4,input_tokens=$5,output_tokens=$6,total_tokens=$7,
                reasoning_tokens=$8,cached_input_tokens=$9,latency_ms=$10,completed_at=NOW()
                WHERE request_id=$1 AND attempt_number=$2 AND status='started'""",
                request_id, attempt, status, error, usage.input_tokens, usage.output_tokens,
                usage.total_tokens, usage.reasoning_tokens, usage.cached_input_tokens, latency)
            if result != "UPDATE 1":
                raise RuntimeError("attempt not found")
        except Exception:
            raise LLMError("ledger_unavailable") from None
