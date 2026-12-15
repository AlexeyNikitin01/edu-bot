FROM golang:1.27.5 AS builder
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -o edu ./cmd

FROM alpine:latest

WORKDIR /app

COPY --from=builder /app/edu .
COPY migrations/postgres migrations/postgres
EXPOSE 8080

CMD ["./edu"]
