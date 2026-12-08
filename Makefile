# kubelet-csr-denier Makefile. The e2e target uses an ISOLATED kubeconfig and
# a dedicated kind cluster; it never touches ~/.kube/config or the current
# context.

IMG ?= ghcr.io/josegonzalez/kubelet-csr-denier:dev
KIND_CLUSTER ?= kcd-e2e
KUBECONFIG_E2E ?= ./tmp/claude/$(KIND_CLUSTER).kubeconfig
CHART := charts/kubelet-csr-denier

# CLI tools are pinned as Go modules under tools/<name> (one module per tool so
# their dependencies don't collide), which lets dependabot keep them current.
# `make tools` builds them all into bin/tools.
TOOLS_BIN := $(CURDIR)/bin/tools
HELM := $(TOOLS_BIN)/helm
HELM_UNITTEST := $(TOOLS_BIN)/helm-unittest
HELM_DOCS := $(TOOLS_BIN)/helm-docs
KIND := $(TOOLS_BIN)/kind

.PHONY: all build tools test unit cover e2e lint vet fmt docker-build helm-lint helm-test helm-docs clean

all: build

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/kubelet-csr-denier ./cmd/kubelet-csr-denier

tools:
	@for dir in tools/*/; do GOBIN=$(TOOLS_BIN) go -C $$dir install tool || exit 1; done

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
e2e: tools
	@mkdir -p $(dir $(KUBECONFIG_E2E))
	PATH=$(TOOLS_BIN):$$PATH KIND_CLUSTER=$(KIND_CLUSTER) KUBECONFIG=$(KUBECONFIG_E2E) IMG=$(IMG) \
		go test ./test/e2e/... -tags e2e -timeout 30m -count=1 -v

docker-build:
	docker build -t $(IMG) .

helm-lint: tools
	$(HELM) lint $(CHART)
	$(HELM) lint $(CHART) --set csrNodeSelector=kubip_assigned
	$(HELM) template kcd $(CHART) --set csrNodeSelector=kubip_assigned >/dev/null

helm-test: tools
	$(HELM_UNITTEST) $(CHART)

# helm-docs regenerates the chart README from README.md.gotmpl and the `# --`
# annotations in values.yaml. Pinned in tools/helm-docs so local and CI output
# are byte-identical; the CI drift check reruns this target and fails on any
# diff.
helm-docs: tools
	$(HELM_DOCS) --chart-search-root charts --sort-values-order file

clean:
	rm -rf bin coverage.out ./tmp/claude/$(KIND_CLUSTER).kubeconfig
