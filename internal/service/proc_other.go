//go:build !linux

package service

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

func ReadPIDFile(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return 0, errors.New("bad pidfile")
	}
	return pid, nil
}

// На не-Linux платформах сервис не запускается: считаем, что процесс не наш.
func ProcessMatches(pid int, binary string) bool { return false }

func ProcessAlive(pid int) bool { return false }
