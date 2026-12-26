param(
    [Parameter(Mandatory = $true)]
    [string]$Path,
    [switch]$VerifyOnly
)

$ErrorActionPreference = 'Stop'

# Azure Trusted Signing (public certificate, see release.yml). The account
# comes from `azure/login` (OIDC); no key ever reaches the runner.
if ($env:PAIEMAROC_TRUSTED_SIGNING -eq 'true') {
    # Newest SDK signtool by version (/dlib needs 10.0.22621.755 or later);
    # the legacy bin\x64 copy is never picked.
    $signTool = Get-ChildItem 'C:\Program Files (x86)\Windows Kits\10\bin' -Filter signtool.exe -Recurse |
        Where-Object { $_.Directory.Name -eq 'x64' -and $_.Directory.Parent.Name -match '^10\.' } |
        Sort-Object { [version]$_.Directory.Parent.Name } | Select-Object -Last 1
    if (-not $signTool) { throw 'signtool.exe est introuvable sur le runner Windows.' }
    if (-not $VerifyOnly) {
        # Network signing (Azure + timestamp): up to 5 attempts.
        $signed = $false
        for ($attempt = 1; $attempt -le 5 -and -not $signed; $attempt++) {
            & $signTool.FullName sign /v /fd SHA256 /tr 'http://timestamp.acs.microsoft.com' /td SHA256 `
                /dlib $env:PAIEMAROC_DLIB /dmdf $env:PAIEMAROC_DMDF $Path
            if ($LASTEXITCODE -eq 0) { $signed = $true } else { Start-Sleep -Seconds (5 * $attempt) }
        }
        if (-not $signed) { throw "Échec de la signature Azure Trusted Signing de $Path" }
    }
    & $signTool.FullName verify /pa /v $Path
    if ($LASTEXITCODE -ne 0) { throw "Échec de la vérification Authenticode de $Path" }
    Write-Host "Signature publique vérifiée : $Path"
    $global:LASTEXITCODE = 0
    return
}

if (-not $env:PAIEMAROC_CERTIFICATE_PATH -or -not $env:WINDOWS_CERTIFICATE_PASSWORD) {
    throw 'Les variables de signature Authenticode sont absentes.'
}

$signTool = Get-ChildItem 'C:\Program Files (x86)\Windows Kits\10\bin' `
    -Filter signtool.exe -Recurse |
    Where-Object FullName -Match '\\x64\\' |
    Sort-Object FullName |
    Select-Object -Last 1

if (-not $signTool) {
    throw 'signtool.exe est introuvable sur le runner Windows.'
}

if (-not $VerifyOnly) {
    $arguments = @(
        'sign',
        '/fd', 'SHA256',
        '/f', $env:PAIEMAROC_CERTIFICATE_PATH,
        '/p', $env:WINDOWS_CERTIFICATE_PASSWORD
    )
    if ($env:PAIEMAROC_SELF_SIGNED -ne 'true') {
        $arguments += @('/td', 'SHA256', '/tr', 'https://timestamp.digicert.com')
    }
    $arguments += $Path
    & $signTool.FullName @arguments

    if ($LASTEXITCODE -ne 0) {
        throw "Échec de la signature Authenticode de $Path"
    }
}

if ($env:PAIEMAROC_SELF_SIGNED -eq 'true') {
    if (-not $VerifyOnly) {
        Write-Host "Signature auto-signée créée : $Path"
        return
    }

    $verification = @(& $signTool.FullName verify /pa /all /v $Path 2>&1)
    $verifyExitCode = $LASTEXITCODE
    $verifyText = $verification -join "`n"
    $verification | ForEach-Object { Write-Host $_ }
    $normalizedText = $verifyText -replace '\s', ''
    if ($normalizedText -notmatch [regex]::Escape($env:PAIEMAROC_SELF_SIGNED_THUMBPRINT)) {
        throw "L'empreinte Authenticode de $Path ne correspond pas au certificat provisoire attendu."
    }
    if ($verifyExitCode -ne 0 -and
        $normalizedText -notmatch 'rootcertificate.*nottrusted') {
        throw "Échec de la vérification Authenticode de $Path"
    }
    Write-Host "Signature auto-signée et empreinte vérifiées : $Path"
    $global:LASTEXITCODE = 0
    return
}

& $signTool.FullName verify /pa /all /v $Path
if ($LASTEXITCODE -ne 0) {
    throw "Échec de la vérification Authenticode de $Path"
}
