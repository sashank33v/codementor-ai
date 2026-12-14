ARG GO_BASE
ARG ALPINE_BASE
FROM ${GO_BASE} AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/api ./cmd/api && \
    CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/migrate ./cmd/migrate
FROM ${ALPINE_BASE} AS runtime
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates curl && \
    addgroup -g 10001 codementor && adduser -D -H -u 10001 -G codementor codementor
WORKDIR /app
COPY --from=builder /out/api /usr/local/bin/api
COPY --from=builder /out/migrate /usr/local/bin/migrate
COPY migrations/ ./migrations/
ENV PORT=8080 APP_ENV=production
USER 10001:10001
EXPOSE 8080
STOPSIGNAL SIGTERM
ENTRYPOINT ["/usr/local/bin/api"]
