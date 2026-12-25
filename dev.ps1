param(
    [ValidateSet('build', 'test', 'preview', 'run')][string]$Action = 'build',
    [string]$OutputDirectory = (Join-Path $PSScriptRoot 'dist'),
    [switch]$RebuildAssets,
    [ValidateSet('amd64', 'arm64')][string]$Architecture,
    [string]$TestTimeout = '10m',
    [string]$TheiaRuntimeDirectory,
    [switch]$PublicRelease,
    [switch]$LightInstaller,
    [string[]]$UpdateBaseDirectory
)

$ErrorActionPreference = 'Stop'
if ($LightInstaller -and (!$PublicRelease -or $Action -ne 'build')) {
    throw 'Use -LightInstaller with -Action build -PublicRelease.'
}
$previousTemp = $env:TEMP
$previousTmp = $env:TMP
$previousGoTmp = $env:GOTMPDIR
$systemTemp = [IO.Path]::GetTempPath()
. (Join-Path $PSScriptRoot 'tools\dev-env.ps1')
$go = Initialize-VivaDevEnvironment $PSScriptRoot
& (Join-Path $PSScriptRoot 'tools\web-assets.ps1') -Force:$RebuildAssets -PublicRelease:$PublicRelease
$goOptions = @('-mod=vendor')
$previousArchitecture = $env:GOARCH
$hostArchitecture = (& $go env GOHOSTARCH)
if (!$Architecture) { $Architecture = $hostArchitecture }
if ($Architecture -notin @('amd64', 'arm64')) { throw 'Choose Windows amd64 or arm64.' }
$officeAssetDirectory = 'office'
if ($PublicRelease) {
    $goOptions += @('-tags', 'editorx_public')
    $officeAssetDirectory = 'office-public'
}

