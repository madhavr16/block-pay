param(
    [string]$ApiURL = "http://localhost:8095",
    [int]$TimeoutSeconds = 45
)

$ErrorActionPreference = "Stop"

function Invoke-BlockPayJson {
    param([string]$Method, [string]$Uri, [object]$Body, [hashtable]$Headers = @{})
    $params = @{ Method = $Method; Uri = $Uri }
    if ($Headers.Count -gt 0) { $params.Headers = $Headers }
    if ($null -ne $Body) {
        $params.ContentType = "application/json"
        $params.Body = $Body | ConvertTo-Json -Compress
    }
    Invoke-RestMethod @params
}

$merchant = Invoke-BlockPayJson -Method POST -Uri "$ApiURL/merchants" -Body @{
    name = "Smoke Test Merchant"
    webhook_url = "http://webhook-receiver:9000/webhooks/blockpay"
}
$payment = Invoke-BlockPayJson -Method POST -Uri "$ApiURL/payments" -Body @{
    merchant_id = $merchant.id
    amount_cents = 2500
    currency = "USD"
} -Headers @{ Authorization = "Bearer $($merchant.api_key)"; "Idempotency-Key" = "smoke-$([guid]::NewGuid().ToString('N'))" }

$deadline = (Get-Date).ToUniversalTime().AddSeconds($TimeoutSeconds)
do {
    Start-Sleep -Milliseconds 750
    $payment = Invoke-BlockPayJson -Method GET -Uri "$ApiURL/payments/$($payment.id)" -Body $null -Headers @{ Authorization = "Bearer $($merchant.api_key)" }
    if ($payment.status -eq "confirmed") { break }
} while ((Get-Date).ToUniversalTime() -lt $deadline)

if ($payment.status -ne "confirmed" -or [string]::IsNullOrWhiteSpace($payment.blockchain_tx_hash)) {
    throw "Payment $($payment.id) was not confirmed within $TimeoutSeconds seconds. Last status: $($payment.status)"
}

$deliveryCount = 0
do {
    $deliveryCount = docker compose exec -T postgres psql -U blockpay -d blockpay -tAc "SELECT count(*) FROM webhook_deliveries WHERE payment_id = '$($payment.id)' AND event_type IN ('payment.created', 'payment.confirmed') AND status = 'delivered';"
    if ([int]($deliveryCount.Trim()) -eq 2) { break }
    Start-Sleep -Milliseconds 750
} while ((Get-Date).ToUniversalTime() -lt $deadline)

if ([int]($deliveryCount.Trim()) -ne 2) {
    throw "Expected two delivered webhooks for payment $($payment.id) within $TimeoutSeconds seconds, got $deliveryCount"
}

Write-Host "Smoke test passed: payment $($payment.id) confirmed on-chain as $($payment.blockchain_tx_hash), with two delivered webhooks."
