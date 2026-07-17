#requires -Version 5.1
<#
.SYNOPSIS
    Baut rsi-fleet-exporter.exe und signiert sie optional (Windows Code Signing).

.DESCRIPTION
    Ohne Parameter: reiner Build.
    Mit -Sign:      Build + Authenticode-Signatur (SHA-256) inkl. RFC-3161-Zeitstempel,
                    danach automatische Verifikation.

    Das Zertifikat wird nicht mitgeliefert. Es wird aus dem Windows-Zertifikatspeicher
    (Cert:\CurrentUser\My) geladen. Der private Schlüssel verlässt den Rechner nie.

.PARAMETER Output
    Name/Pfad der Ziel-.exe. Standard: rsi-fleet-exporter.exe

.PARAMETER Sign
    Signiert die .exe nach dem Build.

.PARAMETER Thumbprint
    Fingerabdruck des Code-Signing-Zertifikats. Leer = automatisch das erste
    Code-Signing-Zertifikat mit privatem Schlüssel im Store verwenden.

.PARAMETER TimestampUrl
    RFC-3161-Zeitstempelserver. Standard passt zu Certum-Zertifikaten.
    (DigiCert: http://timestamp.digicert.com, Sectigo: http://timestamp.sectigo.com)

.EXAMPLE
    .\build.ps1
    Nur bauen.

.EXAMPLE
    .\build.ps1 -Sign
    Bauen und signieren (Zertifikat wird automatisch gewählt).

.EXAMPLE
    .\build.ps1 -Sign -Thumbprint 9738D348735DCEFE13BAEEB1477B05315FC58767
    Bauen und mit einem bestimmten Zertifikat signieren.
#>
[CmdletBinding()]
param(
    [string]$Output       = 'rsi-fleet-exporter.exe',
    [switch]$Sign,
    [string]$Thumbprint   = '',
    [string]$TimestampUrl = 'http://time.certum.pl',
    [string]$Description   = 'RSI Fleet Exporter'
)

$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath $PSScriptRoot

# --- 1. Build ---------------------------------------------------------------
Write-Host "→ Baue $Output ..." -ForegroundColor Cyan
# -s -w entfernt Debug-/Symboltabellen → kleinere Binary.
# Bewusst KEIN -H windowsgui: das Tool hat auch einen CLI-/Headless-Modus, der
# Konsolenausgabe braucht (Cookie-Hilfe, Fortschritt). windowsgui würde die unterdrücken.
$env:CGO_ENABLED = '0'
& go build -ldflags '-s -w' -o $Output .
if ($LASTEXITCODE -ne 0) { throw "go build fehlgeschlagen (Exit $LASTEXITCODE)" }
Write-Host "✔ Build fertig: $Output" -ForegroundColor Green

if (-not $Sign) {
    Write-Host "  (nicht signiert — mit -Sign signieren)" -ForegroundColor DarkGray
    return
}

# --- 2. signtool.exe finden -------------------------------------------------
# Neueste Version aus dem Windows-SDK wählen.
$signtool = Get-ChildItem -Path "${env:ProgramFiles(x86)}\Windows Kits\10\bin\*\x64\signtool.exe" -ErrorAction SilentlyContinue |
    Sort-Object { [version]($_.Directory.Parent.Name) } -Descending |
    Select-Object -First 1 -ExpandProperty FullName
if (-not $signtool) {
    throw "signtool.exe nicht gefunden. Windows SDK installieren (winget install Microsoft.WindowsSDK)."
}

# --- 3. Zertifikat bestimmen ------------------------------------------------
if (-not $Thumbprint) {
    $cert = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert |
        Where-Object { $_.HasPrivateKey -and $_.NotAfter -gt (Get-Date) } |
        Sort-Object NotAfter -Descending |
        Select-Object -First 1
    if (-not $cert) {
        throw "Kein gültiges Code-Signing-Zertifikat mit privatem Schlüssel in Cert:\CurrentUser\My gefunden."
    }
    $Thumbprint = $cert.Thumbprint
    Write-Host "→ Zertifikat automatisch gewählt: $($cert.Subject)" -ForegroundColor Cyan
}

# --- 4. Signieren -----------------------------------------------------------
Write-Host "→ Signiere mit Zertifikat $Thumbprint ..." -ForegroundColor Cyan
& $signtool sign `
    /sha1 $Thumbprint `
    /fd SHA256 `
    /tr $TimestampUrl `
    /td SHA256 `
    /d $Description `
    $Output
if ($LASTEXITCODE -ne 0) {
    Write-Host ""
    Write-Host "Signieren fehlgeschlagen." -ForegroundColor Red
    Write-Host "Bei Cloud-Zertifikaten (z. B. Certum SimplySign) muss der Schlüssel geladen sein:" -ForegroundColor Yellow
    Write-Host "  1. SimplySign Desktop öffnen und einloggen (Account + OTP aus der Handy-App)" -ForegroundColor Yellow
    Write-Host "  2. Das virtuelle Token/die Karte wird gemountet (Schlüssel-Container erscheint)" -ForegroundColor Yellow
    Write-Host "  3. build.ps1 -Sign erneut ausführen" -ForegroundColor Yellow
    throw "Signieren fehlgeschlagen (Exit $LASTEXITCODE)"
}

# --- 5. Verifizieren --------------------------------------------------------
Write-Host "→ Verifiziere Signatur ..." -ForegroundColor Cyan
& $signtool verify /pa /v $Output
if ($LASTEXITCODE -ne 0) { throw "Verifikation fehlgeschlagen (Exit $LASTEXITCODE)" }

Write-Host "✔ $Output ist signiert und verifiziert." -ForegroundColor Green
