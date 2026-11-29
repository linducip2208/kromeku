# Universal Scraper API smoke test (PowerShell).
# Requires the API running on $BaseUrl with the dev database migrated.
param([string]$BaseUrl = "http://localhost:8090")
$ErrorActionPreference = "Stop"
$script:failures = 0
function Step($name, [scriptblock]$fn) {
  try {
    & $fn
    Write-Host ("PASS  " + $name) -ForegroundColor Green
  } catch {
    $script:failures++
    Write-Host ("FAIL  " + $name + " :: " + $_.Exception.Message) -ForegroundColor Red
    if ($_.ErrorDetails.Message) { Write-Host ("      " + $_.ErrorDetails.Message) }
  }
}
function Api($method, $path, $body) {
  $headers = @{ "Content-Type" = "application/json" }
  if ($script:token) { $headers["Authorization"] = "Bearer $($script:token)" }
  $params = @{ Uri = "$BaseUrl/api/v1$path"; Method = $method; Headers = $headers; TimeoutSec = 20 }
  if ($null -ne $body) { $params["Body"] = ($body | ConvertTo-Json -Depth 12) }
  Invoke-RestMethod @params
}

$stamp = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$email = "smoke+$stamp@example.com"
$password = "SmokeTest123!"
$result = [ordered]@{}

Step "health" { $r = Invoke-RestMethod -Uri "$BaseUrl/healthz" -TimeoutSec 10; if ($r.status -ne "ok" -and $r.data.status -ne "ok") { throw "unhealthy" } }

Step "register tenant" {
  $r = Api POST "/auth/register" @{ organization_name = "Smoke Workspace $stamp"; name = "Smoke Owner"; email = $email; password = $password }
  if (-not $r.data.access_token) { throw "no access token" }
  $script:token = $r.data.access_token
  $script:tenantId = $r.data.tenant.id
  $result.tenant = $script:tenantId
  $result.credits = $r.data.entitlements.plan_id
}

Step "me" {
  $r = Api GET "/auth/me" $null
  if ($r.data.session.user.email -ne $email) { throw "wrong user" }
}

Step "plans" {
  $r = Api GET "/plans" $null
  if ($r.data.Count -lt 4) { throw "expected 4 public plans" }
}

Step "create source" {
  $r = Api POST "/sources" @{ name = "Smoke Fixture Store"; connector = "generic"; base_url = "https://fixture.example.com"; status = "active" }
  $script:sourceId = $r.data.id
}

Step "create custom source validation" {
  try { Api POST "/sources" @{ name = "Bad custom"; connector = "custom"; base_url = "https://bad.example.com" } | Out-Null; throw "should reject custom without selectors" } catch { }
}

$fixtureHtml = @'
<!doctype html><html><head>
<title>Fixture Product</title>
<meta property="og:title" content="Fixture Product">
<meta property="og:description" content="A fixture product used to test extraction pipelines.">
<meta property="og:image" content="https://fixture.example.com/img/main.jpg">
<script type="application/ld+json">
{"@context":"https://schema.org","@type":"Product","name":"Fixture Product","description":"A fixture product used to test extraction pipelines.","sku":"FIX-001","brand":{"@type":"Brand","name":"Fixture Brand"},"category":"Home > Kitchen","image":["https://fixture.example.com/img/main.jpg","https://fixture.example.com/img/side.jpg"],
"offers":{"@type":"Offer","price":"149000","priceCurrency":"IDR","availability":"https://schema.org/InStock","seller":{"@type":"Organization","name":"Fixture Seller"}},
"aggregateRating":{"@type":"AggregateRating","ratingValue":"4.7","reviewCount":"128"}}
</script></head><body><h1>Fixture Product</h1><span>Rp 149.000</span><div>4.7 / 5 dari 128 ulasan</div><div>500 terjual</div><footer>Fixture Seller</footer></body></html>
'@

Step "preview JSON-LD extraction" {
  $r = Api POST "/extractions/preview" @{ url = "https://fixture.example.com/product/fixture"; html = $fixtureHtml }
  if ($r.data.product.title -ne "Fixture Product") { throw "title mismatch: $($r.data.product.title)" }
  if ($r.data.product.price -ne 149000) { throw "price mismatch: $($r.data.product.price)" }
  if ($r.data.quality_score -lt 60) { throw "quality too low: $($r.data.quality_score)" }
  $script:fixtureProduct = $r.data.product
}

Step "ingest product" {
  $body = $script:fixtureProduct
  $body | Add-Member -Force -NotePropertyName source_id -NotePropertyValue $script:sourceId
  $r = Api POST "/products" $body
  $script:productId = $r.data.product.id
  if (-not $r.data.product.id) { throw "no product id" }
  if ($r.data.product.quality_score -lt 60) { throw "low quality" }
}

