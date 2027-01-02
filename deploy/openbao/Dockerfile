# OpenBao image with the oauthapp plugin baked into the dev plugin directory.
ARG BASE_IMAGE=quay.io/openbao/openbao:latest

FROM golang:1.24-alpine AS plugin
ARG PLUGIN_REF=main
ENV CGO_ENABLED=0 GOTOOLCHAIN=auto
RUN apk add --no-cache git
WORKDIR /src
RUN git clone --depth 1 --branch "${PLUGIN_REF}" \
      https://github.com/openbao/openbao-plugin-secrets-oauthapp.git .
RUN go build -trimpath -ldflags="-s -w" -o /out/oauthapp ./cmd/openbao-plugin-secrets-oauthapp \
 && chmod 0755 /out/oauthapp

FROM ${BASE_IMAGE}
COPY --from=plugin /out/oauthapp /openbao/plugins/oauthapp
