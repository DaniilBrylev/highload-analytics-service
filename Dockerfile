# Builder stage
FROM golang:1.22-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /go-service ./cmd/server

# Runtime stage
FROM alpine:3.20
RUN adduser -D appuser
WORKDIR /app
COPY --from=builder /go-service /app/go-service
ENV REDIS_ADDR=redis:6379 \
    REDIS_DB=0 \
    HTTP_ADDR=:8080
USER appuser
EXPOSE 8080
ENTRYPOINT ["/app/go-service"]
