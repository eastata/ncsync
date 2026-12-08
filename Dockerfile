# syntax=docker/dockerfile:1
# Build natively on the build host and cross-compile for Linux ARM64 (no QEMU):
#   docker buildx build --platform linux/arm64 -t ncsync .
FROM --platform=$BUILDPLATFORM golang:1.27.4 AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY scripts/collect-licenses.sh ./scripts/collect-licenses.sh
COPY third_party ./third_party
COPY LICENSE .go-version ./
RUN test "$TARGETOS/$TARGETARCH" = "linux/arm64" && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /ncsync ./cmd/ncsync && \
    sh scripts/collect-licenses.sh /ncsync-licenses

# distroless/static ships CA certificates and tzdata, nothing else.
FROM gcr.io/distroless/static-debian13:latest
COPY --from=build /ncsync /ncsync
COPY --from=build /ncsync-licenses /licenses/ncsync
USER 1000:1000

# Project metadata.
LABEL org.opencontainers.image.title="ncsync" \
      org.opencontainers.image.description="One-way Nextcloud-to-local mirror for constrained devices" \
      org.opencontainers.image.source="https://github.com/eastata/ncsync" \
      org.opencontainers.image.url="https://github.com/eastata/ncsync" \
      org.opencontainers.image.documentation="https://ncsync.eastata.com" \
      org.opencontainers.image.vendor="eastata" \
      org.opencontainers.image.authors="1@eastata.com" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.base.name="gcr.io/distroless/static-debian13:latest"

# Supply release version, commit SHA, RFC 3339 build time, and the actual
# ARM64 base image digest via --build-arg. Values are empty when unavailable.
ARG VERSION=""
ARG REVISION=""
ARG CREATED=""
ARG BASE_DIGEST=""
LABEL org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.created="${CREATED}" \
      org.opencontainers.image.revision="${REVISION}" \
      org.opencontainers.image.base.digest="${BASE_DIGEST}"

ENTRYPOINT ["/ncsync"]
