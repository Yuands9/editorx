param(
    [ValidateSet('build', 'test', 'preview', 'run')][string]$Action = 'build',
    [string]$OutputDirectory = (Join-Path $PSScriptRoot 'dist'),
    [switch]$RebuildAssets,
    [ValidateSet('amd64', 'arm64')][string]$Architecture,
    [string]$TestTimeout = '10m',
    [switch]$PublicRelease
)

$ErrorActionPreference = 'Stop'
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
            if ($PublicRelease) {
                $stage = Join-Path $env:GOTMPDIR ('document-release-' + [Guid]::NewGuid().ToString('N'))
                $componentFolder = Join-Path $stage 'document-components'
                New-Item -ItemType Directory -Path $componentFolder -Force | Out-Null
                $env:GOARCH = $hostArchitecture
                $manifest = & $go run -mod=vendor ./tools/document-components "internal/editor/assets/$officeAssetDirectory" $componentFolder
                if ($LASTEXITCODE -ne 0 -or $manifest -cnotmatch '^[A-Za-z0-9_-]+$') { throw 'Document component packaging failed.' }
                $env:GOARCH = $Architecture
                $linker += " -X github.com/Yuands9/editorx/internal/editor.documentComponentManifest=$manifest"
                $buildOptions = @('-mod=vendor', '-tags', 'editorx_public,editorx_ondemand')
                Get-ChildItem -LiteralPath $componentFolder -File | ForEach-Object {
                    Copy-Item -LiteralPath $_.FullName -Destination (Join-Path $output $_.Name) -Force
                }
            }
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
                $archiveArchitecture = if ($Architecture -eq 'amd64') { 'x64' } else { 'arm64' }
                $archive = Join-Path $output "EditorX-windows-$archiveArchitecture.zip"
                $packageFiles = @($exe, 'README.md', 'README.en.md', 'LICENSE')
                $packageFiles += @($notices.Values | Sort-Object | ForEach-Object { Join-Path $output $_ })
                $packageFiles += Join-Path $output 'TODOX-THIRD-PARTY-NOTICES.txt'
                $packageFiles += Join-Path $output 'MARKDOWN-THIRD-PARTY-NOTICES.txt'
                $packageFiles += Join-Path $output 'register-open-with.ps1'
                $packageFiles += $componentFolder
                Compress-Archive -LiteralPath $packageFiles -DestinationPath $archive -CompressionLevel Optimal -Force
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
    Pop-Location
}
