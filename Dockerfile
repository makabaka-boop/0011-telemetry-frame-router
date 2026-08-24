# syntax=docker/dockerfile:1
# Build stage: build once for both linux/amd64 and linux/arm64.
FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# Runtime stage
FROM alpine:3.19
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=build /out/server /app/server
COPY web /app/web
ENV STATIC_DIR=/app/web
EXPOSE 8080
EXPOSE 9000
ENTRYPOINT ["/app/server"]
