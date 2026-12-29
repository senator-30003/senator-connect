// Package metrics собирает метрики Linux-хоста из /proc и /sys без внешних
// утилит (кроме best-effort nvidia-smi) и умеет работать на фикстурах.
package metrics

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"senator-connect/agent/internal/proto"
)

type Options struct {
	Root        string
	Mounts      []string
	AllowPower  []string
	Now         func() time.Time
	GPUCacheTTL time.Duration
}

type Collector struct {
	root     string
	procRoot string
	sysRoot  string
	mounts   []string
	power    proto.Power
	now      func() time.Time
	gpu      *gpuProbe

	mu          sync.Mutex
	prevCPU     cpuSample
	hasCPU      bool
	prevRx      uint64
	prevTx      uint64
	prevNetTime time.Time
	hasNet      bool
}

func New(opts Options) *Collector {
	root := opts.Root
	if root == "" {
		root = "/"
	}
	root = filepath.Clean(root)
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	mounts := opts.Mounts
	if len(mounts) == 0 {
		mounts = []string{"/"}
	}
	ttl := opts.GPUCacheTTL
	if ttl <= 0 {
		ttl = 3 * time.Second
	}
	collector := &Collector{
		root:     root,
		procRoot: filepath.Join(root, "proc"),
		sysRoot:  filepath.Join(root, "sys"),
		mounts:   append([]string(nil), mounts...),
		now:      now,
		gpu:      newGPUProbe(root, ttl, now),
	}
	for _, action := range opts.AllowPower {
		switch action {
		case "reboot":
			collector.power.Reboot = true
		case "shutdown":
			collector.power.Shutdown = true
		case "sleep":
			collector.power.Sleep = true
		}
	}
	return collector
}

// Collect собирает снимок метрик; отсутствующие датчики дают нули или nil.
func (c *Collector) Collect() proto.Metrics {
	now := c.now()
	result := proto.Metrics{
		TS:       now.Unix(),
		Hostname: readHostname(),
		OS:       readOSRelease(filepath.Join(c.root, "etc", "os-release")),
		Kernel:   readKernel(c.procRoot),
		Arch:     runtime.GOARCH,
		CPU:      c.collectCPU(),
		Disk:     DiskUsage(c.mounts[0]),
		Network:  c.collectNetwork(now),
		TempCPUC: ReadCPUTemp(c.sysRoot),
		GPU:      c.gpu.current(),
		Power:    c.power,
	}
	if uptime, err := ReadUptime(c.procRoot); err == nil {
		result.UptimeSec = uptime
	}
	if memory, err := ReadMemory(c.procRoot); err == nil {
		result.Memory = memory
	}
	return result
}

func (c *Collector) collectCPU() proto.CPU {
	cpu := proto.CPU{Cores: runtime.NumCPU()}
	if load1, load5, load15, err := ReadLoad(c.procRoot); err == nil {
		cpu.Load1, cpu.Load5, cpu.Load15 = load1, load5, load15
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	sample, err := ReadCPUStat(c.procRoot)
	if err != nil {
		return cpu
	}
	cpu.Percent = cpuPercent(c.prevCPU, c.hasCPU, sample)
	c.prevCPU = sample
	c.hasCPU = true
	return cpu
}

func (c *Collector) collectNetwork(now time.Time) proto.Network {
	network := proto.Network{Interfaces: []proto.Interface{}}
	interfaces, err := ReadNetDev(c.procRoot)
	if err != nil {
		return network
	}
	network.Interfaces = interfaces
	rx, tx := netTotals(interfaces)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hasNet {
		network.RxBps, network.TxBps = netRates(c.prevRx, c.prevTx, rx, tx, now.Sub(c.prevNetTime))
	}
	c.prevRx, c.prevTx = rx, tx
	c.prevNetTime = now
	c.hasNet = true
	return network
}

func readHostname() string {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		return "unknown"
	}
	return hostname
}

func readOSRelease(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "Linux"
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		value, ok := strings.CutPrefix(line, "PRETTY_NAME=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		value = strings.Trim(value, `"`)
		if value != "" {
			return value
		}
	}
	return "Linux"
}

func readKernel(procRoot string) string {
	data, err := os.ReadFile(filepath.Join(procRoot, "sys", "kernel", "osrelease"))
	if err != nil {
		return "unknown"
	}
	value := strings.TrimSpace(string(data))
	if value == "" {
		return "unknown"
	}
	return value
}
