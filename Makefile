# l2c — Latin to Cyrillic conversion API
BINARY     := l2c-api
IMAGE      := registry.digitalocean.com/mongols-app/l2c
TAG        ?= latest
GO         := go
DOCKER     := docker
COMPOSE    := docker compose
KUBECTL    := kubectl

.PHONY: help build run test deps clean docker-build docker-run docker-push compose-up compose-down k8s-apply k8s-delete lint prepare-data install-deps

help:
	@echo "l2c — Latin to Cyrillic microservice"
	@echo ""
	@echo "Usage: make [target]"
	@echo ""
	@echo "Targets:"
	@echo "  help          Show this help (default)"
	@echo "  build         Build Go binary ($(BINARY))"
	@echo "  run           Run the API locally (port 8080)"
	@echo "  test          Run tests"
	@echo "  deps          Download and tidy Go modules"
	@echo "  lint          Run go vet"
	@echo "  clean         Remove built binary"
	@echo "  prepare-data  Build bigram CSV (python3; needs: make install-deps)"
	@echo "  install-deps  pip install -r requirements.txt (for scripts)"
	@echo "  docker-build  Build Docker image $(IMAGE):$(TAG)"
	@echo "  docker-run    Run container (port 8080)"
	@echo "  docker-push   Push image $(IMAGE):$(TAG) to registry"
	@echo "  compose-up    Start with Docker Compose (infra/)"
	@echo "  compose-down  Stop Docker Compose"
	@echo "  k8s-apply     Apply Kubernetes manifests (infra/k8s/)"
	@echo "  k8s-delete    Delete Kubernetes resources"

build:
	$(GO) build -ldflags="-s -w" -o $(BINARY) .

# Run (if 8080 in use: PORT=8081 make run, or: lsof -ti :8080 | xargs kill)
run: build
	./$(BINARY)
	# If 8080 is in use: PORT=8081 make run  (or kill process: lsof -ti :8080 | xargs kill)

test:
	$(GO) test ./...

deps:
	$(GO) mod download
	$(GO) mod tidy

lint:
	$(GO) vet ./...

clean:
	rm -f $(BINARY)

install-deps:
	[ -d .venv ] || python3 -m venv .venv
	.venv/bin/pip install -r requirements.txt

prepare-data: install-deps
	.venv/bin/python scripts/prepare_data.py

docker-build:
	$(DOCKER) build -t $(IMAGE):$(TAG) .

docker-run: docker-build
	$(DOCKER) run --rm -p 8080:8080 -e PORT=8080 -e DATA_DIR=/app/data $(IMAGE):$(TAG)

docker-push: docker-build
	$(DOCKER) push $(IMAGE):$(TAG)

compose-up:
	$(COMPOSE) -f infra/docker-compose.yml up --build -d

compose-down:
	$(COMPOSE) -f infra/docker-compose.yml down

k8s-apply:
	$(KUBECTL) apply -f infra/k8s/namespace.yaml
	$(KUBECTL) apply -f infra/k8s/app.yaml
	$(KUBECTL) apply -f infra/k8s/ingress.yaml

k8s-delete:
	$(KUBECTL) delete -f infra/k8s/ingress.yaml --ignore-not-found
	$(KUBECTL) delete -f infra/k8s/app.yaml --ignore-not-found
	$(KUBECTL) delete -f infra/k8s/namespace.yaml --ignore-not-found
