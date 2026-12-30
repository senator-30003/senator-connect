package metrics

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"senator-connect/agent/internal/proto"
)

// ReadMemory читает /proc/meminfo и возвращает объёмы в байтах.
func ReadMemory(procRoot string) (proto.Memory, error) {
	data, err := os.ReadFile(filepath.Join(procRoot, "meminfo"))
	if err != nil {
		return proto.Memory{}, fmt.Errorf("read meminfo: %w", err)
	}
	return parseMeminfo(data)
}

func parseMeminfo(data []byte) (proto.Memory, error) {
	values := make(map[string]uint64)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		value, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return proto.Memory{}, fmt.Errorf("meminfo: bad value for %s", key)
		}
		if len(fields) >= 2 && fields[1] == "kB" {
			value *= 1024
		}
		values[key] = value
	}
	if err := scanner.Err(); err != nil {
		return proto.Memory{}, fmt.Errorf("scan meminfo: %w", err)
	}
	total, ok := values["MemTotal"]
	if !ok {
		return proto.Memory{}, fmt.Errorf("meminfo: MemTotal not found")
	}
	available, ok := values["MemAvailable"]
	if !ok {
		available = values["MemFree"] + values["Buffers"] + values["Cached"]
	}
	if available > total {
		available = total
	}
	swapTotal := values["SwapTotal"]
	swapFree := values["SwapFree"]
	if swapFree > swapTotal {
		swapFree = swapTotal
	}
	return proto.Memory{
		Total:     total,
		Used:      total - available,
		Available: available,
		SwapTotal: swapTotal,
		SwapUsed:  swapTotal - swapFree,
	}, nil
}
