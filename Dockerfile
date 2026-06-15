FROM golang:1.25.5-bookworm AS builder

WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /out/conduit ./cmd/conduit

FROM denoland/deno:debian-2.1.4

WORKDIR /app
COPY --from=builder /out/conduit /usr/local/bin/conduit
COPY runtime ./runtime
COPY plugins ./plugins
COPY conduit.config.json ./conduit.config.json
COPY conduit.docker.config.json ./conduit.docker.config.json

EXPOSE 8080
CMD ["conduit", "-config", "conduit.config.json"]
