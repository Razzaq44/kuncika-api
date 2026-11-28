FROM golang:1.26-alpine AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-X go-rent/api/internal/platform.Version=${VERSION}" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -o /out/migrate ./cmd/migrate \
 && CGO_ENABLED=0 go build -trimpath -o /out/createuser ./cmd/createuser \
 && CGO_ENABLED=0 go build -trimpath -o /out/bootstrap ./cmd/bootstrap

FROM alpine:3.21
RUN addgroup -S app && adduser -S app -G app
WORKDIR /app
COPY --from=build /out/ /usr/local/bin/
COPY migrations ./migrations
USER app
ENV GIN_MODE=release
EXPOSE 8080
CMD ["api"]