$previousPreviewDirectory = $env:VIVA_PREVIEW_DIR
$previousNSIS = $env:NSIS_HOME
$output = [IO.Path]::GetFullPath($OutputDirectory)
Push-Location -LiteralPath $PSScriptRoot
try {
    $env:GOARCH = $Architecture
    switch ($Action) {
        'test' {
            # Runtime fixtures must not inherit this checkout's Git ignore rules.
            $env:TEMP = $systemTemp
            $env:TMP = $systemTemp
            $env:GOTMPDIR = $systemTemp
            & $go test @goOptions -timeout $TestTimeout ./... ./vendor/github.com/vivaui/viva/components ./vendor/github.com/vivaui/viva/internal/platform/windows
        }
        'preview' {
            $env:VIVA_PREVIEW_DIR = Join-Path $PSScriptRoot '.dev\previews'
            New-Item -ItemType Directory -Path $env:VIVA_PREVIEW_DIR -Force | Out-Null
            & $go test @goOptions -run 'Test(RenderPreview|MediaPreviews|TabPreviews|SessionPreviews)' -count=1 -v ./internal/editor
        }
        default {
            New-Item -ItemType Directory -Path $output -Force | Out-Null
            $fileName = if ($Architecture -eq 'arm64') { 'EditorX-arm64.exe' } else { 'EditorX.exe' }
            $exe = Join-Path $output $fileName
            $buildDate = Get-Date -Format 'yyyy-MM-dd'
            $linker = "-s -w -H windowsgui -X github.com/Yuands9/editorx/internal/version.BuildDate=$buildDate"
            $buildOptions = @($goOptions)
            $stage = Join-Path $env:GOTMPDIR ('document-release-' + [Guid]::NewGuid().ToString('N'))
            $runtimeFolder = if ($PublicRelease) { $output } else { Join-Path $output 'document-components' }
            $componentFolder = if ($PublicRelease) { Join-Path $stage 'document-components' } else { $runtimeFolder }
            New-Item -ItemType Directory -Path $stage, $runtimeFolder, $componentFolder -Force | Out-Null
            $extensionHost = Join-Path $stage 'extension-host.exe'
            & $go build -mod=vendor -buildvcs=false -trimpath -ldflags '-s -w' -o $extensionHost ./cmd/editorx-extension-host
            if ($LASTEXITCODE -ne 0) { throw 'Extension host build failed.' }
            $env:GOARCH = $hostArchitecture
            $runtimeManifest = & $go run -mod=vendor ./tools/document-components --runtime $extensionHost $componentFolder "windows-$Architecture"
            if ($LASTEXITCODE -ne 0 -or $runtimeManifest -cnotmatch '^[A-Za-z0-9_-]+$') { throw 'Extension host packaging failed.' }
            $linker += " -X github.com/Yuands9/editorx/internal/editor.extensionHostManifest=$runtimeManifest"
            $ctoolAssets = & node (Join-Path $PSScriptRoot 'tools/ctool-assets.mjs')
            if ($LASTEXITCODE -ne 0) { throw 'Ctool web build failed.' }
            $ctoolManifest = & $go run -mod=vendor ./tools/document-components --ctool $ctoolAssets $componentFolder
            if ($LASTEXITCODE -ne 0 -or $ctoolManifest -cnotmatch '^[A-Za-z0-9_-]+$') { throw 'Ctool component packaging failed.' }
            $linker += " -X github.com/Yuands9/editorx/internal/editor.ctoolComponentManifest=$ctoolManifest"
            $drawioAssets = & node (Join-Path $PSScriptRoot 'tools/drawio-assets.mjs')
            if ($LASTEXITCODE -ne 0) { throw 'draw.io web asset download failed.' }
            $drawioManifest = & $go run -mod=vendor ./tools/document-components --drawio $drawioAssets $runtimeFolder
            if ($LASTEXITCODE -ne 0 -or $drawioManifest -cnotmatch '^[A-Za-z0-9_-]+$') { throw 'draw.io component packaging failed.' }
            $linker += " -X github.com/Yuands9/editorx/internal/editor.drawioComponentManifest=$drawioManifest"
            if ($TheiaRuntimeDirectory) {
                if ($Architecture -ne 'amd64') { throw 'Theia trial is available for Windows x64.' }
                $theiaManifest = & $go run -mod=vendor ./tools/document-components --theia $TheiaRuntimeDirectory $runtimeFolder
                if ($LASTEXITCODE -ne 0 -or $theiaManifest -cnotmatch '^[A-Za-z0-9_-]+$') { throw 'Theia component packaging failed.' }
                $linker += " -X github.com/Yuands9/editorx/internal/editor.theiaComponentManifest=$theiaManifest"
            }
            if ($PublicRelease) {
                $manifest = & $go run -mod=vendor ./tools/document-components "internal/editor/assets/$officeAssetDirectory" $componentFolder
                if ($LASTEXITCODE -ne 0 -or $manifest -cnotmatch '^[A-Za-z0-9_-]+$') { throw 'Document component packaging failed.' }
                $linker += " -X github.com/Yuands9/editorx/internal/editor.documentComponentManifest=$manifest"
                $buildOptions = @('-mod=vendor', '-tags', 'editorx_public,editorx_ondemand')
                Get-ChildItem -LiteralPath $componentFolder -File | ForEach-Object {
                    Copy-Item -LiteralPath $_.FullName -Destination (Join-Path $output $_.Name) -Force
                }
            }
            $env:GOARCH = $Architecture
            & $go build @buildOptions -trimpath -ldflags $linker -o $exe ./cmd/editorx
            if ($LASTEXITCODE -ne 0) { throw 'Go build failed.' }
            $env:GOARCH = $hostArchitecture
            & $go run -mod=vendor ./tools/package $exe
            if ($LASTEXITCODE -ne 0) { throw 'Windows packaging failed.' }
            $env:GOARCH = $Architecture

            $notices = @{
                "$officeAssetDirectory/THIRD-PARTY-NOTICES.txt" = 'THIRD-PARTY-NOTICES.txt'
                'ai-providers/LICENSE.txt' = 'AI-PROVIDER-LICENSE.txt'
                'ai-providers/DBX-LICENSE.txt' = 'DBX-ICON-LICENSE.txt'
                'terminal/XTERM-LICENSE.txt' = 'XTERM-LICENSE.txt'
                'terminal/ADDON-FIT-LICENSE.txt' = 'XTERM-ADDON-FIT-LICENSE.txt'
            }
            $assets = Join-Path $PSScriptRoot 'internal\editor\assets'
            foreach ($source in $notices.Keys) {
                Copy-Item -LiteralPath (Join-Path $assets $source) -Destination (Join-Path $output $notices[$source]) -Force
            }
            $pluginNotices = foreach ($module in @(
                'github.com/dlclark/regexp2/v2', 'github.com/dop251/goja',
                'github.com/go-sourcemap/sourcemap', 'github.com/google/pprof'
            )) {
                "`n$module/LICENSE`n"
                Get-Content -LiteralPath (Join-Path $PSScriptRoot "vendor/$module/LICENSE") -Raw
            }
            $pluginNotices | Add-Content -LiteralPath (Join-Path $output 'THIRD-PARTY-NOTICES.txt') -Encoding UTF8
            $todoXModules = @(
                'modernc.org/sqlite', 'modernc.org/libc', 'modernc.org/mathutil', 'modernc.org/memory',
                'github.com/dustin/go-humanize', 'github.com/google/uuid', 'github.com/mattn/go-isatty',
                'github.com/ncruces/go-strftime', 'github.com/remyoudompheng/bigfft', 'golang.org/x/sys'
            )
            $todoXNotices = foreach ($module in $todoXModules) {
                Get-ChildItem -LiteralPath (Join-Path "vendor" $module) -File |
                    Where-Object Name -Match '^(LICENSE|NOTICE|COPYING|PATENTS)' |
                    Sort-Object Name | ForEach-Object {
                        "$module/$($_.Name)"
                        Get-Content -LiteralPath $_.FullName -Raw
                    }
            }
            $todoXNotices | Set-Content -LiteralPath (Join-Path $output 'TODOX-THIRD-PARTY-NOTICES.txt') -Encoding UTF8
            $markdownNotices = foreach ($notice in @(
                'internal/markdownoutput/NOTICE', 'internal/markdownoutput/LICENSE',
                'internal/markdownoutput/exportpdf/font/OFL.txt',
                'vendor/github.com/go-pdf/fpdf/LICENSE', 'vendor/github.com/yuin/goldmark/LICENSE', 'vendor/github.com/klauspost/compress/LICENSE'
            )) {
                $notice
                Get-Content -LiteralPath (Join-Path $PSScriptRoot $notice) -Raw
            }
            $markdownNotices | Set-Content -LiteralPath (Join-Path $output 'MARKDOWN-THIRD-PARTY-NOTICES.txt') -Encoding UTF8
            Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'tools\register-open-with.ps1') -Destination $output -Force
            if ($PublicRelease) {
                $env:GOARCH = $hostArchitecture
                $env:NSIS_HOME = & (Join-Path $PSScriptRoot 'tools/nsis.ps1')
                & $go run -mod=vendor ./tools/windows-installer $Architecture $exe $componentFolder $output
                if ($LASTEXITCODE -ne 0) { throw 'Windows installer build failed.' }
                if ($LightInstaller) {
                    & $go run -mod=vendor ./tools/windows-installer -light $Architecture $exe $componentFolder $output
                    if ($LASTEXITCODE -ne 0) { throw 'Light installer build failed.' }
                }
                foreach ($directory in $UpdateBaseDirectory) {
                    $base = Join-Path $directory $fileName
                    if (!(Test-Path -LiteralPath $base -PathType Leaf)) { throw "Previous executable missing: $base" }
                    & $go run -mod=vendor ./tools/update-delta $base $exe $output
                    if ($LASTEXITCODE -ne 0) { throw 'Incremental update build failed.' }
                }
            }
            if ($Action -eq 'run') {
                Start-Process -FilePath $exe -WorkingDirectory $PSScriptRoot -WindowStyle Normal
            }
        }
    }
    if ($LASTEXITCODE -ne 0) { throw "Go $Action failed." }
} finally {
    $env:TEMP = $previousTemp
    $env:TMP = $previousTmp
    $env:GOTMPDIR = $previousGoTmp
    $env:GOARCH = $previousArchitecture
    $env:VIVA_PREVIEW_DIR = $previousPreviewDirectory
    $env:NSIS_HOME = $previousNSIS
    Pop-Location
}
