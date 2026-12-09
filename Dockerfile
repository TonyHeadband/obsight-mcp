FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/obsight-mcp ./cmd/obsight-mcp

FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/obsight-mcp /obsight-mcp
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/obsight-mcp"]
