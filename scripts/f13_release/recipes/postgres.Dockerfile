ARG PG_BASE
FROM ${PG_BASE} AS builder
RUN apk add --no-cache build-base linux-headers
WORKDIR /src
COPY vector/ ./
RUN make -j2 OPTFLAGS='' with_llvm=no && make with_llvm=no DESTDIR=/out install
FROM ${PG_BASE}
RUN apk upgrade --no-cache
COPY --from=builder /out/ /
RUN test "$(pg_config --version | cut -d' ' -f2 | cut -d. -f1)" = 16 && test -f "$(pg_config --sharedir)/extension/vector.control"