Step "ingest idempotent by URL" {
  $body = $script:fixtureProduct
  $r = Api POST "/products" $body
  if ($r.data.created -ne $false) { throw "duplicate created" }
  if ($r.data.product.id -ne $script:productId) { throw "different product id" }
}

Step "list products" {
  $r = Api GET "/products?q=Fixture&sort=created_at&order=desc" $null
  if ($r.data.Count -lt 1) { throw "no products" }
}

Step "product detail + images" {
  $r = Api GET "/products/$($script:productId)" $null
  if ($r.data.images.Count -lt 2) { throw "images missing" }
  if ($r.data.brand -ne "Fixture Brand") { throw "brand missing: $($r.data.brand)" }
}

Step "product history" {
  $r = Api GET "/products/$($script:productId)/history" $null
  if ($r.data.Count -lt 1) { throw "no history" }
}

Step "product update" {
  $r = Api PATCH "/products/$($script:productId)" @{ price = 139000 }
  if ($r.data.price -ne 139000) { throw "price not updated" }
}

Step "products stats" {
  $r = Api GET "/products/stats" $null
  if ($r.data.total -lt 1) { throw "stats wrong" }
}

Step "synchronous extraction from HTML" {
  $html2 = $fixtureHtml -replace "Fixture Product", "Fixture Product Two" -replace "FIX-001", "FIX-002" -replace "/product/fixture", "/product/fixture-2"
  $r = Api POST "/extractions" @{ url = "https://fixture.example.com/product/fixture-2"; html = $html2; source_id = $script:sourceId }
  if (-not $r.data.product.id) { throw "no product" }
}

Step "batch enqueue + job list" {
  $r = Api POST "/extractions/batch" @{ urls = @("https://fixture.example.com/a", "https://fixture.example.com/b"); source_id = $script:sourceId }
  $script:sessionId = $r.data.session.id
  if ($r.data.jobs.Count -ne 2) { throw "expected 2 jobs" }
  $j = Api GET "/extraction-jobs?status=queued" $null
  if ($j.data.Count -lt 0) { throw "job list broken" }
}

Step "block SSRF batch" {
  try { Api POST "/extractions/batch" @{ urls = @("http://169.254.169.254/latest/meta-data/") } | Out-Null; throw "SSRF block missing" } catch { }
}

Step "extension login" {
  $r = Invoke-RestMethod -Method Post -Uri "$BaseUrl/api/v1/extension/sessions" -ContentType "application/json" -Body (@{ email = $email; password = $password; device_label = "Smoke Chrome"; browser = "Chrome" } | ConvertTo-Json)
  if (-not $r.data.token) { throw "no extension token" }
  $script:extToken = $r.data.token
}

Step "extension me" {
  $r = Invoke-RestMethod -Uri "$BaseUrl/api/v1/extension/me" -Headers @{ Authorization = "Bearer $($script:extToken)" }
  if ($r.data.server_time -eq $null) { throw "no server time" }
  if ($r.data.connectors.Count -lt 5) { throw "connectors missing" }
}

Step "extension submit product" {
  $body = @{ title = "Extension Product"; url = "https://fixture.example.com/product/ext-1"; price = 99000; currency = "IDR"; connector = "generic"; extraction_method = "jsonld"; images = @(@{ url = "https://fixture.example.com/ext.jpg"; position = 0 }) }
  $r = Invoke-RestMethod -Method Post -Uri "$BaseUrl/api/v1/products" -Headers @{ Authorization = "Bearer $($script:extToken)"; "Idempotency-Key" = "smoke-ext-1" } -ContentType "application/json" -Body ($body | ConvertTo-Json -Depth 8)
  if (-not $r.data.product.id) { throw "extension ingest failed" }
}

Step "billing subscription" {
  $r = Api GET "/subscriptions" $null
  if (-not $r.data.entitlements.plan_id) { throw "no entitlements" }
}

Step "usage" {
  $r = Api GET "/usage" $null
  if (-not $r.data.usage.credits_balance) { throw "no credit balance" }
}

Step "invoice checkout (manual)" {
  $r = Api POST "/subscriptions/checkout" @{ plan_id = "business"; interval = "monthly"; provider = "manual" }
  if (-not $r.data.invoice.number) { throw "no invoice" }
  $script:invoiceNumber = $r.data.invoice.number
}

Step "commerce store" {
  $r = Api POST "/stores" @{ name = "Smoke Store"; platform = "offline"; currency = "IDR" }
  $script:storeId = $r.data.id
}

Step "inventory item + adjust" {
  $r = Api POST "/inventory" @{ store_id = $script:storeId; sku = "FIX-001"; name = "Fixture Product"; on_hand = 10; unit_cost = 50000; reorder_point = 3 }
  $script:invId = $r.data.id
  $r2 = Api POST "/inventory/$($script:invId)/adjust" @{ type = "in"; qty = 5; unit_cost = 52000; note = "restock" }
  if ($r2.data.on_hand -ne 15) { throw "inventory on_hand wrong: $($r2.data.on_hand)" }
}

