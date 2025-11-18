FROM golang:1.23-alpine AS builder

WORKDIR /app
COPY . .
RUN go mod download
RUN go build -o api .

FROM alpine:3.20
WORKDIR /app
COPY --from=builder /app/api /app/api

EXPOSE 5001
CMD ["/app/api"]
