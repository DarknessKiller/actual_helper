# Frontend build stage
FROM node:26-alpine AS frontend-builder
WORKDIR /app
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ .
RUN npm run build

# Backend build stage — pure Go, no CGO (OCR is a LiteParse subprocess, not a binding)
FROM golang:1.27-alpine AS builder
WORKDIR /app
ARG VERSION
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend-builder /app/dist frontend/dist
# GOAMD64=v2 targets SSE4.2 + POPCNT, which every x86-64 CPU since ~2009 has;
# the default v1 baseline leaves those instructions unused.
RUN CGO_ENABLED=0 GOOS=linux GOAMD64=v2 go build -tags embed -trimpath \
    -ldflags="-s -w -X actual_helper/internal/config.Version=${VERSION:-$(git describe --tags --always --dirty)}" \
    -o actual_helper ./cmd/app

# Runtime stage — Debian slim, not alpine: the LiteParse OCR runtime (`lit`)
# ships its pdfium and ONNX Runtime as pip wheels, which are published for
# glibc on every arch but for musl on x86_64 only.
FROM python:3.13-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends poppler-utils \
 && rm -rf /var/lib/apt/lists/*
# OCRia-nano-1 is LiteParse's OCR backend: `lit models pull` fetches the
# detector, script router and recognizers, sha256-checked, at build time so no
# container start needs network. Pinned: the OCR output depends on this version.
RUN pip install --no-cache-dir liteparse==2.21.4 \
 && lit models pull ocria-nano
WORKDIR /app
COPY --from=builder /app/actual_helper actual_helper
COPY --from=builder /app/provider_config.example.json provider_config.example.json
ENV APP_ENV=production
ENV PROVIDER_CONFIG_PATH=/app/provider_config.example.json
ENV PORT=8080
EXPOSE $PORT
CMD ["/app/actual_helper"]
