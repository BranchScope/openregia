# Optional part of OpenRegia: it joins the calls of Telegram and Discord to play the station there, and reads announcements aloud.
FROM python:3.13-slim-trixie
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg libopus0 tini \
 && rm -rf /var/lib/apt/lists/* \
 && install -d -m 0700 -o 100 -g 101 /bots
COPY requirements.txt /app/
# pip is only needed here, and brings along old copies of other libraries
RUN pip install --no-cache-dir -r /app/requirements.txt && pip uninstall -y --root-user-action=ignore pip
# The corrections that Debian released since the steps above were built, at every version of OpenRegia
ARG VERSION=
RUN echo "${VERSION}" > /dev/null && apt-get update && apt-get upgrade -y --no-install-recommends && rm -rf /var/lib/apt/lists/*
COPY *.py /app/
WORKDIR /tmp
USER 100:101
# The library that runs the voices would tell Microsoft how it is used
ENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 ORT_DISABLE_TELEMETRY=1
ENTRYPOINT ["tini", "--", "python", "/app/main.py"]
