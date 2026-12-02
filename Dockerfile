FROM node:22-alpine AS web
WORKDIR /build/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build
FROM golang:1.27.4-alpine AS api
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -o /commongear ./cmd/commongear && CGO_ENABLED=0 go build -o /migrate ./cmd/migrate
FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 app
WORKDIR /app
COPY --from=api /commongear /migrate ./
COPY --from=web /build/web/dist ./web
USER app
ENV ADDR=0.0.0.0:8080 STATIC_DIR=/app/web DEMO_MODE=false
EXPOSE 8080
ENTRYPOINT ["/app/commongear"]
