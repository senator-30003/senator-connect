package pairing

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

const DefaultWatchInterval = 200 * time.Millisecond

// WatchCodeFile следит за файлом, который пишет CLI `pair`, и активирует
// код в менеджере. Самостоятельно удаляет файл, когда код использован,
// истёк, исчерпан или отменён.
func WatchCodeFile(ctx context.Context, m *Manager, path string, interval time.Duration,
	logf func(format string, args ...any)) {
	if interval <= 0 {
		interval = DefaultWatchInterval
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	loadedKey := ""
	lastErr := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			loadedKey, lastErr = syncCodeFile(m, path, loadedKey, lastErr, logf)
		}
	}
}

func syncCodeFile(m *Manager, path, loadedKey, lastErr string,
	logf func(format string, args ...any)) (string, string) {
	file, err := ReadCodeFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if loadedKey != "" {
				m.Invalidate()
			}
			return "", ""
		}
		if msg := err.Error(); msg != lastErr {
			logf("pair code file: %v", err)
			lastErr = msg
		}
		return loadedKey, lastErr
	}
	key := fmt.Sprintf("%s:%d", file.Hash, file.ExpiresAt)
	if key != loadedKey {
		if err := m.Activate(file.Hash, time.Unix(file.ExpiresAt, 0)); err != nil {
			logf("pairing code rejected: %v", err)
			m.Invalidate()
			return key, ""
		}
		logf("pairing code active until %s", time.Unix(file.ExpiresAt, 0).Format(time.RFC3339))
		loadedKey = key
	}
	switch m.State() {
	case StatePaired, StateExhausted, StateExpired, StateIdle:
		if loadedKey != "" {
			if err := RemoveCodeFile(path); err != nil {
				logf("%v", err)
			}
			if m.State() == StateIdle {
				m.Invalidate()
			}
			return "", ""
		}
	}
	return loadedKey, lastErr
}
