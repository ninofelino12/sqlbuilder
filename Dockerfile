FROM golang:1.25 AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN go build -o sqlforge ./cmd/sqlforge

FROM alpine:3.19

RUN apk --no-cache add ca-certificates

WORKDIR /root

COPY --from=builder /app/sqlforge .

EXPOSE 8080

CMD ["./sqlforge"]