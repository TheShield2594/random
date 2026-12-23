FROM rust:1.97-slim-bookworm AS build
WORKDIR /src
COPY . .
RUN cargo build --release --locked && install -d /data

FROM gcr.io/distroless/cc-debian12:nonroot
COPY --from=build /src/target/release/pulse-rust /pulse
COPY --from=build --chown=nonroot /data /data
ENV PULSE_HOST=0.0.0.0 PULSE_PORT=4747 PULSE_DB=/data/pulse.db
VOLUME /data
EXPOSE 4747
CMD ["/pulse"]
