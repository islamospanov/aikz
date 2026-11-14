FROM node:26-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web .
RUN npm run build

FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /aikz ./cmd/aikz

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /aikz /aikz
COPY --from=web /web/dist /web
ENV AIKZ_WEB_DIR=/web
EXPOSE 8080
ENTRYPOINT ["/aikz"]
