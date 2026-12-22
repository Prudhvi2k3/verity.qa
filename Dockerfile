FROM golang:1.26-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/verity-qa ./cmd/server

FROM alpine:3.22

RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app app \
    && mkdir -p /app/uploads/evidence \
    && chown -R app:app /app

WORKDIR /app

COPY --from=builder /out/verity-qa ./verity-qa
COPY --chown=app:app web/templates ./web/templates
COPY --chown=app:app web/static ./web/static
COPY --chown=app:app assets/templates ./assets/templates

ENV PORT=8080 \
    UPLOAD_DIR=/app/uploads/evidence

USER app
EXPOSE 8080

ENTRYPOINT ["./verity-qa"]
