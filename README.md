# go-log-aggregator

[![CI](https://github.com/getSafiq/go-log-aggregator/actions/workflows/ci.yml/badge.svg)](https://github.com/getSafiq/go-log-aggregator/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-1.24+-00ADD8?logo=go&logoColor=white)](https://go.dev/)

A concurrent, zero-dependency log ingestion and full-text search service in Go featuring **TCP NDJSON** & **HTTP batch ingestion**, a bounded **worker pool**, a thread-safe **inverted index**, and a recursive-descent **Query DSL**.

## Why / Benefits

- **Instant log visibility without heavy clusters**: Run a single lightweight Go binary instead of deploying Elasticsearch + Logstash for dev, staging, or edge services.
- **High-throughput non-blocking ingest**: Decouples TCP and HTTP producers from index writes via a configurable worker pool with explicit backpressure counters.
- **Expressive search Query DSL**: Filter logs with boolean logic (`AND`, `OR`, `NOT`), parentheses, exact quoted phrases, field filters (`level:error`, `service:auth`, `field.user_id:42`), and RFC3339 time windows.
- **Bounded memory footprint**: Automatic FIFO eviction keeps memory usage predictable under continuous log streams.

## Use Cases

1. **Microservice Log Centralization**: Stream JSON logs over TCP from sidecars or containers and search across services in real time.
2. **CI / Staging Diagnostics**: Spin up an ephemeral log collector alongside integration test suites and query failure traces via HTTP.
3. **Search & Concurrency Reference**: Explore inverted index posting-list intersection, recursive-descent parsing, and Go worker-pool draining.

## Who It's For

- Platform and backend engineers needing a lightweight, embeddable log search engine.
- Developers learning full-text indexing, query DSL parsers, and concurrent Go networking.

## Features

- **Dual Ingestion Protocols**:
  - **TCP (`:9000`)**: High-speed streaming NDJSON or plain-text line ingestion.
  - **HTTP (`POST /api/v1/logs`)**: Accepts single JSON objects, JSON arrays, or NDJSON batches.
- **Concurrent Worker Pool**: Configurable worker count and channel buffer with graceful drain on `SIGINT`/`SIGTERM`.
- **Inverted Index**: Tokenized full-text posting lists with smallest-set-first intersection and facet counts (`by_level`, `by_service`).
- **Query DSL**: Supports `AND`, `OR`, `NOT`, parentheses, `"exact phrases"`, prefix terms like `time*`, and `key:value` field filters.

## Architecture

```mermaid
flowchart LR
    TCP([TCP NDJSON :9000]) --> Pool[Bounded Worker Pool]
    HTTP([HTTP POST /api/v1/logs :8080]) --> Pool
    Pool --> Index[(Thread-Safe Inverted Index)]
    Search([GET /api/v1/search?q=...]) --> Parser[Query DSL Parser]
    Parser --> Index
```

## Tech Stack

- **Language**: Go 1.24+ (100% standard library — zero third-party runtime dependencies)

## Quick Start

### Local

```bash
git clone https://github.com/getSafiq/go-log-aggregator.git
cd go-log-aggregator
go run ./cmd/aggregator
```

### Docker Compose

```bash
docker compose up --build
```

## Usage Examples

```bash
# Ingest a batch over HTTP
curl -s -X POST http://localhost:8080/api/v1/logs \
  -H "Content-Type: application/json" \
  -d '[
    {"level":"error","service":"payments","message":"database deadlock detected","fields":{"order_id":"ord-99"}},
    {"level":"info","service":"auth","message":"user signed in"}
  ]'

# Stream NDJSON over TCP
echo '{"level":"error","service":"auth","message":"token signature invalid"}' | nc localhost 9000

# Search using the Query DSL
curl -s --get --data-urlencode 'q=level:error AND (service:payments OR service:auth) NOT retry' \
  http://localhost:8080/api/v1/search

# Inspect index and worker pool stats
curl -s http://localhost:8080/api/v1/stats
```

A trailing `*` on a bare token matches its prefix, ignoring case. For
example, `time* AND slow` finds `slow timeout` or `slow timer` but not
`slow uptime`. Prefixes search messages and custom field values. Quoted
phrases and `key:value` filters keep their existing meaning, and a query
of just `*` still matches every entry.

## Configuration

| Environment Variable | Default | Description |
| --- | --- | --- |
| `LOG_HTTP_ADDR` | `:8080` | HTTP API listen address |
| `LOG_TCP_ADDR` | `:9000` | TCP NDJSON ingest listen address |
| `LOG_WORKERS` | `4` | Number of concurrent indexing worker goroutines |
| `LOG_QUEUE_SIZE` | `8192` | Bounded ingestion channel capacity |
| `LOG_MAX_ENTRIES` | `100000` | Maximum log entries retained in memory |

## Testing

```bash
go test -race -v -cover ./...
```

## Project Structure

```text
.
├── cmd/aggregator/main.go     # Server wiring & graceful shutdown
├── internal/
│   ├── index/inverted.go      # Thread-safe inverted index + ring eviction
│   ├── ingest/                # Worker pool, TCP server, HTTP API + e2e tests
│   ├── model/log.go           # LogEntry schema & normalization
│   └── query/                 # Recursive-descent Query DSL parser + unit tests
├── Dockerfile
├── docker-compose.yml
└── Makefile
```

## Roadmap

- [ ] Disk-backed segmented write-ahead log for persistence across restarts
- [ ] Regex field matchers (`message~=/timeout.*/`) in the Query DSL
- [ ] Server-Sent Events (SSE) live tail endpoint (`GET /api/v1/tail`)
- [ ] Prometheus metrics endpoint for ingestion throughput and drop rate

## Contributing

Contributions are warmly welcomed! See [CONTRIBUTING.md](CONTRIBUTING.md) and explore open [`good first issue`](https://github.com/getSafiq/go-log-aggregator/labels/good%20first%20issue) items to get started.

## License

This project is licensed under the MIT License — see [LICENSE](LICENSE) for details.

## Author

**MD. Safiqul Islam Sumon**
- GitHub: [@getSafiq](https://github.com/getSafiq)
- LinkedIn: [linkedin.com/in/safiqul-islam-sumon](https://www.linkedin.com/in/safiqul-islam-sumon/)
