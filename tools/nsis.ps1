$ErrorActionPreference = 'Stop'
$root = Join-Path (Split-Path $PSScriptRoot -Parent) '.dev/nsis'
$version = '3.13'
$compiler = Join-Path $root "nsis-$version/Bin/makensis.exe"
if (Test-Path -LiteralPath $compiler -PathType Leaf) {
    return (Split-Path -Parent $compiler)
}

New-Item -ItemType Directory -Path $root -Force | Out-Null
$archive = Join-Path $root "nsis-$version.zip"
$checksum = 'BA63DFFC4410EE89193E1CB5A41989991BD77C61068DA17E3156D136B7B0B3D8'
if (!(Test-Path -LiteralPath $archive -PathType Leaf) -or (Get-FileHash -LiteralPath $archive).Hash -ne $checksum) {
    foreach ($url in "https://downloads.sourceforge.net/project/nsis/NSIS%203/$version/nsis-$version.zip",
                    "https://github.com/tauri-apps/binary-releases/releases/download/nsis-$version/nsis-$version.zip") {
        try {
            Invoke-WebRequest -Uri $url -OutFile $archive -TimeoutSec 45
            if ((Get-FileHash -LiteralPath $archive).Hash -eq $checksum) { break }
        } catch {
            Write-Verbose $_.Exception.Message
        }
    }
}
if (!(Test-Path -LiteralPath $archive -PathType Leaf) -or (Get-FileHash -LiteralPath $archive).Hash -ne $checksum) {
    throw 'The NSIS download did not match the pinned SHA-256.'
}
Expand-Archive -LiteralPath $archive -DestinationPath $root -Force
if (!(Test-Path -LiteralPath $compiler -PathType Leaf)) { throw 'NSIS compiler not found in the archive.' }
return (Split-Path -Parent $compiler)
