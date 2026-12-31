//go:build linux

package service

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// ReadPIDFile читает pid из файла; ошибка, если файла нет или содержимое не число.
func ReadPIDFile(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	s := strings.TrimSpace(string(b))
	pid, err := strconv.Atoi(s)
	if err != nil || pid <= 0 {
		return 0, errors.New("bad pidfile")
	}
	return pid, nil
}

// ProcessMatches проверяет, что процесс с pid жив и его argv[0] равен binary.
// Это отсекает переиспользованные pid и чужие процессы.
func ProcessMatches(pid int, binary string) bool {
	if pid <= 0 || binary == "" {
		return false
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil || len(data) == 0 {
		return false
	}
	argv0 := string(data)
	if i := strings.IndexByte(argv0, 0); i >= 0 {
		argv0 = argv0[:i]
	}
	return argv0 == binary
}

// ProcessAlive — грубая проверка существования процесса.
func ProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	return err == nil && len(data) > 0
}
