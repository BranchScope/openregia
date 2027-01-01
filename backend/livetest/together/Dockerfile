# Browsers that play into the same sound card, to measure how far they are from each other.
FROM node:22-bookworm-slim
RUN apt-get update \
  && apt-get install -y --no-install-recommends chromium firefox-esr pulseaudio pulseaudio-utils socat iproute2 iptables conntrack ethtool openssl curl python3-numpy ca-certificates \
  && rm -rf /var/lib/apt/lists/*
WORKDIR /s
RUN npm init -y >/dev/null && npm install --no-audit --no-fund puppeteer-core@24 axe-core@4
COPY . .
