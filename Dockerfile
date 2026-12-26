FROM golang:1.27.5-alpine AS build

WORKDIR /src
COPY go.mod ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/acta ./cmd/acta

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/acta /acta
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/acta"]
