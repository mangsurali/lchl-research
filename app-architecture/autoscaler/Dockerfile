# Stage 1: Build the latency autoscaler binary
FROM golang:1.22-alpine AS builder

WORKDIR /app

# Copy go module files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build static binary
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -ldflags="-w -s" -o latency-autoscaler .

# Stage 2: Ultra-minimal runtime container
FROM alpine:3.19

RUN apk --no-cache add ca-certificates tzdata

WORKDIR /app
COPY --from=builder /app/latency-autoscaler .

# Expose internal health probe port
EXPOSE 9095

ENTRYPOINT ["./latency-autoscaler"]
