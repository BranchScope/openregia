# Optional part of OpenRegia: carries out the updates asked from the control panel. See run.sh
FROM docker:29-cli
ARG VERSION=
RUN echo "${VERSION}" > /dev/null && apk upgrade --no-cache && apk add --no-cache bash curl && install -d -m 0755 -o 100 -g 101 /updates
COPY run.sh /run.sh
ENTRYPOINT ["bash", "/run.sh"]
