FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/scry .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/scry-demo ./hack/wasm-demo

FROM alpine:3.21
RUN apk add --no-cache ca-certificates ncurses-terminfo-base
COPY --from=builder /out/scry /usr/local/bin/scry
COPY --from=builder /out/scry-demo /usr/local/bin/scry-demo
ENV TERM=xterm-256color
ENTRYPOINT ["/usr/local/bin/scry-demo"]
