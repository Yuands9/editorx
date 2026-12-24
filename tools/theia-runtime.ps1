param(
    [Parameter(Mandatory)][string]$Directory,
    [string]$Installer,
    [string]$SevenZip = (Join-Path $env:ProgramFiles '7-Zip\7z.exe')
)

$ErrorActionPreference = 'Stop'
$version = '1.78.100'
$checksum = 'DbSbD0Wco3nNQ/4q1/PPENS5GypwPypY02mMkXOfXHR5uw0/cHwM03bvGSGkNVZVcqTtwskAo3Vbe8wsaqqEgQ=='
$root = [IO.Path]::GetFullPath($Directory)
$runtime = Join-Path $root "theia-$version"
if (!(Test-Path -LiteralPath $SevenZip -PathType Leaf)) {
    throw '7-Zip is required to extract the upstream Theia runtime.'
}
New-Item -ItemType Directory -Path $root -Force | Out-Null
if (!$Installer) {
    $Installer = Join-Path $root "TheiaIDESetup-$version.exe"
    $url = "https://download.eclipse.org/theia/ide/$version/windows/TheiaIDESetup-$version.exe"
    curl.exe --fail --location --proto '=https' --proto-redir '=https' --retry 2 --retry-max-time 480 --max-time 350 --silent --show-error --output $Installer $url
    if ($LASTEXITCODE -ne 0) { throw 'Theia runtime download failed.' }
}
$digest = Get-FileHash -LiteralPath $Installer -Algorithm SHA512
if ([Convert]::ToBase64String([Convert]::FromHexString($digest.Hash)) -cne $checksum) {
    throw 'Theia installer SHA-512 does not match the pinned Eclipse release.'
}
# Extract the signed installer's portable payload and preserve its notices.
& $SevenZip x $Installer "-o$runtime" -y -bb0 | Out-Host
if ($LASTEXITCODE -gt 1 -or !(Test-Path -LiteralPath (Join-Path $runtime 'TheiaIDE.exe') -PathType Leaf) -or
    !(Test-Path -LiteralPath (Join-Path $runtime 'resources/app.asar') -PathType Leaf)) {
    throw 'Theia runtime extraction failed.'
}
Write-Output $runtime
