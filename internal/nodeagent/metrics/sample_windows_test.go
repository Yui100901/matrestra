package metrics

import (
	"bufio"
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"testing"
	"time"
)

// The hosted English Windows image supplies the localized counter names
// used here. The shipping program never launches a command or requires WMI.
func TestCompareWindowsCounters(t *testing.T) {
	if os.Getenv("MATRESTRA_COMPARE_WINDOWS") != "1" {
		t.Skip("opt in on an English Windows test VM")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	const script = `
$ErrorActionPreference = 'Stop'
$os = Get-CimInstance Win32_OperatingSystem
$counter = '\Processor(_Total)\% Processor Time'
$null = Get-Counter -Counter $counter
[Console]::WriteLine('ready')
$cpu = (Get-Counter -Counter $counter -SampleInterval 1 -MaxSamples 5 | ForEach-Object { $_.CounterSamples[0].CookedValue } | Measure-Object -Average).Average
$os = Get-CimInstance Win32_OperatingSystem
$disk = Get-CimInstance Win32_LogicalDisk -Filter "DeviceID='$env:SystemDrive'"
@{CPU=$cpu; Memory=100*(1-$os.FreePhysicalMemory/$os.TotalVisibleMemorySize); Disk=100*(1-$disk.FreeSpace/$disk.Size)} | ConvertTo-Json -Compress`
	cmd := exec.CommandContext(ctx, "pwsh", "-NoProfile", "-NonInteractive", "-Command", script)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(pipe)
	if !lines.Scan() || lines.Text() != "ready" {
		t.Fatal("Windows performance counters unavailable")
	}
	var sum, memory, disk float64
	start := time.Now()
	const n = 20
	for range n {
		v, err := Read(ctx)
		if err != nil || v.CPU.Status != "ok" || v.Memory.Status != "ok" || v.Disk.Status != "ok" {
			t.Fatal("missing local counters")
		}
		sum += v.CPU.Percent
		memory, disk = v.Memory.Percent, v.Disk.Percent
	}
	elapsed := time.Since(start)
	var tool struct{ CPU, Memory, Disk float64 }
	if !lines.Scan() || json.Unmarshal(lines.Bytes(), &tool) != nil || cmd.Wait() != nil {
		t.Fatal("system counter comparison failed")
	}
	average := sum / n
	t.Logf("%d samples, %.1f ms/sample, agent vs system CPU %.2f/%.2f%% memory %.2f/%.2f%% disk %.2f/%.2f%%", n, float64(elapsed.Microseconds())/n/1000, average, tool.CPU, memory, tool.Memory, disk, tool.Disk)
	if math.Abs(average-tool.CPU) > 5 || math.Abs(memory-tool.Memory) > 1 || math.Abs(disk-tool.Disk) > 1 {
		t.Fatal("counter difference outside tolerance")
	}
}
