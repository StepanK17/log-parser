FROM golang:1.24-bookworm AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/log-parser ./cmd/app

FROM debian:bookworm-slim

WORKDIR /app

COPY --from=builder /out/log-parser /app/log-parser
COPY migrations /app/migrations
COPY data /app/data

ENV PORT=8080
ENV DATA_DIR=/app/data

EXPOSE 8080

CMD ["/app/log-parser"]
