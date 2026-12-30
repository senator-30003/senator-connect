package metrics

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"senator-connect/agent/internal/proto"
)

func writeFixture(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func buildRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, root, "proc/stat", "cpu  100 0 50 850 0 0 0 0 0 0\ncpu0 50 0 25 425 0 0 0 0 0 0\n")
	writeFixture(t, root, "proc/loadavg", "0.42 0.38 0.31 1/234 5678\n")
	writeFixture(t, root, "proc/uptime", "123456.78 900000.00\n")
	writeFixture(t, root, "proc/meminfo", "MemTotal:       1000000 kB\nMemFree:         200000 kB\nMemAvailable:    400000 kB\nBuffers:          50000 kB\nCached:          150000 kB\nSwapTotal:         2000 kB\nSwapFree:           500 kB\n")
	writeFixture(t, root, "proc/net/dev",
		"Inter-|   Receive                                                |  Transmit\n"+
			" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n"+
			"    lo: 999999 0 0 0 0 0 0 0 999999 0 0 0 0 0 0 0\n"+
			"  eth0: 1000 10 0 0 0 0 0 0 2000 20 0 0 0 0 0 0\n")
	writeFixture(t, root, "proc/sys/kernel/osrelease", "6.12.0-test\n")
	writeFixture(t, root, "etc/os-release", "NAME=\"Debian\"\nPRETTY_NAME=\"Debian GNU/Linux 13\"\n")
	writeFixture(t, root, "sys/class/thermal/thermal_zone0/type", "acpitz\n")
	writeFixture(t, root, "sys/class/thermal/thermal_zone0/temp", "45000\n")
	writeFixture(t, root, "sys/class/thermal/thermal_zone1/type", "x86_pkg_temp\n")
	writeFixture(t, root, "sys/class/thermal/thermal_zone1/temp", "41000\n")
	return root
}

func approx(a, b float64) bool { return math.Abs(a-b) < 0.0001 }

func formatTemp(value *float64) string {
	if value == nil {
		return "nil"
	}
	return fmt.Sprintf("%.2f", *value)
}

func TestCollectFixturesAndDeltas(t *testing.T) {
	root := buildRoot(t)
	now := time.Unix(1767000000, 0)
	collector := New(Options{
		Root:       root,
		Mounts:     []string{t.TempDir()},
		AllowPower: []string{"sleep"},
		Now:        func() time.Time { return now },
	})

	first := collector.Collect()
	if first.OS != "Debian GNU/Linux 13" || first.Kernel != "6.12.0-test" || first.Arch == "" {
		t.Fatalf("system fields: %+v", first)
	}
	if first.UptimeSec != 123456 {
		t.Fatalf("uptime = %d", first.UptimeSec)
	}
	if !approx(first.CPU.Percent, 15) || !approx(first.CPU.Load1, 0.42) || first.CPU.Cores < 1 {
		t.Fatalf("cpu = %+v", first.CPU)
	}
	if first.Memory.Total != 1000000*1024 || first.Memory.Available != 400000*1024 ||
		first.Memory.Used != 600000*1024 || first.Memory.SwapTotal != 2000*1024 ||
		first.Memory.SwapUsed != 1500*1024 {
		t.Fatalf("memory = %+v", first.Memory)
	}
	if first.Disk.Total == 0 || first.Disk.Percent < 0 || first.Disk.Percent > 100 {
		t.Fatalf("disk = %+v", first.Disk)
	}
	if len(first.Network.Interfaces) != 1 || first.Network.Interfaces[0].Name != "eth0" ||
		first.Network.Interfaces[0].RxBytes != 1000 || first.Network.Interfaces[0].TxBytes != 2000 {
		t.Fatalf("net = %+v", first.Network)
	}
	if first.Network.RxBps != 0 || first.Network.TxBps != 0 {
		t.Fatalf("first net rates should be zero: %+v", first.Network)
	}
	if first.TempCPUC == nil || !approx(*first.TempCPUC, 41) {
		t.Fatalf("expected priority x86_pkg_temp 41, got %s", formatTemp(first.TempCPUC))
	}
	if first.GPU != nil {
		t.Fatalf("unexpected gpu: %+v", first.GPU)
	}
	if first.Power.Reboot || first.Power.Shutdown || !first.Power.Sleep {
		t.Fatalf("power = %+v", first.Power)
	}

	writeFixture(t, root, "proc/stat", "cpu  200 0 50 950 0 0 0 0 0 0\n")
	writeFixture(t, root, "proc/net/dev",
		"h\nh\n"+
			"  eth0: 3000 10 0 0 0 0 0 0 2100 20 0 0 0 0 0 0\n")
	now = now.Add(2 * time.Second)
	second := collector.Collect()
	if !approx(second.CPU.Percent, 50) {
		t.Fatalf("delta cpu = %v, want 50", second.CPU.Percent)
	}
	if !approx(second.Network.RxBps, 1000) || !approx(second.Network.TxBps, 50) {
		t.Fatalf("net rates = %v %v", second.Network.RxBps, second.Network.TxBps)
	}

	// Сброс счётчика → 0.
	writeFixture(t, root, "proc/net/dev", "h\nh\n  eth0: 10 0 0 0 0 0 0 0 5 0 0 0 0 0 0 0\n")
	now = now.Add(2 * time.Second)
	third := collector.Collect()
	if third.Network.RxBps != 0 || third.Network.TxBps != 0 {
		t.Fatalf("counter reset should give zero rates, got %v %v", third.Network.RxBps, third.Network.TxBps)
	}
}

