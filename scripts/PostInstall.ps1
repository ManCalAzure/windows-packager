param(
    [Parameter(Mandatory=$true)][string]$VirtioFlavor,
    [Parameter(Mandatory=$false)][string]$AdminUsername = "Administrator",
    [Parameter(Mandatory=$false)][string]$AdminPassword = "P@ssw0rd!",
    [Parameter(Mandatory=$false)][bool]$EnableRDP = $false
)

$ErrorActionPreference = "Stop"

function Install-InfFolder {
    param([string]$Path)
    if (Test-Path $Path) {
        Write-Host "Installing drivers from $Path"
        pnputil /add-driver "$Path\*.inf" /subdirs /install | Out-Host
    }
}

$driverRoot = "E:\"
if (-not (Test-Path (Join-Path $driverRoot "PACKAGER.TAG"))) {
    $candidates = Get-PSDrive -PSProvider FileSystem | Select-Object -ExpandProperty Root
    foreach ($candidate in $candidates) {
        if (Test-Path (Join-Path $candidate "PACKAGER.TAG")) {
            $driverRoot = $candidate
            break
        }
    }
}

Write-Host "Using driver media at $driverRoot"

$folders = @(
    "viostor",
    "vioscsi",
    "NetKVM",
    "Balloon",
    "vioserial",
    "qemupciserial",
    "fwcfg",
    "viorng"
)

foreach ($folder in $folders) {
    Install-InfFolder -Path (Join-Path $driverRoot "$folder\$VirtioFlavor\amd64")
}

$qga = Join-Path $driverRoot "qemu-ga-x86_64.msi"
if (Test-Path $qga) {
    Write-Host "Installing QEMU Guest Agent"
    Start-Process msiexec.exe -Wait -ArgumentList @('/i', "`"$qga`"", '/qn', '/norestart')
}

$cloudbase = Join-Path $driverRoot "CloudbaseInitSetup.msi"
if (Test-Path $cloudbase) {
    Write-Host "Installing Cloudbase-Init"
    Start-Process msiexec.exe -Wait -ArgumentList @('/i', "`"$cloudbase`"", '/qn', '/norestart')
}

if ($AdminUsername -and $AdminUsername -ne "Administrator") {
    $existing = Get-LocalUser -Name $AdminUsername -ErrorAction SilentlyContinue
    if (-not $existing) {
        Write-Host "Creating local admin user $AdminUsername"
        net user $AdminUsername "$AdminPassword" /add | Out-Host
    }
    net localgroup Administrators $AdminUsername /add | Out-Host
}

if ($EnableRDP) {
    Write-Host "Enabling RDP"
    reg add "HKLM\\System\\CurrentControlSet\\Control\\Terminal Server" /v fDenyTSConnections /t REG_DWORD /d 0 /f | Out-Host
    netsh advfirewall firewall set rule group="remote desktop" new enable=Yes | Out-Host
}

Write-Host "Running component cleanup"
Start-Process dism.exe -Wait -ArgumentList @('/Online', '/Cleanup-Image', '/StartComponentCleanup', '/ResetBase')

if (-not (Test-Path "C:\Windows\Panther\Sysprep-Unattend.xml")) {
    Copy-Item (Join-Path $PSScriptRoot "Sysprep-Unattend.xml") "C:\Windows\Panther\Sysprep-Unattend.xml" -Force
}

Write-Host "Launching sysprep"
Start-Process "C:\Windows\System32\Sysprep\Sysprep.exe" -Wait -ArgumentList @('/generalize', '/oobe', '/shutdown', '/mode:vm', '/unattend:C:\Windows\Panther\Sysprep-Unattend.xml')
