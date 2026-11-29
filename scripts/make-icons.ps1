# Generates the extension PNG icon set, the PWA icons and the favicon ICO.
# Pure System.Drawing so it works on a stock Windows host without extra tools.
Add-Type -AssemblyName System.Drawing

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$extDir = Join-Path $root "extension\icons"
$webIcons = Join-Path $root "web\public\icons"
$webPublic = Join-Path $root "web\public"
New-Item -ItemType Directory -Force -Path $extDir | Out-Null
New-Item -ItemType Directory -Force -Path $webIcons | Out-Null

function New-Icon([int]$size, [string]$target) {
    $bmp = New-Object System.Drawing.Bitmap($size, $size, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
    $g.Clear([System.Drawing.Color]::Transparent)

    $radius = [Math]::Max(2.0, $size * 0.275)
    $path = New-Object System.Drawing.Drawing2D.GraphicsPath
    $d = $radius * 2
    $path.AddArc(0, 0, $d, $d, 180, 90)
    $path.AddArc($size - $d, 0, $d, $d, 270, 90)
    $path.AddArc($size - $d, $size - $d, $d, $d, 0, 90)
    $path.AddArc(0, $size - $d, $d, $d, 90, 90)
    $path.CloseFigure()

    $rect = New-Object System.Drawing.Rectangle(0, 0, $size, $size)
    $brush = New-Object System.Drawing.Drawing2D.LinearGradientBrush(
        $rect,
        [System.Drawing.ColorTranslator]::FromHtml("#4f46e5"),
        [System.Drawing.ColorTranslator]::FromHtml("#06b6d4"),
        45.0)
    $g.FillPath($brush, $path)

    # Geometric K, matching web/src/components/Logo.tsx.
    $pen = New-Object System.Drawing.Pen([System.Drawing.Color]::White, [Math]::Max(1.5, $size * 0.0925))
    $pen.StartCap = [System.Drawing.Drawing2D.LineCap]::Round
    $pen.EndCap = [System.Drawing.Drawing2D.LineCap]::Round
    $pen.LineJoin = [System.Drawing.Drawing2D.LineJoin]::Round
    $g.DrawLine($pen, $size * 0.34, $size * 0.27, $size * 0.34, $size * 0.73)
    $g.DrawLine($pen, $size * 0.69, $size * 0.27, $size * 0.42, $size * 0.50)
    $g.DrawLine($pen, $size * 0.42, $size * 0.50, $size * 0.69, $size * 0.73)

    $dot = New-Object System.Drawing.SolidBrush([System.Drawing.ColorTranslator]::FromHtml("#a5f3fc"))
    $r = [Math]::Max(0.9, $size * 0.048)
    $g.FillEllipse($dot, $size * 0.755 - $r, $size * 0.245 - $r, $r * 2, $r * 2)

    $bmp.Save($target, [System.Drawing.Imaging.ImageFormat]::Png)

    $dot.Dispose(); $pen.Dispose(); $brush.Dispose(); $path.Dispose()
    $g.Dispose(); $bmp.Dispose()
    Write-Host ("wrote {0} ({1}x{1})" -f $target, $size)
}

foreach ($s in 16, 32, 48, 128) {
    New-Icon $s (Join-Path $extDir ("icon{0}.png" -f $s))
}
foreach ($s in 192, 512) {
    New-Icon $s (Join-Path $webIcons ("icon-{0}.png" -f $s))
}

# favicon.ico is a single-image ICO that embeds a 32px PNG payload.
function Write-Ico([string]$pngPath, [string]$icoPath, [int]$size) {
    $png = [System.IO.File]::ReadAllBytes($pngPath)
    $stream = New-Object System.IO.MemoryStream
    $writer = New-Object System.IO.BinaryWriter($stream)
    $writer.Write([UInt16]0)
    $writer.Write([UInt16]1)
    $writer.Write([UInt16]1)
    $writer.Write([byte]$size)
    $writer.Write([byte]$size)
    $writer.Write([byte]0)
    $writer.Write([byte]0)
    $writer.Write([UInt16]1)
    $writer.Write([UInt16]32)
    $writer.Write([UInt32]$png.Length)
    $writer.Write([UInt32]22)
    $writer.Write($png)
    $writer.Flush()
    [System.IO.File]::WriteAllBytes($icoPath, $stream.ToArray())
    $writer.Dispose(); $stream.Dispose()
    Write-Host ("wrote {0} (ICO with {1}px PNG payload)" -f $icoPath, $size)
}

Write-Ico (Join-Path $extDir "icon32.png") (Join-Path $webPublic "favicon.ico") 32
