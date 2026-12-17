FROM golang:1.26.5-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM alpine:3.22

RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app app

WORKDIR /app

COPY --from=builder /out/server /app/server
COPY frontend/package.json frontend/package-lock.json /app/frontend/
RUN apk add --no-cache nodejs npm \
    && cd /app/frontend && npm ci --omit=dev

COPY frontend/ /app/frontend/

USER app

EXPOSE 8080

ENTRYPOINT ["/app/server"]
