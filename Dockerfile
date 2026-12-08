FROM --platform=$BUILDPLATFORM golang:1.27.4 AS build

ARG TARGETOS
ARG TARGETARCH

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ cmd/
COPY internal/ internal/
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/kubelet-csr-denier ./cmd/kubelet-csr-denier

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/kubelet-csr-denier /kubelet-csr-denier

USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/kubelet-csr-denier"]
