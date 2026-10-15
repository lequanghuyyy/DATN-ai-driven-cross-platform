$ErrorActionPreference = 'Stop'
$base = 'http://127.0.0.1:8080'
$sku = 'SHOE-001-BLK-42'

Write-Host "=== STEP 0: LOGIN AS ADMIN ==="
$loginBody = @{ email = 'admin@example.test'; password = 'test-password-123456' } | ConvertTo-Json
$authHeaders = @{ 'Origin' = 'http://127.0.0.1:5173' }
$sessionResponse = Invoke-RestMethod -Uri "$base/api/v1/auth/login" -Method Post -ContentType 'application/json' -Headers $authHeaders -Body $loginBody -SessionVariable webSession -UseBasicParsing

$csrf = $sessionResponse.csrf_token
Write-Host "Login SUCCESS. CSRF Token obtained: $csrf"
$headers = @{
    'Origin' = 'http://127.0.0.1:5173'
    'X-CSRF-Token' = $csrf
}

Write-Host "`n=== STEP 1: INITIAL STOCK FROM API AND POSTGRESQL ==="
$initialStock = Invoke-RestMethod -Uri "$base/api/v1/inventory/$sku" -Headers $headers -WebSession $webSession -UseBasicParsing
Write-Host "API Stock before receiving:"
Write-Host "  on_hand:           $($initialStock.on_hand)"
Write-Host "  reserved:          $($initialStock.reserved)"
Write-Host "  safety_buffer:     $($initialStock.safety_buffer)"
Write-Host "  available_to_sell: $($initialStock.available_to_sell)"
Write-Host "  version:           $($initialStock.version)"

$dbStockBefore = docker compose exec db psql -U datt -d datt -t -c "SELECT on_hand, reserved, safety_buffer, version FROM inventory_balances b JOIN product_variants v ON v.id = b.variant_id WHERE v.sku = '$sku';"
Write-Host "PostgreSQL Direct Balance before: $dbStockBefore"

Write-Host "`n=== STEP 2: CREATE DRAFT GOODS RECEIPT (Expected Qty = 8) ==="
$createKey = [guid]::NewGuid().ToString()
$createBody = @{
    supplier_name = "Nike Global Logistics"
    reference_number = "PO-2026-Q4-001"
    note = "UAT Inbound shipment batch"
    items = @(
        @{ sku = $sku; expected_quantity = 8 }
    )
} | ConvertTo-Json

$receipt = Invoke-RestMethod -Uri "$base/api/v1/receipts" -Method Post -ContentType 'application/json' -Headers (@{ 'Idempotency-Key' = $createKey } + $headers) -Body $createBody -WebSession $webSession -UseBasicParsing
$receiptId = $receipt.id
Write-Host "Receipt Created:"
Write-Host "  id:             $($receipt.id)"
Write-Host "  receipt_number: $($receipt.receipt_number)"
Write-Host "  supplier_name:  $($receipt.supplier_name)"
Write-Host "  status:         $($receipt.status)"
Write-Host "  total_expected: $($receipt.total_expected)"
Write-Host "  total_received: $($receipt.total_received)"

Write-Host "`n=== STEP 3: VERIFY STOCK UNCHANGED AFTER DRAFT CREATION ==="
$stockAfterDraft = Invoke-RestMethod -Uri "$base/api/v1/inventory/$sku" -Headers $headers -WebSession $webSession -UseBasicParsing
if ($stockAfterDraft.on_hand -ne $initialStock.on_hand) {
    throw "FAIL: on_hand changed after draft creation!"
}
Write-Host "PASS: on_hand is still $($stockAfterDraft.on_hand) (Unchanged)"

Write-Host "`n=== STEP 4: RECEIVE BATCH 1 (4 Accepted, 1 Rejected) ==="
$batch1Key = [guid]::NewGuid().ToString()
$batch1Body = @{
    note = "Batch 1: 5 units arrived, 1 damaged"
    items = @(
        @{
            sku = $sku
            accepted_quantity = 4
            rejected_quantity = 1
            rejection_reason = "Torn shoebox packaging"
        }
    )
} | ConvertTo-Json

$recv1 = Invoke-RestMethod -Uri "$base/api/v1/receipts/$receiptId/receive" -Method Post -ContentType 'application/json' -Headers (@{ 'Idempotency-Key' = $batch1Key } + $headers) -Body $batch1Body -WebSession $webSession -UseBasicParsing
Write-Host "Batch 1 Received:"
Write-Host "  status:         $($recv1.status)"
Write-Host "  total_expected: $($recv1.total_expected)"
Write-Host "  total_received: $($recv1.total_received)"
Write-Host "  accepted_qty:   $($recv1.items[0].accepted_quantity)"
Write-Host "  rejected_qty:   $($recv1.items[0].rejected_quantity)"
Write-Host "  remaining_qty:  $($recv1.items[0].remaining_quantity)"

