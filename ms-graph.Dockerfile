FROM registry.suse.com/bci/golang:1.26 AS builder

# Ensure a portable, static-ish binary
ENV CGO_ENABLED=0 GOOS=linux GOARCH=amd64

# Copy and download dependencies
COPY go.mod go.sum ./
RUN go mod download

ADD . /build
WORKDIR /build
RUN go build ./cmd/scim-schreiber-ms-graph/

FROM registry.suse.com/bci/bci-minimal

COPY --from=builder /build/scim-schreiber-ms-graph /scim-schreiber-ms-graph

CMD ["/scim-schreiber-ms-graph"]
