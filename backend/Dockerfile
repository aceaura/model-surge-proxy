FROM ghcr.io/cirruslabs/flutter:stable AS web
WORKDIR /app
COPY frontend/pubspec.yaml frontend/pubspec.lock ./
RUN flutter pub get
COPY frontend/ ./
RUN flutter build web --release --pwa-strategy=none

FROM golang:1.26-alpine AS build
WORKDIR /src/backend
ARG GOPROXY
ENV GOPROXY=${GOPROXY}
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=web /app/build/web/ ./httpapi/adminweb/dist/
RUN CGO_ENABLED=0 go build -trimpath -o /out/model-surge-proxy-backend ./cmd/server

FROM alpine:3.21
RUN adduser -D -u 10001 msp \
    && mkdir -p /var/lib/msp /etc/msp /var/log/msp /usr/share/licenses/model-surge-proxy \
    && chown msp:msp /var/lib/msp /etc/msp /var/log/msp \
    && chmod 0700 /var/lib/msp /var/log/msp
COPY --from=build /out/model-surge-proxy-backend /usr/local/bin/model-surge-proxy-backend
COPY LICENSE /usr/share/licenses/model-surge-proxy/LICENSE
COPY backend/kernel/LICENSE.mihomo /usr/share/licenses/model-surge-proxy/LICENSE.mihomo
USER 10001:10001
EXPOSE 12354 17890-17999
ENTRYPOINT ["/usr/local/bin/model-surge-proxy-backend"]
