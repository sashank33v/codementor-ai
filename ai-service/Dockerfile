# Stage 1: Install Python dependencies
FROM python:3.12-slim-bookworm AS builder

WORKDIR /build

ENV VIRTUAL_ENV=/opt/venv
ENV PATH="/opt/venv/bin:$PATH"
ENV PIP_DISABLE_PIP_VERSION_CHECK=1

RUN python -m venv /opt/venv

COPY requirements.txt requirements-rag.txt ./

RUN python -m pip install --no-cache-dir \
    -r requirements.txt -r requirements-rag.txt

RUN python -m pip check


# Stage 2: Runtime environment
FROM python:3.12-slim-bookworm AS runtime

ENV VIRTUAL_ENV=/opt/venv
ENV PATH="/opt/venv/bin:$PATH"

ENV PYTHONUNBUFFERED=1
ENV PYTHONDONTWRITEBYTECODE=1
ENV APP_ENV=production

RUN groupadd --gid 10001 codementor \
    && useradd --uid 10001 \
       --gid 10001 \
       --create-home \
       --shell /usr/sbin/nologin \
       codementor

WORKDIR /app

COPY --from=builder /opt/venv /opt/venv

COPY app/ ./app/

USER 10001:10001

EXPOSE 8000

STOPSIGNAL SIGTERM

ENTRYPOINT ["python", "-m", "uvicorn", "app.main:app"]

CMD ["--host", "0.0.0.0", "--port", "8000", "--timeout-graceful-shutdown", "10"]
