# keep the Go version in sync with .github/workflows/test.yaml
FROM golang:1.27.4-alpine AS builder
ARG VERSION=dev

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-X main.version=$VERSION" -o /out/template7-cli ./cmd/template7-cli

FROM alpine:3.22

# fixed numeric ids, like the backend image
RUN addgroup -S -g 10001 app && adduser -S -u 10001 -G app app
COPY --from=builder /out/template7-cli /usr/local/bin/template7-cli

USER 10001:10001
ENTRYPOINT ["template7-cli"]
