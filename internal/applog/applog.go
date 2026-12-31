package applog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Logger пишет журнал приложения с ротацией и хранит хвост в памяти для веб-морды.
type Logger struct {
	mu       sync.Mutex
	path     string
	maxSize  int64
	maxFiles int
	buf      []string
	bufMax   int
}

func New(path string, maxSizeKB, maxFiles int) *Logger {
	if maxFiles < 1 {
		maxFiles = 1
	}
	if maxSizeKB < 1 {
		maxSizeKB = 1024
	}
	return &Logger{path: path, maxSize: int64(maxSizeKB) * 1024, maxFiles: maxFiles, bufMax: 500}
}

func (l *Logger) Printf(format string, args ...any) {
	line := time.Now().Format("2006-01-02 15:04:05") + " " + fmt.Sprintf(format, args...)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf = append(l.buf, line)
	if len(l.buf) > l.bufMax {
		l.buf = l.buf[len(l.buf)-l.bufMax:]
	}
	if l.path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return
	}
	if fi, err := os.Stat(l.path); err == nil && fi.Size() > l.maxSize {
		l.rotateLocked()
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line + "\n")
	_ = f.Close()
}

func (l *Logger) rotateLocked() {
	for i := l.maxFiles - 1; i >= 1; i-- {
		old := fmt.Sprintf("%s.%d", l.path, i)
		next := fmt.Sprintf("%s.%d", l.path, i+1)
		_ = os.Remove(next)
		_ = os.Rename(old, next)
	}
	_ = os.Remove(l.path + ".1")
	_ = os.Rename(l.path, l.path+".1")
}

// Tail возвращает последние n строк из памяти (или из файла, если памяти не хватает).
func (l *Logger) Tail(n int) []string {
	if n <= 0 {
		n = 200
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.buf
	if l.path != "" {
		if data, err := os.ReadFile(l.path); err == nil {
			lines := splitTail(string(data), n)
			if len(lines) > 0 {
				out = lines
			}
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	res := make([]string, len(out))
	copy(res, out)
	return res
}

func splitTail(s string, n int) []string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}
