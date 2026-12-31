# The voice service of Tsundoku (see ../docs/speech.md). Two targets:
#   docker build --target cpu  -t tsundoku-voice .        # Pocket TTS, amd64 and arm64 (the default)
#   docker build --target cuda -t tsundoku-voice:cuda .   # VoxCPM2 on an NVIDIA GPU, amd64
# The model weights are not in the image: they are downloaded to /data at first start.

FROM python:3.11-slim-bookworm AS base
LABEL org.opencontainers.image.title="Tsundoku voice" \
      org.opencontainers.image.description="Text to speech for reading books aloud in Tsundoku" \
      org.opencontainers.image.source="https://github.com/tsundoku-shelf/tsundoku" \
      org.opencontainers.image.url="https://github.com/tsundoku-shelf/tsundoku" \
      org.opencontainers.image.licenses="AGPL-3.0-only"
ENV PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    HOME=/home/tsundoku \
    HF_HOME=/data/hf \
    HF_HUB_DISABLE_TELEMETRY=1 \
    VOICE_DATA_DIR=/data
RUN groupadd --gid 1000 tsundoku \
 && useradd --uid 1000 --gid 1000 --home-dir /home/tsundoku --create-home --shell /usr/sbin/nologin tsundoku \
 && mkdir /data && chown tsundoku:tsundoku /data
WORKDIR /app

FROM base AS cuda
# The versions belong together: newer torch releases break voxcpm.
RUN pip install torch==2.8.0 torchaudio==2.8.0 torchvision==0.23.0 --index-url https://download.pytorch.org/whl/cu128
COPY requirements.txt requirements-cuda.txt ./
RUN pip install -r requirements-cuda.txt
COPY tsundoku_voice ./tsundoku_voice
ENV VOICE_ENGINE=voxcpm2 NUMBA_CACHE_DIR=/tmp/numba
VOLUME ["/data"]
EXPOSE 8000
HEALTHCHECK --interval=30s --timeout=10s --start-period=60s --retries=3 CMD ["python", "-m", "tsundoku_voice", "healthcheck"]
USER tsundoku
CMD ["python", "-m", "tsundoku_voice"]

FROM base AS cpu
RUN pip install torch==2.16.0 --index-url https://download.pytorch.org/whl/cpu
COPY requirements.txt requirements-cpu.txt ./
RUN pip install -r requirements-cpu.txt
COPY tsundoku_voice ./tsundoku_voice
ENV VOICE_ENGINE=pocket
VOLUME ["/data"]
EXPOSE 8000
HEALTHCHECK --interval=30s --timeout=10s --start-period=60s --retries=3 CMD ["python", "-m", "tsundoku_voice", "healthcheck"]
USER tsundoku
CMD ["python", "-m", "tsundoku_voice"]