Step "order creation deducts stock" {
  $r = Api POST "/orders" @{ store_id = $script:storeId; order_no = "SO-$stamp"; status = "paid"; items = @(@{ sku = "FIX-001"; title = "Fixture Product"; qty = 2; unit_price = 149000 }) }
  if ($r.data.total -ne 298000) { throw "order total wrong: $($r.data.total)" }
  $inv = Api GET "/inventory?q=FIX-001" $null
  if ($inv.data[0].on_hand -ne 13) { throw "stock not deducted: $($inv.data[0].on_hand)" }
}

Step "sale and P&L" {
  $r = Api POST "/sales" @{ store_id = $script:storeId; channel = "pos"; items = @(@{ sku = "FIX-001"; title = "Fixture Product"; qty = 1; unit_price = 149000 }) }
  if ($r.data.net -ne 149000) { throw "sale net wrong" }
  $pnl = Api GET "/finance/pnl" $null
  if ($pnl.data.revenue -lt 149000) { throw "pnl revenue wrong" }
}

Step "import JSON" {
  $content = (@(@{ title = "Imported A"; url = "https://fixture.example.com/import-a"; price = "Rp 25.000"; currency = "IDR"; images = "https://fixture.example.com/a.jpg" }, @{ title = "Imported B"; url = "https://fixture.example.com/import-b"; price = "30000"; stock = "4" }) | ConvertTo-Json -Depth 5)
  $r = Api POST "/imports" @{ format = "json"; file_name = "smoke.json"; content = $content }
  if (-not $r.data.job_id) { throw "no import job" }
  Start-Sleep -Milliseconds 1500
  $list = Api GET "/products?q=Imported" $null
  if ($list.data.Count -lt 2) { throw "import did not persist products" }
}

Step "export CSV" {
  $r = Api POST "/exports" @{ format = "csv"; filters = @{ q = "" } }
  $script:exportId = $r.data.export.id
  $ok = $false
  for ($i = 0; $i -lt 20; $i++) {
    Start-Sleep -Milliseconds 400
    $e = Api GET "/exports/$($script:exportId)" $null
    if ($e.data.status -eq "completed") { $ok = $true; break }
    if ($e.data.status -eq "failed") { throw "export failed: $($e.data.error)" }
  }
  if (-not $ok) { throw "export timed out" }
  $resp = Invoke-WebRequest -UseBasicParsing -Uri "$BaseUrl/api/v1/exports/$($script:exportId)/download" -Headers @{ Authorization = "Bearer $($script:token)" }
  if ($resp.Content.Length -lt 20) { throw "export file too small" }
}

Step "analytics overview" {
  $r = Api GET "/analytics/overview" $null
  if ($r.data.products -lt 1) { throw "analytics empty" }
}

Step "audit logs" {
  $r = Api GET "/audit-logs" $null
  if ($r.data.Count -lt 1) { throw "no audit entries" }
}

Step "platform admin" {
  $r = Invoke-RestMethod -Method Post -Uri "$BaseUrl/api/v1/auth/login" -ContentType "application/json" -Body (@{ email = "admin@platform.local"; password = "PlatformAdmin123!" } | ConvertTo-Json)
  $adminToken = $r.data.access_token
  $s = Invoke-RestMethod -Uri "$BaseUrl/api/v1/platform/stats" -Headers @{ Authorization = "Bearer $adminToken" }
  if ($s.data.tenants -lt 1) { throw "platform stats wrong" }
  $t = Invoke-RestMethod -Uri "$BaseUrl/api/v1/platform/tenants" -Headers @{ Authorization = "Bearer $adminToken" }
  if ($t.data.Count -lt 1) { throw "tenant list wrong" }
}

Step "tenant isolation" {
  $stamp2 = $stamp + 1
  $r = Invoke-RestMethod -Method Post -Uri "$BaseUrl/api/v1/auth/register" -ContentType "application/json" -Body (@{ organization_name = "Other Workspace $stamp2"; name = "Other"; email = "other+$stamp2@example.com"; password = $password } | ConvertTo-Json)
  $otherToken = $r.data.access_token
  try {
    Invoke-RestMethod -Uri "$BaseUrl/api/v1/products/$($script:productId)" -Headers @{ Authorization = "Bearer $otherToken" } | Out-Null
    throw "cross-tenant read succeeded"
  } catch {
    if ($_.Exception.Response.StatusCode.value__ -ne 404) { throw "expected 404, got $($_.Exception.Response.StatusCode.value__)" }
  }
}

Write-Host ""
Write-Host "Smoke test finished with $($script:failures) failure(s)."
if ($script:failures -gt 0) { exit 1 }

