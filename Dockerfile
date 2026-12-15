FROM golang:1.27.1-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /bin/skillswap/ ./cmd/api ./cmd/directory ./cmd/migrate ./cmd/ranking

FROM alpine:3.23 AS runtime
USER 65534:65534

FROM runtime AS api
COPY --from=build /bin/skillswap/api /usr/local/bin/api
ENTRYPOINT ["/usr/local/bin/api"]

FROM runtime AS directory
COPY --from=build /bin/skillswap/directory /usr/local/bin/directory
ENTRYPOINT ["/usr/local/bin/directory"]

FROM runtime AS ranking
COPY --from=build /bin/skillswap/ranking /usr/local/bin/ranking
ENTRYPOINT ["/usr/local/bin/ranking"]

FROM runtime AS migrate
COPY --from=build /bin/skillswap/migrate /usr/local/bin/migrate
ENTRYPOINT ["/usr/local/bin/migrate"]
