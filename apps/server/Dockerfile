FROM node:24-alpine AS web-build
WORKDIR /src/apps/web
COPY apps/web/package.json apps/web/package-lock.json ./
RUN npm ci
COPY apps/web/ ./
RUN npm run build

FROM golang:1.24-alpine AS build
WORKDIR /src
COPY apps/server/go.mod apps/server/go.sum* ./
RUN go mod download
COPY apps/server/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/archivelens ./cmd/archivelens

FROM gcr.io/distroless/static-debian12:nonroot
LABEL org.opencontainers.image.source="https://git.gladden.dev/ryan.gladden/archivelens"
ENV WEB_STATIC_DIR=/opt/archivelens/web
COPY --from=web-build /src/apps/web/build /opt/archivelens/web
COPY --from=build /out/archivelens /usr/local/bin/archivelens
COPY config/discovery-query-v1.json /etc/archivelens/discovery-query-v1.json
COPY config/classification-taxonomy.example.yaml /etc/archivelens/classification-taxonomy.yaml
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/archivelens"]
