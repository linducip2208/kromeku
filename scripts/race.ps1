# Runs the Go race detector on Windows with an installed C compiler.
# Usage: .\scripts\race.ps1 [-Pattern ./internal/...]
param([string]$Pattern = "./internal/...")

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$gcc = Get-Command gcc -ErrorAction SilentlyContinue

if (-not $gcc) {
    $candidates = @(
        "D:\tools\w64devkit\bin",
        "$env:LOCALAPPDATA\w64devkit\bin",
        "C:\msys64\mingw64\bin"
    )
    foreach ($dir in $candidates) {
        if (Test-Path (Join-Path $dir "gcc.exe")) {
            $env:Path = "$dir;$env:Path"
            $gcc = Get-Command gcc
            break
        }
    }
}

if (-not $gcc) {
    throw "No C compiler found. Install w64devkit or add gcc to PATH."
}

$env:CGO_ENABLED = "1"
Push-Location (Join-Path $root "backend")
try {
    Write-Host "Using $($gcc.Source)"
    go test -race $Pattern -count=1
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}
finally {
    Pop-Location
}
