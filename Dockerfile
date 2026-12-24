FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
# Only sources are copied, so no local secrets can end up in the image.
COPY *.go portrait.webp ./
COPY migrations ./migrations
COPY fonts ./fonts
COPY demos ./demos
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /site . && mkdir /images

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /site /site
# Uploaded pictures; mount a volume here. 65532 is the nonroot user.
COPY --from=build --chown=65532:65532 /images /images
ENV IMAGES_DIR=/images GOMEMLIMIT=200MiB
EXPOSE 8080
ENTRYPOINT ["/site"]
