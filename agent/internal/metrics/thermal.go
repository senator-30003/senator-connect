package metrics

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var cpuThermalTypes = []string{"x86_pkg_temp", "coretemp", "k10temp", "acpitz"}

const unknownThermalScore = 99

type tempCandidate struct {
	temp  float64
	score int
}

// ReadCPUTemp возвращает температуру CPU в °C или nil, если датчиков нет.
func ReadCPUTemp(sysRoot string) *float64 {
	candidates := readThermalZones(sysRoot)
	if temp := pickCPUTemp(candidates); temp != nil {
		return temp
	}
	return readHwmonTemp(sysRoot)
}

func readThermalZones(sysRoot string) []tempCandidate {
	zones, _ := filepath.Glob(filepath.Join(sysRoot, "class", "thermal", "thermal_zone*"))
	candidates := make([]tempCandidate, 0, len(zones))
	for _, zone := range zones {
		temp, err := readSensorTemp(filepath.Join(zone, "temp"))
		if err != nil {
			continue
		}
		score := unknownThermalScore
		zoneType, err := os.ReadFile(filepath.Join(zone, "type"))
		if err == nil {
			score = thermalTypeScore(string(zoneType))
		}
		candidates = append(candidates, tempCandidate{temp: temp, score: score})
	}
	return candidates
}

// thermalTypeScore возвращает позицию типа в списке приоритетов: чем меньше,
// тем предпочтительнее датчик; неизвестные типы идут последними.
func thermalTypeScore(zoneType string) int {
	lower := strings.ToLower(strings.TrimSpace(zoneType))
	for rank, preferred := range cpuThermalTypes {
		if lower == preferred || strings.Contains(lower, preferred) {
			return rank
		}
	}
	return unknownThermalScore
}

func pickCPUTemp(candidates []tempCandidate) *float64 {
	var best *tempCandidate
	for i := range candidates {
		candidate := &candidates[i]
		if best == nil || candidate.score < best.score ||
			(candidate.score == best.score && candidate.temp > best.temp) {
			best = candidate
		}
	}
	if best == nil {
		return nil
	}
	value := best.temp
	return &value
}

func readHwmonTemp(sysRoot string) *float64 {
	inputs, _ := filepath.Glob(filepath.Join(sysRoot, "class", "hwmon", "hwmon*", "temp*_input"))
	var best *float64
	for _, path := range inputs {
		temp, err := readSensorTemp(path)
		if err != nil {
			continue
		}
		if best == nil || temp > *best {
			value := temp
			best = &value
		}
	}
	return best
}

// readSensorTemp переводит миллиградусы (или градусы) в °C и отбрасывает
// значения вне правдоподобного диапазона -40..150.
func readSensorTemp(path string) (float64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	raw, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return 0, err
	}
	temp := float64(raw) / 1000
	if raw >= -200 && raw <= 200 {
		temp = float64(raw)
	}
	if temp < -40 || temp > 150 {
		return 0, strconv.ErrRange
	}
	return temp, nil
}
