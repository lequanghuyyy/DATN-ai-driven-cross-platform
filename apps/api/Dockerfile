FROM golang:1.26.8-bookworm AS build
WORKDIR /src
COPY apps/api/go.mod apps/api/go.sum ./
RUN go mod download
COPY apps/api/ ./
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/server ./cmd/server && \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/dbtool ./cmd/dbtool

FROM golang:1.26.8-bookworm AS migration-build
RUN CGO_ENABLED=0 go install -tags='no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb no_azuresql' github.com/pressly/goose/v3/cmd/goose@v3.27.3

FROM scratch AS dbtools
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/dbtool /dbtool
COPY --from=migration-build /go/bin/goose /goose
COPY apps/api/db/migrations/ /migrations/
ENV GOOSE_BIN=/goose MIGRATIONS_DIR=/migrations
USER 65532:65532
ENTRYPOINT ["/dbtool"]

FROM scratch AS runtime
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/server /server
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/server"]
