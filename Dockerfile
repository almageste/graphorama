# Image of the Graphorama server: a static binary in a minimal image (without a shell), run by an
# unprivileged user.

# Base images are pinned by digest: Dependabot proposes the new ones (.github/dependabot.yml).
# Compiled on the architecture of the computer, for the one of the image (--platform): no
# emulation to build a linux/amd64 image from an ARM Mac.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /out/graphorama-server ./cmd/server \
 && mkdir -p /out/data

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
LABEL org.opencontainers.image.title="Graphorama" \
      org.opencontainers.image.description="Free, multi-portfolio photo gallery" \
      org.opencontainers.image.source="https://github.com/almageste/graphorama" \
      org.opencontainers.image.licenses="AGPL-3.0-or-later"
COPY --from=build /out/graphorama-server /usr/local/bin/graphorama-server
COPY --from=build --chown=nonroot:nonroot /out/data /data
ENV HOST=0.0.0.0 \
    PORT=8080 \
    LOCAL_STORAGE_DIR=/data
EXPOSE 8080
VOLUME ["/data"]
HEALTHCHECK --interval=10s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/usr/local/bin/graphorama-server", "-healthcheck"]
ENTRYPOINT ["/usr/local/bin/graphorama-server"]
