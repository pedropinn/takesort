# Stage 1: Build static binary
FROM golang:1.25-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w -X main.version=${VERSION}" -o /bin/takesort ./cmd/takesort/

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w -X main.version=${VERSION}" -o /bin/takesort-web ./cmd/takesort-web/

# One runtime image for web and automatic modes.
FROM alpine:3.21 AS runtime
RUN apk add --no-cache tzdata ffmpeg exiftool
COPY --from=builder /bin/takesort /usr/local/bin/takesort
COPY --from=builder /bin/takesort-web /usr/local/bin/takesort-web
COPY docker-entrypoint.sh /usr/local/bin/takesort-entrypoint
RUN chmod 0755 /usr/local/bin/takesort-entrypoint
ENV TAKESORT_WATCH_DIR=/media/temp TAKESORT_MEDIA_DIR=/media TAKESORT_STATE_DIR=/state
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/takesort-entrypoint"]
