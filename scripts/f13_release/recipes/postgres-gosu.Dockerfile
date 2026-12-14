ARG GO_BASE
ARG PG_BASE
FROM ${GO_BASE} AS builder
WORKDIR /src
COPY gosu/ ./
RUN mkdir -p /out && CGO_ENABLED=0 GOTOOLCHAIN=local go build -mod=readonly -trimpath -buildvcs=false -ldflags="-w" -o /out/gosu . && go version -m /out/gosu
FROM ${PG_BASE}
COPY --from=builder /out/gosu /usr/local/bin/gosu
RUN gosu --version && test "$(gosu postgres id -u)" = "$(id -u postgres)" && test ! -u /usr/local/bin/gosu && test ! -g /usr/local/bin/gosu
