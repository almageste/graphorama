# Image of the Graphorama server: a static binary in a minimal image (without a shell), run by an
# unprivileged user.

# Compiled on the architecture of the computer, for the one of the image (--platform): no
# emulation to build the linux/amd64 image from an ARM Mac.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/graphorama-server ./cmd/server \
 && mkdir -p /out/data

FROM gcr.io/distroless/static-debian13:nonroot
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
