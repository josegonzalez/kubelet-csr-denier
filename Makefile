# kubelet-csr-denier Makefile. The e2e target uses an ISOLATED kubeconfig and
# a dedicated kind cluster; it never touches ~/.kube/config or the current
# context.

IMG ?= ghcr.io/josegonzalez/kubelet-csr-denier:dev
KIND_CLUSTER ?= kcd-e2e
KUBECONFIG_E2E ?= ./tmp/claude/$(KIND_CLUSTER).kubeconfig
CHART := charts/kubelet-csr-denier

.PHONY: all build test unit cover e2e lint vet fmt docker-build helm-lint helm-test helm-docs clean

all: build

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/kubelet-csr-denier ./cmd/kubelet-csr-denier

fmt:
	gofmt -w $(shell find . -name '*.go' -not -path './vendor/*')

vet:
	go vet ./...

lint: vet
	@command -v golangci-lint >/dev/null 2>&1 && golangci-lint run ./... || echo "golangci-lint not installed; ran go vet only"

# Unit tests (no cluster needed).
unit:
	go test ./... -race -count=1

test: unit

# Unit tests, failing unless every statement is covered.
cover:
	go test ./... -race -count=1 -coverprofile=coverage.out
	@total=$$(go tool cover -func=coverage.out | awk '/^total:/ {print $$3}'); \
	echo "total coverage: $$total"; \
	if [ "$$total" != "100.0%" ]; then \
		go tool cover -func=coverage.out | grep -v '100.0%'; \
		echo "coverage must be 100.0%"; \
		exit 1; \
	fi

# Full kind-based e2e with an isolated kubeconfig. The cluster is created and
# destroyed by the suite; KUBECONFIG points only at the isolated file.
e2e:
	@mkdir -p $(dir $(KUBECONFIG_E2E))
	KIND_CLUSTER=$(KIND_CLUSTER) KUBECONFIG=$(KUBECONFIG_E2E) IMG=$(IMG) \
		go test ./test/e2e/... -tags e2e -timeout 30m -count=1 -v

docker-build:
	docker build -t $(IMG) .

helm-lint:
	helm lint $(CHART)
	helm lint $(CHART) --set csrNodeSelector=kubip_assigned
	helm template kcd $(CHART) --set csrNodeSelector=kubip_assigned >/dev/null

helm-test:
	helm unittest $(CHART)

# helm-docs regenerates the chart README from README.md.gotmpl and the `# --`
# annotations in values.yaml. Pinned so local and CI output are byte-identical;
# the CI drift check reruns this target and fails on any diff.
HELM_DOCS_VERSION ?= v1.14.2
HELM_DOCS ?= go run github.com/norwoodj/helm-docs/cmd/helm-docs@$(HELM_DOCS_VERSION)

helm-docs:
	$(HELM_DOCS) --chart-search-root charts --sort-values-order file

clean:
	rm -rf bin coverage.out ./tmp/claude/$(KIND_CLUSTER).kubeconfig
