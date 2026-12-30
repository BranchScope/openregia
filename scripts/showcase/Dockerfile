# What it takes to draw the video of the README: a browser, ffmpeg and the letters of every language.
FROM node:22-bookworm-slim
RUN apt-get update \
  && apt-get install -y --no-install-recommends chromium ffmpeg fonts-noto-cjk fonts-dejavu-core \
  && rm -rf /var/lib/apt/lists/*
WORKDIR /s
RUN npm init -y >/dev/null && npm install --no-audit --no-fund puppeteer-core@24
COPY render.mjs .
USER node
