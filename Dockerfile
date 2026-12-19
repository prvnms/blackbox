FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/blackbox ./cmd/blackbox

FROM alpine:3.21
RUN adduser -D -H -u 10001 blackbox && mkdir -p /data && chown blackbox:blackbox /data
COPY --from=build /out/blackbox /usr/local/bin/blackbox
COPY migrations /app/migrations
USER blackbox
WORKDIR /app
ENV BLACKBOX_DB_PATH=/data/blackbox.db BLACKBOX_MIGRATIONS_DIR=/app/migrations BLACKBOX_ADDR=:8080
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/usr/local/bin/blackbox"]
