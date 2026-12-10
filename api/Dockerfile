# yoububl API. Build context is api/. The builder runs on the build host's
# arch and Go cross-compiles to TARGETARCH, so no emulation is needed.
# CGO_ENABLED=0 keeps the binary static for distroless static.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:373193bcdbf03ded14f4fce730caddd5fd877bebf719d7829c50a75589e45c8d AS builder

ARG TARGETARCH
ARG VERSION=dev
ARG COMMIT=none

WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags "-s -w \
      -X github.com/jarrodb/yoububl/api/internal/build.version=${VERSION} \
      -X github.com/jarrodb/yoububl/api/internal/build.commit=${COMMIT}" \
    -o /yoububl ./cmd/yoububl
# The renderer for the browser builder, served by the API at
# /api/v1/render/{version}/ so the preview always matches the server.
RUN mkdir /wasm \
    && GOOS=js GOARCH=wasm go build -trimpath -ldflags "-s -w" -o /wasm/render.wasm ./cmd/wasm \
    && cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" /wasm/

# Distroless nonroot (uid 65532). The binary writes nothing to disk, so it
# runs with a read-only root filesystem.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

COPY --from=builder /yoububl /yoububl
COPY --from=builder /wasm /wasm
ENV YOUBUBL_WASM_DIR=/wasm

USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/yoububl"]
CMD ["serve"]
