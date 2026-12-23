FROM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags='-s -w' -o /pulse . && install -d /data

FROM gcr.io/distroless/base-debian12:nonroot
COPY --from=build /pulse /pulse
COPY --from=build --chown=nonroot /data /data
ENV PULSE_HOST=0.0.0.0 PULSE_PORT=4747 PULSE_DB=/data/pulse.db
VOLUME /data
EXPOSE 4747
CMD ["/pulse"]
