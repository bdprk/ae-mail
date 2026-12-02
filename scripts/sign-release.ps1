# Signs the AE Mail executable and NSIS installer with a code-signing
# certificate from the current user's certificate store.
#
#   .\scripts\sign-release.ps1 -Thumbprint <cert-thumbprint> [-Version 1.0.1]
#
# The certificate must have the Code Signing EKU and its private key. After
# signing, verify with:
#   Get-AuthenticodeSignature .\build\windows-amd64\ae-mail-setup-1.0.1-amd64.exe
# A certificate from a publicly trusted CA is required for SmartScreen
# reputation; a self-signed certificate only proves the signing pipeline.

param(
    [Parameter(Mandatory = $true)]
    [string]$Thumbprint,
    [string]$Version = "1.0.1",
    [string]$TimestampUrl = "http://timestamp.digicert.com"
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$out = Join-Path $root "build\windows-amd64"
$exe = Join-Path $out "AE Mail.exe"
$setup = Join-Path $out "ae-mail-setup-$Version-amd64.exe"

foreach ($f in @($exe, $setup)) {
    if (-not (Test-Path -LiteralPath $f)) {
        throw "missing $f; run 'go tool mygo build' first"
    }
}

$signtool = Get-ChildItem "C:\Program Files (x86)\Windows Kits\10\bin" -Recurse -Filter signtool.exe -ErrorAction SilentlyContinue |
    Where-Object { $_.FullName -match '\\x64\\signtool\.exe$' } |
    Sort-Object FullName -Descending |
    Select-Object -First 1 -ExpandProperty FullName
if (-not $signtool) {
    throw "signtool.exe not found; install the Windows SDK signing tools"
}

$cert = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert |
    Where-Object { $_.Thumbprint -eq $Thumbprint } |
    Select-Object -First 1
if (-not $cert) {
    throw "no code-signing certificate with thumbprint $Thumbprint in Cert:\CurrentUser\My"
}

foreach ($f in @($exe, $setup)) {
    & $signtool sign /sha1 $Thumbprint /fd SHA256 /tr $TimestampUrl /td SHA256 $f
    if ($LASTEXITCODE -ne 0) {
        throw "signtool failed for $f (exit $LASTEXITCODE)"
    }
    & $signtool verify /pa /v $f
    if ($LASTEXITCODE -ne 0) {
        throw "signature verification failed for $f (exit $LASTEXITCODE)"
    }
}

$hash = (Get-FileHash -LiteralPath $setup -Algorithm SHA256).Hash
"$hash  $(Split-Path -Leaf $setup)" |
    Set-Content -LiteralPath "$setup.sha256" -Encoding ascii
Write-Output "Signed $setup"
Write-Output "SHA256 $hash"
