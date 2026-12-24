FROM golang:1.27.5-alpine AS build
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/botuapi ./cmd/botuapi

FROM alpine:3.23
RUN addgroup -S botuapi && adduser -S -G botuapi -h /var/lib/botuapi botuapi
WORKDIR /opt/botuapi
COPY --from=build /out/botuapi ./botuapi
RUN mkdir -p /var/lib/botuapi && chown -R botuapi:botuapi /var/lib/botuapi
USER botuapi
EXPOSE 8899
VOLUME ["/var/lib/botuapi"]
ENTRYPOINT ["/opt/botuapi/botuapi"]
