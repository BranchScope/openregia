# Tools for the live tests: SFTP and WebSocket clients, fake S3 and email servers.
FROM python:3-slim
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg openssh-client curl && rm -rf /var/lib/apt/lists/*
RUN pip install --no-cache-dir websockets pyotp aiosmtpd "moto[server]" paramiko
