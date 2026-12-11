from dataclasses import dataclass
from typing import Literal
from uuid import UUID
from pydantic import BaseModel, ConfigDict, Field, model_validator


class Generation(BaseModel):
    model_config = ConfigDict(extra="forbid", strict=True)
    task: Literal["explain", "probe", "rag_answer", "code_review", "question_generate", "mentor_explain", "mentor_debug", "mentor_hint"]
    user_input: str = Field(min_length=1, max_length=16000)
    context: str = Field(default="", max_length=32000)
    explanation_language: Literal["english", "telgish"] = "english"
    output: Literal["text", "json"] = "text"
    max_output_tokens: int = Field(default=512, ge=64, le=2048)
    user_id: UUID | None = None

    @model_validator(mode="after")
    def bound_input(self):
        if not self.user_input.strip() or len((self.user_input + self.context).encode()) > 32768:
            raise ValueError("input exceeds budget or is empty")
        return self


class Answer(BaseModel):
    model_config = ConfigDict(extra="forbid", strict=True)
    answer: str = Field(min_length=1, max_length=16000)


@dataclass(frozen=True)
class Usage:
    input_tokens: int | None = None
    output_tokens: int | None = None
    total_tokens: int | None = None
    reasoning_tokens: int | None = None
    cached_input_tokens: int | None = None


@dataclass(frozen=True)
class Completion:
    text: str
    usage: Usage


class LLMError(Exception):
    def __init__(self, code: str, *, fallback=False, retry=False, delay=0.0, usage=None):
        super().__init__(code)
        self.code = code
        self.fallback = fallback
        self.retry = retry
        self.delay = delay
        self.usage = usage or Usage()
