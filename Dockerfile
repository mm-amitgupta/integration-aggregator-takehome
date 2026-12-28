FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal

ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
	go build -trimpath -ldflags="-s -w" -o /out/integration-aggregator ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/integration-aggregator /integration-aggregator

EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/integration-aggregator"]