func TestMemoryFallbackWithoutMemAvailable(t *testing.T) {
	data := []byte("MemTotal: 1000 kB\nMemFree: 200 kB\nBuffers: 100 kB\nCached: 300 kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\n")
	mem, err := parseMeminfo(data)
	if err != nil {
		t.Fatalf("parseMeminfo: %v", err)
	}
	if mem.Available != 600*1024 || mem.Used != 400*1024 {
		t.Fatalf("fallback memory = %+v", mem)
	}
	if _, err := parseMeminfo([]byte("MemFree: 1 kB\n")); err == nil {
		t.Fatal("missing MemTotal accepted")
	}
}

func TestThermalHwmonFallbackAndRange(t *testing.T) {
	root := t.TempDir()
	if temp := ReadCPUTemp(root); temp != nil {
		t.Fatalf("expected nil without sensors, got %s", formatTemp(temp))
	}
	writeFixture(t, root, "class/thermal/thermal_zone0/type", "acpitz\n")
	writeFixture(t, root, "class/thermal/thermal_zone0/temp", "999000\n") // вне диапазона
	writeFixture(t, root, "class/hwmon/hwmon0/temp1_input", "55000\n")
	writeFixture(t, root, "class/hwmon/hwmon0/temp2_input", "52500\n")
	temp := ReadCPUTemp(root)
	if temp == nil || !approx(*temp, 55) {
		t.Fatalf("hwmon fallback = %s, want 55", formatTemp(temp))
	}
}

func TestThermalPriorityIgnoresHotterOther(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "class/thermal/thermal_zone0/type", "acpitz\n")
	writeFixture(t, root, "class/thermal/thermal_zone0/temp", "70000\n")
	writeFixture(t, root, "class/thermal/thermal_zone1/type", "k10temp\n")
	writeFixture(t, root, "class/thermal/thermal_zone1/temp", "48000\n")
	temp := ReadCPUTemp(root)
	if temp == nil || !approx(*temp, 48) {
		t.Fatalf("priority temp = %s, want 48", formatTemp(temp))
	}
}

func TestParseNvidiaSMI(t *testing.T) {
	gpu := ParseNvidiaSMI("NVIDIA GeForce RTX 3060, 50, 3\n")
	if gpu == nil || gpu.Name != "NVIDIA GeForce RTX 3060" {
		t.Fatalf("gpu = %+v", gpu)
	}
	if gpu.TempC == nil || !approx(*gpu.TempC, 50) || gpu.UtilPercent == nil || !approx(*gpu.UtilPercent, 3) {
		t.Fatalf("gpu sensors = %+v", gpu)
	}
	na := ParseNvidiaSMI("NVIDIA A100, [N/A], [N/A]\n")
	if na == nil || na.Name != "NVIDIA A100" || na.TempC != nil || na.UtilPercent != nil {
		t.Fatalf("N/A parse = %+v", na)
	}
	if ParseNvidiaSMI("") != nil || ParseNvidiaSMI("garbage") != nil {
		t.Fatal("garbage should parse to nil")
	}
}

func TestAMDGPUFromSysfs(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "proc/stat", "cpu  1 0 1 8 0 0 0 0\n")
	writeFixture(t, root, "sys/class/drm/card0/device/gpu_busy_percent", "12\n")
	writeFixture(t, root, "sys/class/drm/card0/device/hwmon/hwmon3/temp1_input", "48000\n")
	collector := New(Options{Root: root, Mounts: []string{t.TempDir()}})
	metrics := collector.Collect()
	if metrics.GPU == nil || metrics.GPU.Name != "AMD GPU" ||
		metrics.GPU.UtilPercent == nil || !approx(*metrics.GPU.UtilPercent, 12) ||
		metrics.GPU.TempC == nil || !approx(*metrics.GPU.TempC, 48) {
		t.Fatalf("amd gpu = %+v", metrics.GPU)
	}
}

func TestDiskPercent(t *testing.T) {
	if got := diskPercent(210, 290); !approx(got, 42) {
		t.Fatalf("diskPercent = %v, want 42", got)
	}
	if got := diskPercent(0, 0); got != 0 {
		t.Fatalf("diskPercent zero = %v", got)
	}
	usage := DiskUsage(t.TempDir())
	if usage.Total == 0 || usage.Used > usage.Total || usage.Percent < 0 || usage.Percent > 100 {
		t.Fatalf("DiskUsage = %+v", usage)
	}
}

func TestBadFixturesDoNotPanicCollector(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "proc/stat", "cpu  bad bad\n")
	writeFixture(t, root, "proc/net/dev", "eth0: 1 2\n")
	writeFixture(t, root, "proc/meminfo", "MemTotal: nope kB\n")
	collector := New(Options{Root: root, Mounts: []string{t.TempDir()}})
	metrics := collector.Collect()
	if metrics.CPU.Percent != 0 || metrics.Memory.Total != 0 || len(metrics.Network.Interfaces) != 0 {
		t.Fatalf("bad fixtures should yield zeros: %+v", metrics)
	}
	if metrics.Power != (proto.Power{}) {
		t.Fatalf("power defaults = %+v", metrics.Power)
	}
}
