# Optional part of OpenRegia: it joins the calls of Telegram and Discord to play the station there, and reads announcements aloud.
FROM python:3.13-slim-trixie
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg libopus0 tini \
 && rm -rf /var/lib/apt/lists/* \
 && install -d -m 0700 -o 100 -g 101 /bots
COPY requirements.txt /app/
RUN pip install --no-cache-dir -r /app/requirements.txt
COPY *.py /app/
WORKDIR /tmp
USER 100:101
# The library that runs the voices would tell Microsoft how it is used
ENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 ORT_DISABLE_TELEMETRY=1
ENTRYPOINT ["tini", "--", "python", "/app/main.py"]
