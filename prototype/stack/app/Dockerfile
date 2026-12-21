FROM golang:1.27-alpine AS build
WORKDIR /src
COPY . .
RUN go mod init stackcheck && go mod tidy && go list -m github.com/signintech/gopdf golang.org/x/image github.com/jackc/pgx/v5 && CGO_ENABLED=0 go build -ldflags="-s -w" -o /app .
FROM gcr.io/distroless/static-debian13
COPY --from=build /app /app
ENTRYPOINT ["/app"]