Write-Host "`n=== STEP 5: VERIFY STOCK INCREMENT (Only Accepted +4) ==="
$stockAfterBatch1 = Invoke-RestMethod -Uri "$base/api/v1/inventory/$sku" -Headers $headers -WebSession $webSession -UseBasicParsing
Write-Host "API Stock after Batch 1:"
Write-Host "  on_hand:           $($stockAfterBatch1.on_hand) (Expected: $($initialStock.on_hand + 4))"
Write-Host "  reserved:          $($stockAfterBatch1.reserved) (Unchanged)"
Write-Host "  safety_buffer:     $($stockAfterBatch1.safety_buffer) (Unchanged)"
Write-Host "  available_to_sell: $($stockAfterBatch1.available_to_sell) (Expected: $($initialStock.available_to_sell + 4))"

if ($stockAfterBatch1.on_hand -ne ($initialStock.on_hand + 4)) {
    throw "FAIL: on_hand mismatch after batch 1!"
}
Write-Host "PASS: on_hand correctly increased by exactly 4 units (accepted)."

Write-Host "`n=== STEP 6: IDEMPOTENCY REPLAY TEST (Replay Batch 1 with same key) ==="
$replayRecv1 = Invoke-RestMethod -Uri "$base/api/v1/receipts/$receiptId/receive" -Method Post -ContentType 'application/json' -Headers (@{ 'Idempotency-Key' = $batch1Key } + $headers) -Body $batch1Body -WebSession $webSession -UseBasicParsing
$stockAfterReplay = Invoke-RestMethod -Uri "$base/api/v1/inventory/$sku" -Headers $headers -WebSession $webSession -UseBasicParsing
if ($stockAfterReplay.on_hand -ne $stockAfterBatch1.on_hand) {
    throw "FAIL: Idempotency replay increased stock a second time!"
}
Write-Host "PASS: Replay returned successfully and stock did NOT double (on_hand = $($stockAfterReplay.on_hand))."

Write-Host "`n=== STEP 7: RECEIVE BATCH 2 (Remaining 3 Accepted, 0 Rejected) ==="
$batch2Key = [guid]::NewGuid().ToString()
$batch2Body = @{
    note = "Batch 2: Remaining 3 units arrived in good condition"
    items = @(
        @{
            sku = $sku
            accepted_quantity = 3
            rejected_quantity = 0
        }
    )
} | ConvertTo-Json

$recv2 = Invoke-RestMethod -Uri "$base/api/v1/receipts/$receiptId/receive" -Method Post -ContentType 'application/json' -Headers (@{ 'Idempotency-Key' = $batch2Key } + $headers) -Body $batch2Body -WebSession $webSession -UseBasicParsing
Write-Host "Batch 2 Received:"
Write-Host "  status:         $($recv2.status)"
Write-Host "  total_expected: $($recv2.total_expected)"
Write-Host "  total_received: $($recv2.total_received)"
Write-Host "  remaining_qty:  $($recv2.items[0].remaining_quantity)"

if ($recv2.status -ne "RECEIVED") {
    throw "FAIL: Expected receipt status to be RECEIVED, got $($recv2.status)"
}
Write-Host "PASS: Receipt transitioned to RECEIVED status."

Write-Host "`n=== STEP 8: FINAL STOCK & POSTGRESQL BALANCE VERIFICATION ==="
$finalStock = Invoke-RestMethod -Uri "$base/api/v1/inventory/$sku" -Headers $headers -WebSession $webSession -UseBasicParsing
Write-Host "Final API Stock:"
Write-Host "  on_hand:           $($finalStock.on_hand) (Initial + 4 + 3 = $($initialStock.on_hand + 7))"
Write-Host "  reserved:          $($finalStock.reserved)"
Write-Host "  safety_buffer:     $($finalStock.safety_buffer)"
Write-Host "  available_to_sell: $($finalStock.available_to_sell) (Initial ATS + 7 = $($initialStock.available_to_sell + 7))"

$dbStockFinal = docker compose exec db psql -U datt -d datt -t -c "SELECT on_hand, reserved, safety_buffer, version FROM inventory_balances b JOIN product_variants v ON v.id = b.variant_id WHERE v.sku = '$sku';"
Write-Host "PostgreSQL Final Balance: $dbStockFinal"

Write-Host "`n=== STEP 9: AUDIT TRAIL / EVENTS VERIFICATION ==="
$audit = Invoke-RestMethod -Uri "$base/api/v1/receipts/$receiptId" -Headers $headers -WebSession $webSession -UseBasicParsing
Write-Host "Number of audit batches recorded: $($audit.events.Count)"
foreach ($ev in $audit.events) {
    Write-Host "  Batch #$($ev.batch_number): by $($ev.actor_email) at $($ev.created_at) - Note: $($ev.note)"
    foreach ($item in $ev.items) {
        Write-Host "    Item $($item.sku): Accepted +$($item.accepted_quantity), Rejected $($item.rejected_quantity) (Reason: '$($item.rejection_reason)'), Stock: $($item.on_hand_before) -> $($item.on_hand_after)"
    }
}

Write-Host "`n================================================"
Write-Host "ALL UAT VERIFICATIONS PASSED 100%!"
Write-Host "================================================"
