# Generates the extension PNG icon set and the dashboard favicon source.
# Pure System.Drawing so it works on a stock Windows host without extra tools.
Add-Type -AssemblyName System.Drawing

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$outDir = Join-Path $root "extension\icons"
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

function New-Icon([int]$size) {
    $bmp = New-Object System.Drawing.Bitmap($size, $size, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
    $g.Clear([System.Drawing.Color]::Transparent)

    $radius = [Math]::Max(2.0, $size * 0.235)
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
        [System.Drawing.ColorTranslator]::FromHtml("#1f2937"),
        [System.Drawing.ColorTranslator]::FromHtml("#0b1220"),
        45.0)
    $g.FillPath($brush, $path)

    $white = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::White)
    $tray = New-Object System.Drawing.Pen([System.Drawing.Color]::White, [Math]::Max(1.4, $size * 0.062))
    $tray.StartCap = [System.Drawing.Drawing2D.LineCap]::Round
    $tray.EndCap = [System.Drawing.Drawing2D.LineCap]::Round

    # Tray: open-top box that receives the extracted item.
    $left = $size * 0.235
    $right = $size * 0.765
    $top = $size * 0.60
    $bottom = $size * 0.795
    $g.DrawLine($tray, $left, $top, $left, $bottom)
    $g.DrawLine($tray, $left, $bottom, $right, $bottom)
    $g.DrawLine($tray, $right, $bottom, $right, $top)

    # Arrow: shaft plus solid head pointing into the tray.
    $shaftW = [Math]::Max(1.6, $size * 0.072)
    $g.FillRectangle($white, $size * 0.5 - $shaftW / 2, $size * 0.20, $shaftW, $size * 0.27)
    $head = New-Object System.Drawing.Drawing2D.GraphicsPath
    $head.AddPolygon(@(
        (New-Object System.Drawing.PointF(($size * 0.5), ($size * 0.585))),
        (New-Object System.Drawing.PointF(($size * 0.335), ($size * 0.395))),
        (New-Object System.Drawing.PointF(($size * 0.665), ($size * 0.395)))
    ))
    $g.FillPath($white, $head)

    $target = Join-Path $outDir ("icon{0}.png" -f $size)
    $bmp.Save($target, [System.Drawing.Imaging.ImageFormat]::Png)

    $head.Dispose(); $white.Dispose(); $tray.Dispose(); $brush.Dispose(); $path.Dispose()
    $g.Dispose(); $bmp.Dispose()
    Write-Host ("wrote {0} ({1}x{1})" -f $target, $size)
}

foreach ($s in 16, 32, 48, 128) { New-Icon $s }

# favicon.ico is a single-image ICO that embeds the 32px PNG payload, which all
# current browsers accept. It removes the default /favicon.ico 404 probe.
function Write-Ico([string]$pngPath, [string]$icoPath, [int]$size) {
    $png = [System.IO.File]::ReadAllBytes($pngPath)
    $stream = New-Object System.IO.MemoryStream
    $writer = New-Object System.IO.BinaryWriter($stream)
    $writer.Write([UInt16]0)          # reserved
    $writer.Write([UInt16]1)          # type: icon
    $writer.Write([UInt16]1)          # image count
    $writer.Write([byte]$size)        # width
    $writer.Write([byte]$size)        # height
    $writer.Write([byte]0)            # palette
    $writer.Write([byte]0)            # reserved
    $writer.Write([UInt16]1)          # planes
    $writer.Write([UInt16]32)         # bits per pixel
    $writer.Write([UInt32]$png.Length)
    $writer.Write([UInt32]22)         # offset: 6 + 16
    $writer.Write($png)
    $writer.Flush()
    [System.IO.File]::WriteAllBytes($icoPath, $stream.ToArray())
    $writer.Dispose(); $stream.Dispose()
    Write-Host ("wrote {0} (ICO with {1}px PNG payload)" -f $icoPath, $size)
}

$webPublic = Join-Path $root "web\public"
New-Item -ItemType Directory -Force -Path $webPublic | Out-Null
Write-Ico (Join-Path $outDir "icon32.png") (Join-Path $webPublic "favicon.ico") 32
