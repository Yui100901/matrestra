#Requires -Version 7.4
#Requires -RunAsAdministrator
[CmdletBinding()]
param(
    [Parameter(Mandatory, Position=0)]
    [ValidateSet('install','grant','start','stop','restart','status','upgrade','rollback','uninstall')]
    [string]$Action,
    [string]$Binary, [string]$Sha256,
    [switch]$Metrics, [switch]$Diagnostics, [switch]$PurgeAfterRevocation
)
$ErrorActionPreference = 'Stop'
$Name = 'MatrestraNode'
$Account = "NT SERVICE\$Name"
$App = Join-Path ([Environment]::GetFolderPath('ProgramFiles')) $Name
$State = Join-Path ([Environment]::GetFolderPath('CommonApplicationData')) $Name
$Exe = Join-Path $App 'matrestra-node.exe'
$Previous = Join-Path $App 'previous.exe'
$Candidate = Join-Path $App 'candidate.exe'
$Marker = Join-Path $App 'managed-v1'
$AdminSid = '*S-1-5-32-544'
$SystemSid = '*S-1-5-18'
$Service = Get-Service -Name $Name -ErrorAction SilentlyContinue
function Invoke-Checked([string]$Tool, [string[]]$Arguments) {
    & $Tool @Arguments | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "$Tool failed" }
}
function Confirm-Directory([string]$Path) {
    if (!(Test-Path -LiteralPath $Path)) { return }
    $item = Get-Item -LiteralPath $Path -Force
    if (!$item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Unexpected path' }
    $acl = Get-Acl -LiteralPath $Path
    if ($acl.GetOwner([Security.Principal.SecurityIdentifier]).Value -notin 'S-1-5-32-544','S-1-5-18') { throw 'Check directory owner' }
    foreach ($rule in $acl.GetAccessRules($true,$true,[Security.Principal.SecurityIdentifier])) {
        $sid = $rule.IdentityReference.Value
        if ($sid -in 'S-1-5-32-544','S-1-5-18') { continue }
        if ($Path -eq $State -and $sid -eq ([Security.Principal.NTAccount]$Account).Translate([Security.Principal.SecurityIdentifier]).Value) { continue }
        if ($Path -eq $App -and !($rule.FileSystemRights -band [Security.AccessControl.FileSystemRights]::Write)) { continue }
        throw 'Unexpected directory access'
    }
}
function New-PrivateDirectory([string]$Path) {
    if (!(Test-Path -LiteralPath $Path)) {
        New-Item -ItemType Directory -Path $Path | Out-Null
        Invoke-Checked icacls.exe @($Path, '/setowner', $AdminSid)
        Invoke-Checked icacls.exe @($Path, '/inheritance:r', '/grant:r', "${AdminSid}:(OI)(CI)F", "${SystemSid}:(OI)(CI)F")
    }
    Confirm-Directory $Path
}
function Test-Candidate([string]$Source,[string]$Digest) {
    if ($Digest -notmatch '^[a-fA-F0-9]{64}$' -or !(Test-Path -LiteralPath $Source -PathType Leaf)) { throw 'Provide binary and trusted SHA-256' }
    Copy-Item -LiteralPath $Source -Destination $Candidate -Force
    if ((Get-FileHash -LiteralPath $Candidate).Hash -ne $Digest) { throw 'Binary digest mismatch' }
    $Arch = switch ([Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()) {
        'X64' { 'amd64' }
        'Arm64' { 'arm64' }
        default { throw 'Unsupported architecture' }
    }
    $Version = & $Candidate version
    if ($LASTEXITCODE -ne 0 -or $Version -notmatch "^matrestra-node 1\.\d+\.\d+ windows/$Arch device-v1 state-v1$") { throw 'Incompatible release' }
}
function Start-Node {
    Start-Service -Name $Name
    Start-Sleep -Seconds 2
    if ((Get-Service -Name $Name).Status -ne 'Running') { throw 'Check Application log and local identity' }
}
function Stop-Node {
    if ((Get-Service -Name $Name).Status -ne 'Stopped') { Stop-Service -Name $Name }
    (Get-Service -Name $Name).WaitForStatus('Stopped',[TimeSpan]::FromSeconds(30))
}
if (Test-Path -LiteralPath $App) {
    Confirm-Directory $App
    if (!(Test-Path -LiteralPath $Marker -PathType Leaf)) { throw 'Unmanaged directory' }
}
if ($Service) {
    $Existing = Get-CimInstance Win32_Service -Filter "Name='$Name'"
    if (!(Test-Path -LiteralPath $Marker) -or $Existing.StartName -ne $Account -or !$Existing.PathName.StartsWith('"' + $Exe + '" service ')) {
        throw 'Service name already used'
    }
} elseif ($Action -notin 'install','uninstall') { throw 'Install first' }
if ($PurgeAfterRevocation -and $Action -ne 'uninstall') { throw 'Purge requires explicit uninstall' }
switch ($Action) {
    'install' {
        if (!(Test-Path -LiteralPath $App)) {
            New-PrivateDirectory $App
            New-Item -ItemType File -Path $Marker | Out-Null
        }
        Test-Candidate $Binary $Sha256
        $Command = '"' + $Exe + '" service --state "' + $State + '"'
        if ($Metrics) { $Command += ' --metrics' }
        if ($Diagnostics) { $Command += ' --diagnostics' }
        if ($Service) {
            if ($Existing.PathName -ne $Command -or (Get-FileHash $Exe).Hash -ne $Sha256) { throw 'Use upgrade or uninstall retaining identity before changing options' }
            Remove-Item -LiteralPath $Candidate
            return
        }
        New-PrivateDirectory $State
        Move-Item -LiteralPath $Candidate -Destination $Exe -Force
        Invoke-Checked sc.exe @('create',$Name,'binPath=',$Command,'start=','demand','obj=',$Account,'DisplayName=','Matrestra outbound server agent')
        Invoke-Checked icacls.exe @($App,'/grant:r',"${Account}:(OI)(CI)RX")
        if (![Diagnostics.EventLog]::SourceExists($Name)) {
            [Diagnostics.EventLog]::CreateEventSource($Name,'Application')
        }
        & $Exe version
    }
    'grant' {
        Stop-Node
        Confirm-Directory $State
        foreach ($file in 'identity.json','node.lock') {
            $path = Join-Path $State $file
            $item = Get-Item -LiteralPath $path -Force
            if ($item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Unexpected state object' }
            Invoke-Checked icacls.exe @($path,'/setowner',$AdminSid)
        }
        Invoke-Checked icacls.exe @($State, '/grant:r', "${Account}:(OI)(CI)M")
        Invoke-Checked sc.exe @('config',$Name,'start=','delayed-auto')
    }
    'start' { Start-Node }
    'stop' { Stop-Node }
    'restart' { Stop-Node; Start-Node }
    'status' { & $Exe version; $Existing | Select-Object Name, State, StartName, ProcessId }
    { $_ -in 'upgrade','rollback' } {
        if ($Action -eq 'upgrade') { Test-Candidate $Binary $Sha256 }
        else { Test-Candidate $Previous (Get-Content -LiteralPath "$Previous.sha256" -Raw).Trim() }
        $Active = $Service.Status -eq 'Running'
        Copy-Item -LiteralPath $Exe -Destination $Previous -Force
        (Get-FileHash $Previous).Hash | Set-Content -LiteralPath "$Previous.sha256"
        Stop-Node
        try {
            Move-Item -LiteralPath $Candidate -Destination $Exe -Force
            if ($Active) { Start-Node }
        } catch {
            Stop-Node
            Copy-Item -LiteralPath $Previous -Destination $Exe -Force
            if ($Active) { Start-Node }
            throw 'Replacement failed. Restored previous binary.'
        }
        & $Exe version
    }
    'uninstall' {
        if ($Service) {
            Stop-Node
            $Service.Dispose()
            Invoke-Checked sc.exe @('delete',$Name)
        }
        if (Test-Path -LiteralPath $Marker) {
            foreach ($path in @($Candidate,$Exe,$Previous,"$Previous.sha256",$Marker)) {
                if (Test-Path -LiteralPath $path) { Remove-Item -LiteralPath $path -Force }
            }
            [IO.Directory]::Delete($App)
        }
        if ($PurgeAfterRevocation -and (Test-Path -LiteralPath $State)) {
            Confirm-Directory $State
            Get-ChildItem -LiteralPath $State -Force -File | Where-Object { $_.Name -in 'identity.json','node.lock','diagnostic.json' -or $_.Name -like '.identity-*' } |
                Remove-Item -Force
            [IO.Directory]::Delete($State)
        }
    }
}
