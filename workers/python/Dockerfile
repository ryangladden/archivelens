FROM python:3.11-slim

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PADDLE_HOME=/tmp/paddle \
    PADDLEX_HOME=/tmp/paddlex \
    PADDLEX_CACHE_DIR=/tmp/paddlex/temp \
    PADDLE_PDX_CACHE_HOME=/tmp/paddlex \
    PADDLE_HUB_HOME=/tmp/paddlex/official_models \
    HUB_HOME=/tmp/paddlex/official_models \
    TMPDIR=/tmp \
    TMP=/tmp \
    TEMP=/tmp \
    XDG_CACHE_HOME=/tmp/cache \
    FLAGS_use_mkldnn=0

WORKDIR /app
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        libgl1 \
        libglib2.0-0 \
        libsm6 \
        libxext6 \
        libxrender1 \
        libgomp1 \
        libreoffice-writer-nogui \
        fonts-dejavu-core \
        fonts-liberation \
    && rm -rf /var/lib/apt/lists/*
COPY workers/python/requirements.txt ./
RUN pip install --no-cache-dir -r requirements.txt
RUN mkdir -p /tmp/paddle /tmp/paddlex/temp /tmp/paddlex/official_models /tmp/cache \
    && chown -R 65532:65532 /tmp/paddle /tmp/paddlex /tmp/cache
COPY workers/python/archive_worker ./archive_worker

EXPOSE 8000
USER 65532:65532
CMD ["uvicorn", "archive_worker.main:app", "--host", "0.0.0.0", "--port", "8000"]
