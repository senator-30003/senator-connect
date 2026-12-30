package metrics

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type cpuSample struct {
	total uint64
	idle  uint64
}

// ReadCPUStat читает строку "cpu " из /proc/stat.
func ReadCPUStat(procRoot string) (cpuSample, error) {
	data, err := os.ReadFile(filepath.Join(procRoot, "stat"))
	if err != nil {
		return cpuSample{}, fmt.Errorf("read stat: %w", err)
	}
	return parseCPUStat(data)
}

func parseCPUStat(data []byte) (cpuSample, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, "cpu "))
		if len(fields) < 4 {
			return cpuSample{}, fmt.Errorf("stat: short cpu line")
		}
		var values [8]uint64
		for i := 0; i < len(fields) && i < len(values); i++ {
			value, err := strconv.ParseUint(fields[i], 10, 64)
			if err != nil {
				return cpuSample{}, fmt.Errorf("stat: bad cpu field: %w", err)
			}
			values[i] = value
		}
		var total uint64
		for _, value := range values {
			total += value
		}
		return cpuSample{total: total, idle: values[3] + values[4]}, nil
	}
	if err := scanner.Err(); err != nil {
		return cpuSample{}, fmt.Errorf("scan stat: %w", err)
	}
	return cpuSample{}, fmt.Errorf("stat: cpu line not found")
}

// cpuPercent считает загрузку по двум снимкам; для первого снимка —
// среднее с загрузки системы.
func cpuPercent(prev cpuSample, hasPrev bool, cur cpuSample) float64 {
	if cur.total == 0 {
		return 0
	}
	if !hasPrev || cur.total <= prev.total {
		return clampPercent(100 * float64(cur.total-cur.idle) / float64(cur.total))
	}
	deltaTotal := cur.total - prev.total
	var deltaIdle uint64
	if cur.idle > prev.idle {
		deltaIdle = cur.idle - prev.idle
	}
	if deltaIdle > deltaTotal {
		deltaIdle = deltaTotal
	}
	return clampPercent(100 * float64(deltaTotal-deltaIdle) / float64(deltaTotal))
}

func clampPercent(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}

// ReadLoad читает load1/5/15 из /proc/loadavg.
func ReadLoad(procRoot string) (float64, float64, float64, error) {
	data, err := os.ReadFile(filepath.Join(procRoot, "loadavg"))
	if err != nil {
		return 0, 0, 0, fmt.Errorf("read loadavg: %w", err)
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return 0, 0, 0, fmt.Errorf("loadavg: short line")
	}
	var loads [3]float64
	for i := range loads {
		value, err := strconv.ParseFloat(fields[i], 64)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("loadavg: %w", err)
		}
		loads[i] = value
	}
	return loads[0], loads[1], loads[2], nil
}

// ReadUptime читает секунды аптайма из /proc/uptime.
func ReadUptime(procRoot string) (uint64, error) {
	data, err := os.ReadFile(filepath.Join(procRoot, "uptime"))
	if err != nil {
		return 0, fmt.Errorf("read uptime: %w", err)
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, fmt.Errorf("uptime: empty")
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || seconds < 0 {
		return 0, fmt.Errorf("uptime: bad value")
	}
	return uint64(seconds), nil
}
