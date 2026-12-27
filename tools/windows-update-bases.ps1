param(
    [Parameter(Mandatory)][string]$Repository,
    [Parameter(Mandatory)][ValidateSet('EditorX.exe', 'EditorX-arm64.exe')][string]$Executable,
    [Parameter(Mandatory)][string]$Directory
)

$ErrorActionPreference = 'Stop'
$versionSource = Join-Path (Split-Path -Parent $PSScriptRoot) 'internal/version/version.go'
$current = [version]((Select-String -LiteralPath $versionSource -Pattern '^const Number = "([0-9.]+)"$').Matches.Groups[1].Value)
$json = & gh api "repos/$Repository/releases?per_page=30"
if ($LASTEXITCODE -ne 0) {
    Write-Warning 'Previous versions could not be listed. The full update remains available.'
    return
}
$releases = $json | ConvertFrom-Json | Where-Object {
    !$_.draft -and !$_.prerelease -and $_.tag_name -cmatch '^v\d+\.\d+\.\d+$' -and [version]$_.tag_name.Substring(1) -lt $current
} | Sort-Object { [version]$_.tag_name.Substring(1) } -Descending

$count = 0
foreach ($release in $releases) {
    $expected = "https://github.com/$Repository/releases/download/$($release.tag_name)/$Executable"
    $asset = $release.assets | Where-Object {
        $_.name -ceq $Executable -and $_.browser_download_url -ceq $expected -and $_.digest -cmatch '^sha256:[0-9a-f]{64}$'
    } | Select-Object -First 1
    if (!$asset) { continue }
    try {
        $target = Join-Path $Directory $release.tag_name
        New-Item -ItemType Directory -Path $target -Force | Out-Null
        $path = Join-Path $target $Executable
        Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $path -TimeoutSec 120
        if ((Get-Item -LiteralPath $path).Length -ne $asset.size -or (Get-FileHash -LiteralPath $path).Hash -ne $asset.digest.Substring(7)) {
            throw "SHA-256 or size mismatch for $($release.tag_name)"
        }
        Write-Output $target
        # A recent release may only have packages for other architectures.
        $count++
        if ($count -eq 2) { break }
    } catch {
        Write-Warning "Incremental base $($release.tag_name) is unavailable. $($_.Exception.Message)"
    }
}
