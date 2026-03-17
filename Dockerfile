# Stage 1: Build
FROM golang:1.26-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o l2c-api .

# Stage 2: Run
FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /app
COPY --from=builder /app/l2c-api .
COPY --from=builder /app/data ./data
COPY --from=builder /app/data ./data-seed
EXPOSE 8080
ENV PORT=8080
ENV DATA_DIR=./data
CMD ["./l2c-api"]
