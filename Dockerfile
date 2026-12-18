# This Dockerfile is only used as an example to build the application locally with Docker.
# Production images are built with https://ko.build/

FROM golang:1.24 AS build

ARG APP_VERSION=unknown
ARG COMMIT_HASH=unknown

WORKDIR /app

# Install dependencies
COPY go.mod go.sum ./
RUN go mod download

# Build application
COPY . ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags " \
    -s -w \
    -X github.com/Madh93/karakeepbot/internal/version.appVersion=${APP_VERSION} \
    -X github.com/Madh93/karakeepbot/internal/version.commitHash=${COMMIT_HASH}" \
    -o bin/karakeepbot

FROM debian:bookworm-slim

# ca-certificates for HTTPS and ghostscript for PDF compression (`gs`).
RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates ghostscript && \
    rm -rf /var/lib/apt/lists/*

COPY --from=build /app/config.default.toml /var/run/ko/config.default.toml
COPY --from=build /app/bin/karakeepbot /karakeepbot

ENTRYPOINT ["/karakeepbot"]
CMD ["-config", "/var/run/ko/config.default.toml"]
