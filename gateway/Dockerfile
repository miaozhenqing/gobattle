FROM golang:1.26.1 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/gateway ./gateway/cmd

FROM alpine:3.22
WORKDIR /app
COPY --from=build /out/gateway ./gateway
ENTRYPOINT ["./gateway"]
