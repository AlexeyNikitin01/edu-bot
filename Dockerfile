FROM golang:1.27.5 AS source
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

FROM source AS bot-builder
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=linux go build -o edu ./cmd

FROM source AS mcp-builder
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=linux go build -o edu-mcp ./cmd/mcp

FROM alpine:latest AS mcp
WORKDIR /app
COPY --from=mcp-builder /app/edu-mcp .
CMD ["./edu-mcp"]

FROM alpine:latest

WORKDIR /app

COPY --from=bot-builder /app/edu .
EXPOSE 8080

CMD ["./edu"]
