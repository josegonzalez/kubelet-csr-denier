IMAGE ?= ghcr.io/josegonzalez/kubelet-csr-denier
TAG ?= dev
CHART := charts/kubelet-csr-denier

.PHONY: build test cover lint helm-lint helm-test docker-build check

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o dist/kubelet-csr-denier ./cmd/kubelet-csr-denier

test:
	go test -race -count=1 ./...

# Fails unless every statement is covered.
cover:
	go test -race -count=1 -coverprofile=coverage.out ./...
	@total=$$(go tool cover -func=coverage.out | awk '/^total:/ {print $$3}'); \
	echo "total coverage: $$total"; \
	if [ "$$total" != "100.0%" ]; then \
		go tool cover -func=coverage.out | grep -v '100.0%'; \
		echo "coverage must be 100.0%"; \
		exit 1; \
	fi

lint:
	go vet ./...
	golangci-lint run ./...

helm-lint:
	helm lint $(CHART)
	helm lint $(CHART) --set csrNodeSelector=kubip_assigned

helm-test:
	helm unittest $(CHART)

docker-build:
	docker build -t $(IMAGE):$(TAG) .

check: lint cover helm-lint helm-test
