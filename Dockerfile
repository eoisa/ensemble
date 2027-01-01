FROM --platform=$BUILDPLATFORM node:24-bookworm-slim@sha256:57701ab7c5e907b8a28c043c4ae5dad66156fc2016bc05602f07d688cf2c0202 AS console
WORKDIR /work/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web/ ./
COPY sdk/typescript/src/ /work/sdk/typescript/src/
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
WORKDIR /work
ENV GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=console /work/internal/ui/dist/ ./internal/ui/dist/
ARG TARGETARCH
ARG TARGETOS
RUN test "$TARGETOS" = linux && test -s internal/ui/dist/index.html && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w" -o /ensemble ./cmd/ensemble

FROM scratch
LABEL org.opencontainers.image.source="https://github.com/eoisa/ensemble"
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /ensemble /ensemble
ENV ENSEMBLE_CONFIG=/run/ensemble/config.json
USER 65532:65532
EXPOSE 7310
STOPSIGNAL SIGTERM
ENTRYPOINT ["/ensemble"]
CMD ["serve"]
