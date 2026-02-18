FROM golang:1.23-bookworm AS builder

WORKDIR /src

# Cache deps
COPY backend/go.mod backend/go.sum ./backend/
WORKDIR /src/backend
RUN go mod download

# Build
COPY backend/ /src/backend/
RUN go build -o /out/toybot ./cmd/toybot

FROM debian:bookworm-slim

RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates && \
    rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=builder /out/toybot /usr/local/bin/toybot

# Create config/workspace directory
RUN mkdir -p /root/.toybot

# Gateway default port
EXPOSE 18790

ENTRYPOINT ["toybot"]
CMD ["status"]
