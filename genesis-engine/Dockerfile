# syntax=docker/dockerfile:1
FROM golang:1.23.8-bookworm AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/

ARG TARGETOS=linux
ARG TARGETARCH=amd64
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/genesisd ./cmd/genesisd \
    && mkdir -p /out/data \
    && chown 65532:65532 /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder --chown=65532:65532 /out/genesisd /genesisd
COPY --from=builder --chown=65532:65532 /out/data /data

USER 65532:65532
EXPOSE 8081
ENTRYPOINT ["/genesisd"]
CMD ["serve", "--home", "/data", "--addr", "0.0.0.0:8081"]
