package metrics

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"senator-connect/agent/internal/proto"
)

// ReadNetDev читает счётчики /proc/net/dev, пропуская loopback.
func ReadNetDev(procRoot string) ([]proto.Interface, error) {
	data, err := os.ReadFile(filepath.Join(procRoot, "net", "dev"))
	if err != nil {
		return nil, fmt.Errorf("read net/dev: %w", err)
	}
	return parseNetDev(data)
}

func parseNetDev(data []byte) ([]proto.Interface, error) {
	interfaces := make([]proto.Interface, 0)
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		fields := strings.Fields(rest)
		if len(fields) < 9 {
			return nil, fmt.Errorf("net/dev: short line for %q", name)
		}
		if name == "lo" {
			continue
		}
		rx, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("net/dev: bad rx for %q", name)
		}
		tx, err := strconv.ParseUint(fields[8], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("net/dev: bad tx for %q", name)
		}
		interfaces = append(interfaces, proto.Interface{Name: name, RxBytes: rx, TxBytes: tx})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan net/dev: %w", err)
	}
	return interfaces, nil
}

func netTotals(interfaces []proto.Interface) (rx, tx uint64) {
	for _, iface := range interfaces {
		rx += iface.RxBytes
		tx += iface.TxBytes
	}
	return rx, tx
}

// netRates считает байты в секунду по разнице счётчиков; при сбросе
// счётчика или нулевом интервале возвращает 0.
func netRates(prevRx, prevTx, curRx, curTx uint64, elapsed time.Duration) (float64, float64) {
	seconds := elapsed.Seconds()
	if seconds <= 0 || curRx < prevRx || curTx < prevTx {
		return 0, 0
	}
	return float64(curRx-prevRx) / seconds, float64(curTx-prevTx) / seconds
}
