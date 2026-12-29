# Optional, local Windows host counters. Run alongside the bounded sample.
# Only whole-machine counters and timestamps leave this process.
[CmdletBinding()]
param(
    [Parameter(Mandatory)]
    [string]$OutputFile,
    [ValidateRange(1, 3600)]
    [int]$Seconds = 240
)
$ErrorActionPreference = 'Stop'
$counters = @(
    '\Processor(_Total)\% Processor Time'
    '\Memory\Available MBytes'
    '\PhysicalDisk(_Total)\Avg. Disk sec/Write'
    '\PhysicalDisk(_Total)\Disk Write Bytes/sec'
)
$path = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputFile)
$file = [IO.File]::Open($path, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::Read)
try {
    $writer = [IO.StreamWriter]::new($file, [Text.UTF8Encoding]::new($false))
    $writer.AutoFlush = $true
    Get-Counter -Counter $counters -SampleInterval 1 -MaxSamples $Seconds | ForEach-Object {
        $values = $_.CounterSamples
        if ($values.Count -ne 4 -or ($values | Where-Object Status -ne 0)) {
            throw 'Missing performance counters.'
        }
        $sample = [ordered]@{
            AtMS = ([DateTimeOffset]$_.Timestamp).ToUnixTimeMilliseconds()
            CpuPct = [math]::Round($values[0].CookedValue, 2)
            AvailableMiB = [long]$values[1].CookedValue
            DiskWriteUS = [math]::Round($values[2].CookedValue * 1e6)
            DiskWriteBps = [long]$values[3].CookedValue
        }
        $writer.WriteLine(($sample | ConvertTo-Json -Compress))
    }
} finally {
    if ($writer) { $writer.Dispose() }
    $file.Dispose()
}
