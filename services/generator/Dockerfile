FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o generator .

FROM alpine:3.20
WORKDIR /app
COPY --from=builder /app/generator .
EXPOSE 8080
CMD ["./generator"]
