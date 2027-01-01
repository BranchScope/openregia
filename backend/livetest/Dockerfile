# Tools for the live tests: SFTP and WebSocket clients, fake S3 and email servers.
FROM python:3-slim
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg openssh-client curl zstd espeak-ng && rm -rf /var/lib/apt/lists/*
RUN pip install --no-cache-dir websockets pyotp argon2-cffi aiosmtpd "moto[server]" paramiko mutagen
