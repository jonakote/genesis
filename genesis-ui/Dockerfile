# syntax=docker/dockerfile:1
FROM golang:1.23.8-bookworm AS builder

WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/

ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/genesis-ui ./cmd/genesis-ui

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder --chown=65532:65532 /out/genesis-ui /genesis-ui

USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/genesis-ui"]
CMD ["--listen", "0.0.0.0:8080", "--engine-url", "http://127.0.0.1:8081"]
