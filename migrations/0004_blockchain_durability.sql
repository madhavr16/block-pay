-- A submitted transaction is never submitted again: later worker passes only poll its receipt.
CREATE UNIQUE INDEX IF NOT EXISTS uq_webhook_deliveries_payment_confirmed
    ON webhook_deliveries (payment_id, event_type)
    WHERE event_type = 'payment.confirmed';
