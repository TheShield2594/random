# Builds Pulse from source with the pinned Blood compiler, then ships only the binary.
FROM ubuntu:24.04 AS build
ARG BLOOD_VERSION=0.0.19
ARG TARGETARCH
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates clang curl git libc6-dev
RUN set -eu; \
    case "${TARGETARCH:-amd64}" in \
      amd64) host=linux-x86_64 sum=1ed9c1a22f26a5de04901a0cd2ac4e5dc86fc74dc1151231d30cc01f88a1b9c8 ;; \
      arm64) host=linux-arm64 sum=248d179c4d42c238a05ab8508b5de2c9ee32782290532274e8056393e46d1e90 ;; \
      *) echo "no Blood compiler for $TARGETARCH" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /tmp/blood.tar.gz "https://github.com/anomalyco/blood/releases/download/v$BLOOD_VERSION/blood-$BLOOD_VERSION-$host.tar.gz"; \
    echo "$sum  /tmp/blood.tar.gz" | sha256sum -c -; \
    mkdir /opt/blood; tar -xzf /tmp/blood.tar.gz -C /opt/blood; rm /tmp/blood.tar.gz
WORKDIR /src
COPY . .
RUN /opt/blood/blood pkg fetch && /opt/blood/blood build -o /pulse

FROM ubuntu:24.04
RUN apt-get update && apt-get install -y --no-install-recommends curl tzdata && rm -rf /var/lib/apt/lists/* \
    && useradd --uid 10001 --no-create-home pulse && install -d -o pulse /data
COPY --from=build /pulse /usr/local/bin/pulse
USER pulse
ENV PULSE_HOST=0.0.0.0 PULSE_PORT=4747 PULSE_DB=/data/pulse.db
VOLUME /data
EXPOSE 4747
HEALTHCHECK CMD curl -fsS "http://127.0.0.1:$PULSE_PORT/healthz" || exit 1
CMD ["pulse"]
