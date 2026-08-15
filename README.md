# BlockPay

BlockPay is a backend-first crypto payment infrastructure project built in phases.

## Architecture

![BlockPay architecture](docs/blockpay-architecture.png)

The diagram shows the synchronous API path, durable PostgreSQL-backed worker queues,
local Ethereum settlement flow, webhook delivery lifecycle, and supporting development
infrastructure. The editable generation brief is available in
[`docs/architecture-diagram-brief.md`](docs/architecture-diagram-brief.md).

## Phase Roadmap

### Phase 1: Foundation
- Go service skeleton
- Configuration loading
- Health endpoint
- Clean package boundaries

### Phase 2: Core API Slice
- Merchant creation and lookup
- Payment intent creation and lookup
- In-memory repository for fast iteration
- Request validation

### Phase 3: PostgreSQL Persistence
- Merchants
- Payment intents
- Payment status lifecycle
- Database migrations

Use `BLOCKPAY_DATABASE_URL` to point the service at PostgreSQL. If it is unset, the service falls back to the in-memory store so the API stays runnable during early development.

### Phase 4: Redis and Idempotency
- Cache-aside reads
- Idempotency keys
- Rate limiting

Set `BLOCKPAY_REDIS_URL` to enable Redis-backed payment caching. If it is unset, the app falls back to an in-memory cache so the API still runs without Redis.

### Phase 5: Webhooks and Workers
- Webhook delivery
- Retry handling
- Dead-letter handling

Webhooks are now enqueued on payment creation when a merchant has a webhook URL configured.

Run the webhook worker:

```bash
go run ./cmd/webhook-worker
```

Required environment variables for worker execution:

- BLOCKPAY_DATABASE_URL

### Phase 6: Blockchain Settlement
- Local Ethereum dev network
- Transaction submission
- On-chain confirmation tracking

The blockchain worker consumes pending settlement jobs, marks payments as confirmed, records a transaction hash, and emits `payment.confirmed` webhooks.

Run the blockchain worker:

```bash
go run ./cmd/blockchain-worker
```

Required environment variables for worker execution:

- BLOCKPAY_DATABASE_URL
- BLOCKPAY_ETHEREUM_RPC_URL (for example `http://localhost:8545`)
- BLOCKPAY_ETHEREUM_PRIVATE_KEY (a funded local-devnet account)

For each settlement, the worker submits a zero-value transaction from the configured
development account to itself with the payment ID in transaction data. It marks a payment
confirmed only after the node returns a successful receipt. The Compose stack starts a
Ganache node on `localhost:8545`; its private key is development-only.

### Phase 7: Deployment
- Docker Compose
- Observability
- Production-style shutdown and health checks

The compose setup includes PostgreSQL, Redis, the API, the webhook worker, the blockchain worker, and a local webhook receiver.

Run the full stack:

```bash
docker compose up --build
```

The `migrate` service applies every SQL file in `migrations/` before the API and workers
start. After the stack is ready, verify the full local flow with:

```powershell
.\scripts\smoke-test.ps1
```

The smoke test creates a merchant and payment, waits for an on-chain confirmation, and
verifies the `payment.created` and `payment.confirmed` webhooks were delivered.

The API contract is available in [`openapi.yaml`](openapi.yaml). CI runs formatting, Go tests,
and Compose validation on every push and pull request.

## Webhook operations

Authenticated merchants can list deliveries with `GET /webhook-deliveries` (optional
`payment_id`, `status`, and `limit` filters), inspect one with
`GET /webhook-deliveries/{deliveryID}`, and replay failed deliveries with
`POST /webhook-deliveries/{deliveryID}/replay`.

## Authentication

`POST /merchants` returns an `api_key` once. Store it securely: BlockPay retains only its
SHA-256 hash. All payment endpoints require `Authorization: Bearer <api_key>` and only allow
access to the authenticated merchant's payments.

Payment creation also requires an `Idempotency-Key` header (1–255 characters). Repeating a
request with the same key and identical payment fields returns the original payment; reusing
the key with different fields returns `400`.

Settlement jobs move from `pending` to `submitted` as soon as their transaction hash is
persisted. If a worker restarts, it resumes receipt polling for that hash instead of sending
another transaction. A database uniqueness constraint ensures that each payment can enqueue
at most one `payment.confirmed` webhook.

The API exposes `GET /readyz` for Docker health checks.

Observability endpoints:

- `GET /metrics` for lightweight request counters and latency
- `X-Request-ID` response header on every API request
- access logs emitted for each HTTP request with method, path, status, and duration

## Run

```bash
go run ./cmd/api
```

The API is exposed at `http://localhost:8095` through Docker Compose and exposes `GET /healthz`, `POST /merchants`, and `POST /payments`.

Health endpoints:

- `GET /healthz` for process liveness
- `GET /readyz` for dependency readiness

### Example Requests

Create a merchant:

```bash
curl -X POST http://localhost:8095/merchants \
	-H "Content-Type: application/json" \
	-d '{"name":"Acme Commerce","webhook_url":"http://localhost:9000/webhooks/blockpay"}'
```

Create a payment:

```bash
curl -X POST http://localhost:8095/payments \
	-H "Content-Type: application/json" \
	-d '{"merchant_id":"MERCHANT_ID","amount_cents":2500,"currency":"USD"}'
```
