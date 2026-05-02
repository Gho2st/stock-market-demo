# Stock Market Simulator

A simplified stock market simulator built in Go. Stocks have a fixed price of 1, the **Bank** is the sole liquidity provider, **Wallets** can buy and sell single stocks, and every successful operation is recorded in an immutable **Audit Log**.

The service is designed for **high availability**: it runs as multiple replicas behind a load balancer, sharing a single Postgres database. Killing one replica does not interrupt the service.

---

## Quick Start

Requires Docker (with Compose plugin). Tested on macOS and Linux, both arm64 and amd64.

```bash
docker compose up --build
```

The API is available at `http://localhost:8080`.

To stop:

```bash
docker compose down       # stop containers
docker compose down -v    # stop and wipe the database
```

### Running locally without Docker

Requires Go 1.26+. Uses an embedded SQLite database, no external dependencies.

```bash
go run . --port 8080
```

---

## Architecture
    ┌─────────────────────────────────────────────┐
    │              localhost:8080                 │
    └────────────────────┬────────────────────────┘
                         │
                   ┌─────▼─────┐
                   │   nginx   │  load balancer (round-robin)
                   └─────┬─────┘
              ┌──────────┴──────────┐
          ┌───▼───┐             ┌───▼───┐
          │ app1  │             │ app2  │   Go + Gin + GORM
          └───┬───┘             └───┬───┘
              └──────────┬──────────┘
                   ┌─────▼─────┐
                   │ postgres  │   shared state
                   └───────────┘

**Why this setup:**

- **Postgres** instead of SQLite for shared state. Real `SELECT … FOR UPDATE` row-level locking is required for safe concurrent buy/sell across replicas. SQLite serializes writes globally, which doesn't scale across instances.
- **Two app replicas** for high availability. If one dies, nginx routes traffic to the other.
- **nginx** as the load balancer. It detects failed upstreams (`max_fails=1 fail_timeout=5s`) and retries failed requests on healthy replicas (`proxy_next_upstream`).
- The number of replicas is trivial to scale; two is sufficient to demonstrate HA.

---

## API

All endpoints follow the spec from the task. Bank, wallets, and audit log are initially empty.

### `POST /stocks` — set bank state

```bash
curl -X POST http://localhost:8080/stocks \
  -H "Content-Type: application/json" \
  -d '{"stocks":[{"name":"AAPL","quantity":100},{"name":"GOOG","quantity":50}]}'
```

Replaces the entire bank state. Returns `200 OK`.

### `GET /stocks` — get bank state

```bash
curl http://localhost:8080/stocks
# {"stocks":[{"name":"AAPL","quantity":100},{"name":"GOOG","quantity":50}]}
```

### `POST /wallets/{wallet_id}/stocks/{stock_name}` — buy or sell

```bash
curl -X POST http://localhost:8080/wallets/wallet1/stocks/AAPL \
  -H "Content-Type: application/json" \
  -d '{"type":"buy"}'
```

- `200` — operation succeeded.
- `404` — stock does not exist in the bank.
- `400` — for `buy`: bank has no shares; for `sell`: wallet has no shares.

The wallet is created implicitly on first buy. Each operation transfers exactly one share between bank and wallet.

### `GET /wallets/{wallet_id}` — get wallet state

```bash
curl http://localhost:8080/wallets/wallet1
# {"id":"wallet1","stocks":[{"name":"AAPL","quantity":3}]}
```

### `GET /wallets/{wallet_id}/stocks/{stock_name}` — get single stock quantity

```bash
curl http://localhost:8080/wallets/wallet1/stocks/AAPL
# 3
```

Returns a bare integer, as specified.

### `GET /log` — audit log

```bash
curl http://localhost:8080/log
# {"log":[{"ID":1,"Type":"buy","WalletID":"wallet1","StockName":"AAPL"},...]}
```

Contains only successful operations, in the order they occurred. The log is written within the same transaction as the buy/sell, guaranteeing consistency.

### `POST /chaos` — kill this instance

```bash
curl -X POST http://localhost:8080/chaos
```

Terminates the process serving this request. Used to validate the HA setup. The replica is auto-restarted by Docker Compose's `restart: on-failure` policy.

---

## Validating High Availability

After `docker compose up`, in another terminal:

```bash
# Seed the bank
curl -X POST http://localhost:8080/stocks \
  -H "Content-Type: application/json" \
  -d '{"stocks":[{"name":"AAPL","quantity":100}]}'

# Watch the compose logs - you'll see requests alternate between app1 and app2
for i in {1..6}; do curl -s http://localhost:8080/stocks; echo; done

# Kill one instance
curl -X POST http://localhost:8080/chaos

# Verify the API is still responsive (handled by the surviving instance)
curl http://localhost:8080/stocks
curl -X POST http://localhost:8080/wallets/w1/stocks/AAPL \
  -H "Content-Type: application/json" -d '{"type":"buy"}'
```

The killed replica restarts automatically within a few seconds, after which traffic is balanced again.

---

## Tests

Unit tests cover the repository layer (transactional logic, error paths, audit log invariants, and concurrency safety).

```bash
go test ./...
go test -v ./...   # verbose output
```

The concurrency test (`TestBuy_Concurrent_NoOversell`) verifies the transactional invariants: the bank never goes negative, total stock is conserved, and the audit log entry count matches the number of successful operations.

---

## Tech Stack

- **Go 1.26**, [Gin](https://github.com/gin-gonic/gin) for HTTP routing
- **GORM** for database access, with both SQLite and Postgres drivers
- **Postgres 16** (via Docker) for HA setup; SQLite for local development and tests
- **nginx** as the load balancer
- **testify** for test assertions

---

## Project Structure
.
├── main.go                          # entrypoint, wiring, DB driver selection
├── internal/
│   ├── handler/handler.go           # HTTP handlers (Gin)
│   ├── repository/
│   │   ├── repository.go            # transactional business logic
│   │   └── repository_test.go       # unit tests
│   └── model/models.go              # GORM models
├── Dockerfile                       # multi-stage build, ~30 MB final image
├── docker-compose.yml               # postgres + 2x app + nginx
├── nginx.conf                       # round-robin LB with retry on failure
└── README.md

---

## Configuration

The application reads configuration from environment variables (and a `--port` flag):

| Variable    | Default     | Description                                    |
|-------------|-------------|------------------------------------------------|
| `PORT`      | `8080`      | HTTP port (overridden by `--port` flag)        |
| `DB_DRIVER` | *(unset)*   | `postgres` to use Postgres, otherwise SQLite   |
| `DB_DSN`    | *(unset)*   | Postgres connection string (required if `DB_DRIVER=postgres`) |
| `DB_PATH`   | `stock.db`  | SQLite file path (used when `DB_DRIVER` is not `postgres`) |
