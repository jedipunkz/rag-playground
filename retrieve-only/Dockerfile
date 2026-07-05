FROM golang:1.26-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/search ./cmd/search
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /out/load ./cmd/load

FROM alpine:3.22

RUN adduser -D -g '' appuser
WORKDIR /app
COPY --from=build /out/search /app/search
COPY --from=build /out/load /app/load

USER appuser
EXPOSE 8080

CMD ["/app/search"]

