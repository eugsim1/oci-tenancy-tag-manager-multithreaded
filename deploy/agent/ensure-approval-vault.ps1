<#
.SYNOPSIS
Idempotently provisions the OCI Vault secret used by privileged ocitag-api.

.DESCRIPTION
The script first finds an ACTIVE Vault, master encryption key, and secret by
their exact display names. It creates only resources that are missing. Repeated
runs return the existing secret OCID and never replace its value.

Requires OCI CLI authentication with permission to inspect/create Vaults, keys,
and secrets in the selected compartment. Run only for the optional privileged
agent deployment; read-only agent mode does not use this script.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory)] [string] $CompartmentId,
    [string] $VaultName = 'ocitag-agent-vault',
    [string] $KeyName = 'ocitag-agent-key',
    [string] $SecretName = 'ocitag-approval-token',
    [string] $Profile = 'DEFAULT',
    [string] $Region,
    [switch] $CreateMissing
)

$ErrorActionPreference = 'Stop'

function Invoke-OciJson {
    param([string[]] $Arguments)
    $common = @('--profile', $Profile, '--output', 'json')
    if ($Region) { $common += @('--region', $Region) }
    $result = & oci @Arguments @common
    if ($LASTEXITCODE -ne 0) { throw "OCI CLI failed: oci $($Arguments -join ' ')" }
    return $result | ConvertFrom-Json
}

function Get-OneId {
    param([object] $Response, [string] $Name)
    $items = @($Response.data | Where-Object {
        $_.'display-name' -eq $Name -and $_.'lifecycle-state' -eq 'ACTIVE'
    })
    if ($items.Count -gt 1) { throw "More than one ACTIVE resource named '$Name' exists; choose unique names." }
    if ($items.Count -eq 1) { return $items[0].id }
    return $null
}

$vaults = Invoke-OciJson @('kms','management','vault','list','--compartment-id',$CompartmentId,'--all')
$vaultId = Get-OneId $vaults $VaultName
if (-not $vaultId) {
    if (-not $CreateMissing) { throw "No ACTIVE Vault named '$VaultName'. Re-run with -CreateMissing to create it." }
    $createdVault = Invoke-OciJson @('kms','management','vault','create','--compartment-id',$CompartmentId,'--display-name',$VaultName,'--vault-type','DEFAULT','--wait-for-state','ACTIVE')
    $vaultId = $createdVault.data.id
    Write-Host "Created Vault $vaultId"
} else { Write-Host "Reusing existing Vault $vaultId" }

$vault = Invoke-OciJson @('kms','management','vault','get','--vault-id',$vaultId)
$managementEndpoint = $vault.data.'management-endpoint'
if (-not $managementEndpoint) { throw "Vault $vaultId has no management endpoint." }

$keys = Invoke-OciJson @('kms','management','key','list','--compartment-id',$CompartmentId,'--endpoint',$managementEndpoint,'--all')
$keyId = Get-OneId $keys $KeyName
if (-not $keyId) {
    if (-not $CreateMissing) { throw "No ACTIVE key named '$KeyName'. Re-run with -CreateMissing to create it." }
    $createdKey = Invoke-OciJson @('kms','management','key','create','--compartment-id',$CompartmentId,'--display-name',$KeyName,'--key-shape','{"algorithm":"AES","length":32}','--endpoint',$managementEndpoint,'--wait-for-state','ENABLED')
    $keyId = $createdKey.data.id
    Write-Host "Created master encryption key $keyId"
} else { Write-Host "Reusing existing master encryption key $keyId" }

$secrets = Invoke-OciJson @('vault','secret','list','--compartment-id',$CompartmentId,'--vault-id',$vaultId,'--all')
$secretId = Get-OneId $secrets $SecretName
if ($secretId) {
    Write-Host "Reusing existing approval secret $secretId"
    Write-Output $secretId
    return
}
if (-not $CreateMissing) { throw "No ACTIVE secret named '$SecretName'. Re-run with -CreateMissing to create it." }

$bytes = New-Object byte[] 32
[System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
$token = [Convert]::ToBase64String($bytes)
$createdSecret = Invoke-OciJson @('vault','secret','create-base64','--compartment-id',$CompartmentId,'--vault-id',$vaultId,'--key-id',$keyId,'--secret-name',$SecretName,'--secret-content-content',$token,'--wait-for-state','ACTIVE')
$secretId = $createdSecret.data.id
Write-Host "Created approval secret $secretId. Store only its OCID in deployment configuration; the token value is intentionally not printed."
Write-Output $secretId
