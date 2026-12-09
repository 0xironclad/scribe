FROM golang:1.26.3-alpine AS build

WORKDIR /src
RUN apk add --no-cache ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/scribe .

FROM alpine:3.22

RUN apk add --no-cache ca-certificates
COPY --from=build --chown=65532:65532 /out/scribe /usr/local/bin/scribe

USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/scribe"]
