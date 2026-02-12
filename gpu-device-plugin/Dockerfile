FROM golang:1.21-alpine AS builder

WORKDIR /workspace
COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -o gpu-device-plugin ./cmd/main.go

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /root/
COPY --from=builder /workspace/gpu-device-plugin .
CMD ["./gpu-device-plugin"]