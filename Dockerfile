# syntax=docker/dockerfile:1.7

FROM --platform=$BUILDPLATFORM golang:1.24.4-alpine AS builder
WORKDIR /src
RUN apk add --no-cache ca-certificates
COPY go.mod go.sum ./
RUN GOTOOLCHAIN=local go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY pkg/ ./pkg/

ARG TARGETOS=linux
ARG TARGETARCH
ARG APP_VERSION=dev
ARG GIT_SHA=dev
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} GOTOOLCHAIN=local go build \
    -trimpath \
    -ldflags="-s -w -X github.com/zzqDeco/llm2zeta/internal/adapter/cli.BuildVersion=${APP_VERSION} -X github.com/zzqDeco/llm2zeta/internal/adapter/cli.BuildSHA=${GIT_SHA}" \
    -o /out/llm2zeta ./cmd/llm2zeta

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata wget \
    && adduser -D -u 10001 llm2zeta
USER llm2zeta
WORKDIR /app
COPY --from=builder /out/llm2zeta /app/llm2zeta
EXPOSE 8787
ENV LLM2ZETA_LISTEN="0.0.0.0:8787"
HEALTHCHECK --interval=15s --timeout=3s --retries=3 --start-period=5s \
  CMD wget -q -O /dev/null http://127.0.0.1:8787/readyz
ENTRYPOINT ["/app/llm2zeta"]
CMD ["serve"]
