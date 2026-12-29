package metrics

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"senator-connect/agent/internal/proto"
)

// ParseNvidiaSMI разбирает строку nvidia-smi --format=csv,noheader,nounits.
func ParseNvidiaSMI(output string) *proto.GPU {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 3 {
			return nil
		}
		name := strings.TrimSpace(parts[0])
		if name == "" {
			return nil
		}
		gpu := &proto.GPU{Name: name}
		if temp, ok := parseOptionalFloat(parts[1]); ok {
			gpu.TempC = &temp
		}
		if util, ok := parseOptionalFloat(parts[2]); ok {
			gpu.UtilPercent = &util
		}
		return gpu
	}
	return nil
}

func parseOptionalFloat(raw string) (float64, bool) {
	text := strings.TrimSpace(raw)
	if text == "" || strings.Contains(text, "N/A") {
		return 0, false
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, false
	}
	return value, true
}

type gpuProbe struct {
	root string
	ttl  time.Duration
	now  func() time.Time
	run  func(ctx context.Context) (string, error)
	mu   sync.Mutex
	// Поля ниже защищены mu.
	cached  *proto.GPU
	checked time.Time
	running bool
}

func newGPUProbe(root string, ttl time.Duration, now func() time.Time) *gpuProbe {
	return &gpuProbe{root: root, ttl: ttl, now: now, run: runNvidiaSMI}
}

func runNvidiaSMI(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "nvidia-smi",
		"--query-gpu=name,temperature.gpu,utilization.gpu",
		"--format=csv,noheader,nounits")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func (p *gpuProbe) current() *proto.GPU {
	if gpu := p.readAMD(); gpu != nil {
		return gpu
	}
	versionPath := filepath.Join(p.root, "proc", "driver", "nvidia", "version")
	if _, err := os.Stat(versionPath); err != nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cached != nil && p.now().Sub(p.checked) < p.ttl {
		return cloneGPU(p.cached)
	}
	if !p.running {
		p.running = true
		go p.refresh()
	}
	return cloneGPU(p.cached)
}

func (p *gpuProbe) refresh() {
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	output, err := p.run(ctx)
	var parsed *proto.GPU
	if err == nil {
		parsed = ParseNvidiaSMI(output)
	}
	p.mu.Lock()
	p.cached = parsed
	p.checked = p.now()
	p.running = false
	p.mu.Unlock()
}

func (p *gpuProbe) readAMD() *proto.GPU {
	busyFiles, _ := filepath.Glob(filepath.Join(p.root, "sys", "class", "drm", "card*", "device", "gpu_busy_percent"))
	for _, busyPath := range busyFiles {
		data, err := os.ReadFile(busyPath)
		if err != nil {
			continue
		}
		busy, err := strconv.ParseFloat(strings.TrimSpace(string(data)), 64)
		if err != nil {
			continue
		}
		gpu := &proto.GPU{Name: "AMD GPU", UtilPercent: &busy}
		deviceDir := filepath.Dir(busyPath)
		matches, _ := filepath.Glob(filepath.Join(deviceDir, "hwmon", "hwmon*", "temp1_input"))
		if len(matches) > 0 {
			if temp, err := readSensorTemp(matches[0]); err == nil {
				gpu.TempC = &temp
			}
		}
		return gpu
	}
	return nil
}

func cloneGPU(gpu *proto.GPU) *proto.GPU {
	if gpu == nil {
		return nil
	}
	clone := &proto.GPU{Name: gpu.Name}
	if gpu.TempC != nil {
		value := *gpu.TempC
		clone.TempC = &value
	}
	if gpu.UtilPercent != nil {
		value := *gpu.UtilPercent
		clone.UtilPercent = &value
	}
	return clone
}
