FROM golang:1.27.4-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

FROM alpine:3.23.2

COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
RUN addgroup -S app \
	&& adduser -S -D -H -G app app \
	&& mkdir -p /data/raw \
	&& chown -R app:app /data/raw
COPY --from=build --chown=app:app /out/api /usr/local/bin/api

USER app
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/api"]
