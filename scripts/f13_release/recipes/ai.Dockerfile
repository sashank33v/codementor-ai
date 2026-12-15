ARG UBUNTU_BASE
FROM ${UBUNTU_BASE} AS base
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get upgrade -y && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      python3.12 ca-certificates libgomp1 libstdc++6 && \
    rm -rf /var/lib/apt/lists/*
FROM base AS builder
RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends python3.12-venv && rm -rf /var/lib/apt/lists/*
RUN python3.12 -m venv /opt/venv
ENV PATH=/opt/venv/bin:$PATH PIP_DISABLE_PIP_VERSION_CHECK=1
WORKDIR /build
COPY requirements.txt requirements-rag.txt ./
RUN python -m pip install --no-cache-dir --only-binary=:all: -r requirements.txt -r requirements-rag.txt && python -m pip check
COPY scripts/download_f5_model.py /tmp/download_f5_model.py
RUN python /tmp/download_f5_model.py /opt/codementor-rag

FROM base AS runtime
ENV VIRTUAL_ENV=/opt/venv PATH=/opt/venv/bin:$PATH PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 APP_ENV=production
RUN groupadd --gid 10001 codementor && useradd --uid 10001 --gid 10001 --create-home --shell /usr/sbin/nologin codementor
WORKDIR /app
COPY --from=builder /opt/venv /opt/venv
COPY --from=builder /opt/codementor-rag /opt/codementor-rag
ENV RAG_MODEL_DIR=/opt/codementor-rag
COPY app/ ./app/
RUN chmod -R a+rX /app/app
RUN python -m pip check && python -c 'import sys,numpy,onnxruntime,tokenizers,pypdf,asyncpg; assert sys.version_info[:2]==(3,12)'
USER 10001:10001
RUN python -c "from pathlib import Path; p=Path('/opt/codementor-rag'); assert (p/'model.onnx').is_file(), 'Missing model.onnx'; assert (p/'tokenizer.json').is_file(), 'Missing tokenizer.json'; from app.rag.embedding import Embedder; v=Embedder(p).embed(['Explain Python loops'], query=True); assert len(v[0].strip('[]').split(',')) == 384; print('PASS: cloud image RAG inference')"
RUN python -c "import os, app.main, app.core.config, app.api.health, app.llm.models; assert os.getuid() == 10001"
EXPOSE 8000
STOPSIGNAL SIGTERM
ENTRYPOINT ["python", "-m", "uvicorn", "app.main:app"]
CMD ["--host", "0.0.0.0", "--port", "8000", "--timeout-graceful-shutdown", "10"]
