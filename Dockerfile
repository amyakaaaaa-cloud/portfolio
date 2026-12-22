FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
# Only sources are copied, so no local secrets can end up in the image.
COPY *.go ./
COPY migrations ./migrations
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /site .

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /site /site
EXPOSE 8080
ENTRYPOINT ["/site"]
