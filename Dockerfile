# Build
FROM golang:1.25-alpine AS builder
WORKDIR /src

RUN apk add --no-cache ca-certificates git build-base

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG DOCKER_BUILD=true
RUN CGO_ENABLED=1 go build -trimpath -ldflags="-s -w -X main.dockerBuild=${DOCKER_BUILD}" -o /out/oledger .

# Run (small Alpine image; su-exec drops root after fixing volume perms)
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata su-exec \
	&& addgroup -g 65532 -S app \
	&& adduser -u 65532 -S -G app -h /app app

WORKDIR /app
COPY --from=builder /out/oledger /app/oledger
COPY --chown=app:app web /app/web
COPY docker-entrypoint.sh /docker-entrypoint.sh
RUN chmod +x /docker-entrypoint.sh /app/oledger

EXPOSE 8080
ENTRYPOINT ["/docker-entrypoint.sh"]
