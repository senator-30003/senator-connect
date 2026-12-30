package metrics

import (
	"syscall"

	"senator-connect/agent/internal/proto"
)

// DiskUsage возвращает заполнение файловой системы через statfs.
func DiskUsage(path string) proto.Disk {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return proto.Disk{Path: path}
	}
	blockSize := uint64(stat.Bsize)
	blocks := stat.Blocks
	bfree := stat.Bfree
	bavail := stat.Bavail
	if bavail > blocks {
		bavail = blocks
	}
	usedBlocks := uint64(0)
	if blocks > bfree {
		usedBlocks = blocks - bfree
	}
	return proto.Disk{
		Path:    path,
		Total:   blocks * blockSize,
		Used:    usedBlocks * blockSize,
		Percent: diskPercent(usedBlocks, bavail),
	}
}

func diskPercent(usedBlocks, availBlocks uint64) float64 {
	total := usedBlocks + availBlocks
	if total == 0 {
		return 0
	}
	value := 100 * float64(usedBlocks) / float64(total)
	return clampPercent(value)
}
