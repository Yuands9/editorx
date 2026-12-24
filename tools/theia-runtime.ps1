param(
    [Parameter(Mandatory)][string]$Directory,
    [string]$Installer,
    [string]$SevenZip = (Join-Path $env:ProgramFiles '7-Zip\7z.exe')
)

$ErrorActionPreference = 'Stop'
$version = '1.78.100'
$checksum = 'DbSbD0Wco3nNQ/4q1/PPENS5GypwPypY02mMkXOfXHR5uw0/cHwM03bvGSGkNVZVcqTtwskAo3Vbe8wsaqqEgQ=='
$payloadOffset = 236118
$payloadBytes = 351388851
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
# Read the verified installer's 7z payload directly so NSIS format detection cannot change the output.
$payload = Join-Path $root "theia-$version.7z"
$source = [IO.File]::OpenRead($digest.Path)
try {
    $target = [IO.File]::Create($payload)
    try {
        $source.Position = $payloadOffset
        $source.CopyTo($target)
        $target.SetLength($payloadBytes)
    } finally { $target.Dispose() }
} finally { $source.Dispose() }
& $SevenZip x $payload "-o$runtime" -y -bb0 | Out-Host
if ($LASTEXITCODE -ne 0) {
    throw 'Theia payload extraction failed.'
}
if (!(Test-Path -LiteralPath (Join-Path $runtime 'TheiaIDE.exe') -PathType Leaf) -or
    !(Test-Path -LiteralPath (Join-Path $runtime 'resources/app.asar') -PathType Leaf)) {
    throw 'Theia runtime extraction failed.'
}
Write-Output $runtime
