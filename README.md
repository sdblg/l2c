# l2c — Latin to Cyrillic API

High-performance Go microservice that converts Latin script to Cyrillic (e.g. Mongolian transliteration) using the [Fiber](https://gofiber.io) framework. Supports bigram-model lookup, case preservation, and rule-based fallback.

## Features

- **REST API**: `POST /v1/convert` with JSON `{"text": "..."}` → `{"text": "<cyrillic>"}`
- **Bigram model**: Loads mappings from `data/bigram_data.csv` (longest-sequence first)
- **Context-aware "i"**: Maps to **й** at end of word or before consonant (e.g. *Sain* → *Сайн*)
- **Graceful shutdown**: SIGINT/SIGTERM handled
- **Docker & Kubernetes**: Multi-stage Dockerfile, Compose, and K8s manifests

## Prerequisites

- **Go 1.26+** (local run)
- **Docker** (container run)
- **kubectl** + cluster with Nginx Ingress & Cert-Manager (optional, for K8s)

## Quick start

```bash
# Build and run locally (port 8080)
make build && make run
# or
make run
```

```bash
# Health check
curl http://localhost:8080/health

# Convert
curl -X POST http://localhost:8080/v1/convert \
  -H "Content-Type: application/json" \
  -d '{"text":"Sain baina uu"}'
# → {"text":"Сайн байна уу"}
```

## API

| Method | Path           | Description                    |
|--------|----------------|--------------------------------|
| GET    | `/health`      | Health check → `{"status":"ok"}` |
| POST   | `/v1/convert`  | Convert Latin → Cyrillic       |

**Request (POST /v1/convert):**

```json
{ "text": "Sain" }
```

**Response:**

```json
{ "text": "Сайн" }
```

## Configuration

| Variable   | Default   | Description              |
|-----------|-----------|--------------------------|
| `PORT`    | `8080`    | HTTP listen port         |
| `DATA_DIR`| `./data`  | Directory of `bigram_data.csv` |

## Makefile commands

| Command         | Description                          |
|-----------------|--------------------------------------|
| `make help`     | Show all targets (default)           |
| `make build`    | Build binary `l2c-api`               |
| `make run`      | Build and run locally                |
| `make test`     | Run tests                            |
| `make deps`     | Download and tidy Go modules         |
| `make lint`     | Run `go vet`                         |
| `make clean`    | Remove built binary                  |
| `make docker-build` | Build image `registry.digitalocean.com/mongols-app/l2c:latest` |
| `make docker-run`   | Run container on port 8080       |
| `make docker-push`  | Push image to registry           |
| `make compose-up`   | Start stack with Docker Compose  |
| `make compose-down` | Stop Compose stack               |
| `make k8s-apply`    | Apply K8s manifests (infra/k8s/) |
| `make k8s-delete`   | Delete K8s resources              |

Override image tag: `make docker-build TAG=v1.0`

**Registry:** `registry.digitalocean.com/mongols-app` — before `make docker-push`, log in with:
`docker login registry.digitalocean.com`

## Docker

```bash
# Build
make docker-build
# or
docker build -t registry.digitalocean.com/mongols-app/l2c:latest .

# Run
make docker-run
# or
docker run --rm -p 8080:8080 -e DATA_DIR=/app/data registry.digitalocean.com/mongols-app/l2c:latest
```

## Docker Compose

```bash
make compose-up
# API at http://localhost:8080

make compose-down
```

Compose file: `infra/docker-compose.yml` (builds from repo root, exposes 8080).

## Kubernetes

Manifests in `infra/k8s/` (namespace **mongols-app**):

- **namespace.yaml** — Creates `mongols-app` namespace
- **app.yaml** — Deployment (2 replicas, 100m CPU / 128Mi limit), ClusterIP Service (port 80 → 8080)
- **ingress.yaml** — Nginx Ingress for `l2c.mongols.app`, TLS via Cert-Manager `letsencrypt-prod`

```bash
# Deploy
make k8s-apply

# Remove
make k8s-delete
```

Ensure the image is pushed (`make docker-push` after `docker login registry.digitalocean.com`). If the pod shows **Init:ErrImagePull**, create an image pull secret: `kubectl create secret docker-registry registry-digitalocean --docker-server=registry.digitalocean.com --docker-username=<DO_TOKEN> --docker-password=<DO_TOKEN> -n mongols-app`

## Project layout

```
.
├── main.go                 # Fiber app, routes, graceful shutdown
├── go.mod
├── Makefile
├── Dockerfile              # Multi-stage: build + run
├── data/
│   └── bigram_data.csv     # Latin → Cyrillic mappings (bigrams + single chars)
├── internal/
│   └── converter/
│       └── engine.go       # Conversion logic, model load, fallback rules
└── infra/
    ├── docker-compose.yml
    └── k8s/
        ├── namespace.yaml  # mongols-app namespace
        ├── app.yaml        # Deployment + Service
        └── ingress.yaml    # Ingress + TLS
```

## License

See repository.
