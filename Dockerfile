FROM golang:1.24-alpine AS build
RUN apk add --no-cache ca-certificates
WORKDIR /src
COPY go.mod go.sum ./
COPY main.go ./
COPY internal/ ./internal/
RUN go mod tidy && CGO_ENABLED=0 go build -ldflags="-s -w" -o /nextcloud-mcp .

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /nextcloud-mcp /nextcloud-mcp
ENV NEXTCLOUD_MCP_CONFIG=/data/config.json
EXPOSE 8080
ENTRYPOINT ["/nextcloud-mcp"]
