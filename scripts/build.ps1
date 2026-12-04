param([switch] $Installer)

$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
Push-Location -LiteralPath $projectRoot
try {
    $architecture = go env GOARCH
    if ($LASTEXITCODE -ne 0) {
        throw 'Could not determine the build architecture.'
    }
    $vcArchitectures = @{ amd64 = 'x64'; arm64 = 'arm64'; '386' = 'x86' }
    $targetArch = $vcArchitectures[$architecture]
    if (!$targetArch) {
        throw "Unsupported Windows build architecture: $architecture"
    }

    if ($env:VSCMD_ARG_TGT_ARCH -ne $targetArch) {
        $vswhere = "${env:ProgramFiles(x86)}\Microsoft Visual Studio\Installer\vswhere.exe"
        if (Test-Path -LiteralPath $vswhere) {
            $installation = & $vswhere -latest -products '*' -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
            if ($installation) {
                $hostArchitecture = go env GOHOSTARCH
                $hostArch = $vcArchitectures[$hostArchitecture]
                Import-Module "$installation\Common7\Tools\Microsoft.VisualStudio.DevShell.dll"
                Enter-VsDevShell -VsInstallPath $installation -SkipAutomaticLocation -DevCmdArguments "-arch=$targetArch -host_arch=$hostArch"
            }
        }
    }

    $compiler = Get-Command cl.exe, clang-cl.exe, clang++.exe -CommandType Application -ErrorAction SilentlyContinue |
        Select-Object -First 1
    if (!$compiler) {
        throw 'Install Visual Studio Build Tools with Desktop development with C++ and a Windows SDK.'
    }
    $compilerArgs = @()
    if ($compiler.Name -eq 'clang++.exe') {
        $compilerArgs += '--driver-mode=cl'
    }

    $resourceDir = 'resources\windows'
    New-Item -ItemType Directory -Force -Path $resourceDir, 'dist' | Out-Null
    $helper = Join-Path $resourceDir 'screen-recorder.exe'
    $compilerArgs += @(
        '/nologo', '/std:c++17', '/utf-8', '/EHsc', '/MT', '/O2',
        '/Fodist\screen-recorder.obj', "/Fe$helper", 'native\windows\screen-recorder.cpp',
        '/link', 'd3d11.lib', 'dxgi.lib', 'mfplat.lib', 'mfreadwrite.lib', 'mfuuid.lib',
        'ole32.lib', 'user32.lib', 'uuid.lib', 'windowscodecs.lib'
    )
    & $compiler.Source @compilerArgs
    if ($LASTEXITCODE -ne 0) {
        throw 'Failed to compile the Windows screen recorder.'
    }

    # MyGo puts resources/windows files next to the app in the installer and update archive.
    $buildArgs = @('build', '-platform', "windows/$architecture")
    if (!$Installer) {
        $buildArgs += '-skip-installer'
    }
    go tool mygo @buildArgs
    if ($LASTEXITCODE -ne 0) {
        throw 'Build failed.'
    }
    $stage = "dist\windows-$architecture"
    Copy-Item -LiteralPath "$stage\screen-recorder.exe" -Destination 'dist\screen-recorder.exe' -Force
    Copy-Item -LiteralPath "$stage\DynamicIsland.exe" -Destination 'dist\DynamicIsland.exe' -Force
    Write-Host "Built: $projectRoot\dist\DynamicIsland.exe"
} finally {
    Pop-Location
}
