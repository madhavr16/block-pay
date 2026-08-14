# BlockPay Architecture Diagram Brief

Create a clean, modern, left-to-right architecture diagram for **BlockPay**, a Go-based crypto payment backend. Use a dark navy background, rounded service cards, white labels, subtle teal highlights for API/data flow, purple for blockchain flow, and amber for asynchronous webhooks. Keep it suitable for a GitHub README or portfolio case study.

## Components

### Client and API boundary

- **Merchant / Client Application**
  - Creates merchants and receives a one-time API key.
  - Creates payment intents using `Authorization: Bearer <api_key>` and an `Idempotency-Key`.
  - Retrieves payments and inspects or replays webhook deliveries.

- **BlockPay API (Go)**
  - REST API, API-key authentication, merchant isolation, idempotency validation, request observability, health checks, and metrics.
  - Main endpoints: `/merchants`, `/payments`, `/webhook-deliveries`, `/healthz`, `/readyz`, `/metrics`.

### Persistent and cache layer

- **PostgreSQL**
  - System of record for merchants, hashed API keys, payments, idempotency records, blockchain settlements, and webhook deliveries.
  - Payment creation transactionally writes the payment, settlement job, creation webhook job, and idempotency record.

- **Redis**
  - Cache-aside payment cache.
  - Cache is invalidated after blockchain confirmation.

### Asynchronous workers

- **Blockchain Worker (Go)**
  - Claims pending settlement jobs from PostgreSQL.
  - Submits a real local Ethereum transaction.
  - Persists transaction hash and moves job from `pending` to `submitted`.
  - Polls transaction receipt after restart instead of re-submitting.
  - Marks payment `confirmed`, invalidates Redis, and queues `payment.confirmed` webhook.

- **Webhook Worker (Go)**
  - Claims pending webhook deliveries from PostgreSQL.
  - Signs webhook payloads with HMAC SHA-256.
  - Delivers to the merchant endpoint with retries and exponential backoff.
  - Failed deliveries can be replayed through the API.

### Local blockchain and external receiver

- **Ganache Local Ethereum Node**
  - Local development network.
  - Receives and mines settlement transactions.
  - Returns receipts used to confirm payment status.

- **Merchant Webhook Endpoint**
  - External merchant-owned receiver.
  - Receives `payment.created` and `payment.confirmed` events.

### Development infrastructure

- **Docker Compose** starts PostgreSQL, Redis, Ganache, migration service, API, blockchain worker, webhook worker, and a local webhook receiver.
- **Migration Service** applies ordered SQL migrations before API/workers start.
- **GitHub Actions CI** runs formatting checks, Go tests, and Compose validation.

## Main payment flow

Draw numbered arrows for this sequence:

1. Merchant Client sends `POST /payments` to BlockPay API with bearer API key and idempotency key.
2. API authenticates the merchant, validates the request, then transactionally stores the payment, idempotency record, settlement job, and `payment.created` webhook job in PostgreSQL.
3. API caches the payment in Redis and returns the pending payment.
4. Webhook Worker sends the `payment.created` event to the Merchant Webhook Endpoint.
5. Blockchain Worker claims the settlement job from PostgreSQL and submits a payment-tagged transaction to Ganache.
6. Ganache mines the transaction and makes a successful receipt available.
7. Blockchain Worker records the transaction hash, marks the payment confirmed in PostgreSQL, invalidates Redis, and queues `payment.confirmed` webhook delivery.
8. Webhook Worker signs and sends `payment.confirmed` to the Merchant Webhook Endpoint.
9. Merchant Client can query payment status and webhook delivery history through BlockPay API.

## Important callouts

- **Security:** API keys are returned once and stored only as SHA-256-derived hashes.
- **Idempotency:** the same merchant key plus identical request returns the original payment; changed request data is rejected.
- **Durability:** submitted blockchain hashes are persisted; worker restarts resume receipt tracking instead of sending duplicate transactions.
- **Webhook reliability:** deliveries are persisted, retried, observable, and replayable when failed.

## Layout guidance

- Place Merchant Client at far left.
- Place BlockPay API in the center-left.
- Place PostgreSQL and Redis directly below API.
- Place Blockchain Worker above/right of PostgreSQL, connected to Ganache at far right.
- Place Webhook Worker below/right of PostgreSQL, connected to Merchant Webhook Endpoint at far right.
- Put Docker Compose, Migrations, and CI as small supporting badges or a footer—not on the main critical path.
- Label asynchronous job hand-offs from PostgreSQL to workers as **durable queue / worker claim**.
