# Generates the 440x280 Chrome Web Store promo tile.
Add-Type -AssemblyName System.Drawing

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$outDir = Join-Path $root "deploy\chrome-store"
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

$w = 440; $h = 280
$bmp = New-Object System.Drawing.Bitmap($w, $h)
$g = [System.Drawing.Graphics]::FromImage($bmp)
$g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
$g.TextRenderingHint = [System.Drawing.Text.TextRenderingHint]::AntiAliasGridFit

$rect = New-Object System.Drawing.Rectangle(0, 0, $w, $h)
$bg = New-Object System.Drawing.Drawing2D.LinearGradientBrush(
    $rect,
    [System.Drawing.ColorTranslator]::FromHtml("#111827"),
    [System.Drawing.ColorTranslator]::FromHtml("#1e1b4b"),
    35.0)
$g.FillRectangle($bg, $rect)

# Accent glow
$glow = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(45, 129, 140, 248))
$g.FillEllipse($glow, 300, -60, 220, 220)

# Icon
$icon = [System.Drawing.Image]::FromFile((Join-Path $root "extension\icons\icon128.png"))
$g.DrawImage($icon, 34, 34, 96, 96)

$white = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::White)
$muted = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(210, 226, 232, 240))
$accent = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(199, 210, 254))

$titleFont = New-Object System.Drawing.Font("Segoe UI Semibold", 26, [System.Drawing.FontStyle]::Bold, [System.Drawing.GraphicsUnit]::Pixel)
$tagFont = New-Object System.Drawing.Font("Segoe UI", 15, [System.Drawing.FontStyle]::Regular, [System.Drawing.GraphicsUnit]::Pixel)
$smallFont = New-Object System.Drawing.Font("Segoe UI", 12, [System.Drawing.FontStyle]::Regular, [System.Drawing.GraphicsUnit]::Pixel)

$g.DrawString("Universal Scraper", $titleFont, $white, 34, 152)
$g.DrawString("Extract  /  Normalize  /  Sell", $tagFont, $accent, 36, 188)
$g.DrawString("Public product data into one commerce workspace.", $smallFont, $muted, 36, 216)

$target = Join-Path $outDir "promo-440x280.png"
$bmp.Save($target, [System.Drawing.Imaging.ImageFormat]::Png)

$icon.Dispose(); $white.Dispose(); $muted.Dispose(); $accent.Dispose()
$titleFont.Dispose(); $tagFont.Dispose(); $smallFont.Dispose()
$bg.Dispose(); $glow.Dispose(); $g.Dispose(); $bmp.Dispose()
Write-Host "wrote $target"
