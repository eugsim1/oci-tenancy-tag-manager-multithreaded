FROM golang:1.24 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -buildvcs=false -trimpath -ldflags="-s -w" -o /out/ocitag-api ./cmd/ocitag-api

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/ocitag-api /app/ocitag-api
COPY config /app/config
COPY groups /app/groups
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app/ocitag-api"]
CMD ["-listen", "0.0.0.0:8080"]
