ARG GO_BASE
ARG ALERT_BASE
FROM ${GO_BASE} AS builder
WORKDIR /src
ENV GOTOOLCHAIN=local CGO_ENABLED=0
COPY source/ ./
RUN go get golang.org/x/net@v0.64.0 && go mod tidy && go mod verify && \
    go list -m golang.org/x/net && \
    go build -p=2 -trimpath -ldflags='-s -w' -o /out/alertmanager ./cmd/alertmanager && \
    go build -p=2 -trimpath -ldflags='-s -w' -o /out/amtool ./cmd/amtool && \
    go version -m /out/alertmanager && go version -m /out/amtool
FROM ${ALERT_BASE}
COPY --from=builder /out/alertmanager /bin/alertmanager
COPY --from=builder /out/amtool /bin/amtool
