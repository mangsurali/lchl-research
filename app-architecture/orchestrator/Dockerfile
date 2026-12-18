# Stage 1: Build static Go binary
FROM golang:1.22-alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -ldflags="-w -s" -o holistic-orchestrator ./cmd/orchestrator

# Stage 2: Minimal runtime image
FROM alpine:3.19

RUN apk --no-cache add ca-certificates tzdata wget curl

WORKDIR /app
COPY --from=builder /app/holistic-orchestrator .

# Expose HTTP proxy (:8080) and Prometheus metrics (:9090)
EXPOSE 8080 9090

ENTRYPOINT ["./holistic-orchestrator"]
