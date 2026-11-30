# Stage 1: Build static binary
FROM golang:1.25-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w -X main.version=${VERSION}" -o /bin/takesort ./cmd/takesort/

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w -X main.version=${VERSION}" -o /bin/takesort-web ./cmd/takesort-web/

# Web runtime (explicit target; default remains automatic)
FROM alpine:3.21 AS web
RUN apk add --no-cache tzdata ffmpeg exiftool
COPY --from=builder /bin/takesort-web /usr/local/bin/takesort-web
ENV TAKESORT_WATCH_DIR=/inbox TAKESORT_MEDIA_DIR=/media TAKESORT_STATE_DIR=/state
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/takesort-web"]

# Stage 2: Minimal runtime image
FROM alpine:3.21 AS automatic

RUN apk add --no-cache tzdata exiftool

COPY --from=builder /bin/takesort /usr/local/bin/takesort

ENTRYPOINT ["/usr/local/bin/takesort"]
