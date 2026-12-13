# Radex Paie & RH — import du certificat de signature Radex (CN=Radex).
# Usage : clic droit > « Exécuter avec PowerShell », ou :
#   powershell -ExecutionPolicy Bypass -File Installer-certificat-Radex.ps1 [-PourMSIX]
# Sans option : approuve les signatures Radex pour votre compte (sans droits
# administrateur) — les programmes signés Radex s'affichent « Radex » vérifié.
# -PourMSIX : en plus, autorise l'installation du paquet MSIX sur ce PC
# (magasin « Personnes autorisées » de l'ordinateur, demande les droits administrateur).
param([switch]$PourMSIX)
$ErrorActionPreference = 'Stop'
$expected = 'CN=Radex, O=Radex, E=karim@radex.ma, C=MA'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$cer = Join-Path $here 'RadexPaieRH.cer'
if (-not (Test-Path $cer)) {
  $cer = Join-Path $env:TEMP 'RadexPaieRH.cer'
  Write-Host 'Téléchargement du certificat depuis paie-dl.radex.ma…'
  Invoke-WebRequest -UseBasicParsing 'https://paie-dl.radex.ma/latest/RadexPaieRH.cer' -OutFile $cer
}
$cert = [System.Security.Cryptography.X509Certificates.X509Certificate2]::new($cer)
if ($cert.Subject -ne $expected) { throw "Certificat inattendu : $($cert.Subject)" }
Write-Host "Certificat : $($cert.Subject)"
Write-Host "Empreinte SHA-1 : $($cert.Thumbprint) — comparez-la avec celle publiée sur https://paie.radex.ma/telecharger/"

if ($PourMSIX) {
  $isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
  if (-not $isAdmin) {
    Write-Host 'Droits administrateur nécessaires pour le MSIX : confirmation Windows…'
    Start-Process powershell.exe -Verb RunAs -Wait -ArgumentList '-NoProfile','-ExecutionPolicy','Bypass','-File',"`"$($MyInvocation.MyCommand.Path)`"",'-PourMSIX'
    return
  }
  Import-Certificate -FilePath $cer -CertStoreLocation Cert:\LocalMachine\TrustedPeople | Out-Null
  Write-Host 'OK : le paquet MSIX Radex peut être installé sur ce PC.'
}
Import-Certificate -FilePath $cer -CertStoreLocation Cert:\CurrentUser\TrustedPublisher | Out-Null
Import-Certificate -FilePath $cer -CertStoreLocation Cert:\CurrentUser\Root | Out-Null   # Windows demande une confirmation
Write-Host 'OK : les signatures Radex sont approuvées pour votre compte.'
