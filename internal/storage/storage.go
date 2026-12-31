package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/peacedeath/nfqws-rework/internal/config"
)

const maxBackupsPerFile = 20

type Store struct {
	mu   sync.Mutex
	base string
	now  func() time.Time
}

func New(base string) *Store { return &Store{base: base, now: time.Now} }

func (s *Store) Base() string { return s.base }

func (s *Store) EnsureLayout() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dirs := []string{
		s.base,
		filepath.Join(s.base, "lists"),
		filepath.Join(s.base, "runtime"),
		filepath.Join(s.base, "backups"),
		filepath.Join(s.base, "staging"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) path(name string) string { return filepath.Join(s.base, filepath.FromSlash(name)) }

func (s *Store) loadLocked(name string, v any) error {
	b, err := os.ReadFile(s.path(name))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// saveLocked атомарно пишет JSON и делает бэкап предыдущей версии.
func (s *Store) saveLocked(name string, v any) error {
	if err := os.MkdirAll(filepath.Dir(s.path(name)), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')

	if old, err := os.ReadFile(s.path(name)); err == nil {
		if err := s.backupLocked(name, old); err != nil {
			return fmt.Errorf("backup %s: %w", name, err)
		}
	}

	tmp, err := os.CreateTemp(filepath.Dir(s.path(name)), sanitizeFileName(name)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	_ = os.Chmod(tmpName, 0o644)
	if err := os.Rename(tmpName, s.path(name)); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

func (s *Store) backupLocked(name string, data []byte) error {
	backups := filepath.Join(s.base, "backups")
	if err := os.MkdirAll(backups, 0o755); err != nil {
		return err
	}
	stamp := s.now().UTC().Format("20060102-150405.000")
	base := sanitizeFileName(name)
	dst := filepath.Join(backups, base+"."+stamp+".bak")
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return err
	}
	// Оставляем только последние maxBackupsPerFile копий этого файла.
	entries, err := os.ReadDir(backups)
	if err != nil {
		return nil
	}
	var mine []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), base+".") && strings.HasSuffix(e.Name(), ".bak") {
			mine = append(mine, e.Name())
		}
	}
	sort.Strings(mine)
	if len(mine) > maxBackupsPerFile {
		for _, old := range mine[:len(mine)-maxBackupsPerFile] {
			_ = os.Remove(filepath.Join(backups, old))
		}
	}
	return nil
}

func sanitizeFileName(name string) string {
	return strings.NewReplacer("/", "_", "\\", "_").Replace(name)
}

func (s *Store) LoadConfig() (config.Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var c config.Config
	err := s.loadLocked("config.json", &c)
	if errors.Is(err, os.ErrNotExist) {
		c = config.DefaultConfig()
		if err := s.saveLocked("config.json", c); err != nil {
			return c, err
		}
		return c, nil
	}
	if err != nil {
		return c, err
	}
	// Дозаполняем поля, появившиеся в новых версиях, не перетирая пользовательские.
	config.NormalizeConfig(&c)
	return c, nil
}

func (s *Store) SaveConfig(c config.Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked("config.json", c)
}

func (s *Store) LoadCatalog() (config.Catalog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var c config.Catalog
	err := s.loadLocked("catalog.json", &c)
	if errors.Is(err, os.ErrNotExist) {
		c = config.DefaultCatalog()
		if err := s.saveLocked("catalog.json", c); err != nil {
			return c, err
		}
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if nc, changed := config.UpgradeCatalog(c); changed {
		c = nc
		if err := s.saveLocked("catalog.json", c); err != nil {
			return c, err
		}
	}
	return c, nil
}

func (s *Store) SaveCatalog(c config.Catalog) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked("catalog.json", c)
}

func (s *Store) LoadSets() (config.SetsFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var v config.SetsFile
	err := s.loadLocked("sets.json", &v)
	if errors.Is(err, os.ErrNotExist) {
		v = config.DefaultSets()
		if err := s.saveLocked("sets.json", v); err != nil {
			return v, err
		}
		return v, nil
	}
	return v, err
}

func (s *Store) SaveSets(v config.SetsFile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked("sets.json", v)
}

func (s *Store) LoadStrategies() (config.StrategiesFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var v config.StrategiesFile
	err := s.loadLocked("strategies.json", &v)
	if errors.Is(err, os.ErrNotExist) {
		v = config.DefaultStrategies()
		if err := s.saveLocked("strategies.json", v); err != nil {
			return v, err
		}
		return v, nil
	}
	return v, err
}

func (s *Store) SaveStrategies(v config.StrategiesFile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked("strategies.json", v)
}

func (s *Store) LoadState() (config.RuntimeState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var v config.RuntimeState
	err := s.loadLocked("runtime/state.json", &v)
	if errors.Is(err, os.ErrNotExist) {
		return config.RuntimeState{}, nil
	}
	return v, err
}

func (s *Store) SaveState(v config.RuntimeState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// State — эфемерный файл, без бэкапов и шума в backups/.
	if err := os.MkdirAll(filepath.Dir(s.path("runtime/state.json")), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path("runtime/state.json")), "state.tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	tmp.Close()
	_ = os.Chmod(name, 0o644)
	if err := os.Rename(name, s.path("runtime/state.json")); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// SaveJSONAtomic — атомарная запись произвольного JSON (история автоподбора и т.п.).
func (s *Store) SaveJSONAtomic(name string, v any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked(name, v)
}

func (s *Store) LoadJSON(name string, v any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked(name, v)
}

// BackupList возвращает имена бэкапов для файла (новые первыми).
func (s *Store) BackupList(name string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	backups := filepath.Join(s.base, "backups")
	entries, err := os.ReadDir(backups)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	base := sanitizeFileName(name)
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), base+".") && strings.HasSuffix(e.Name(), ".bak") {
			out = append(out, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out, nil
}

// RestoreBackup восстанавливает файл из бэкапа, предварительно сохранив текущий.
func (s *Store) RestoreBackup(name, backup string) error {
	if strings.ContainsAny(backup, `/\`) || !strings.HasSuffix(backup, ".bak") {
		return fmt.Errorf("некорректное имя бэкапа")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(filepath.Join(s.base, "backups", backup))
	if err != nil {
		return err
	}
	var probe any
	if err := json.Unmarshal(data, &probe); err != nil {
		return fmt.Errorf("бэкап не является корректным JSON: %w", err)
	}
	if cur, err := os.ReadFile(s.path(name)); err == nil {
		if err := s.backupLocked(name, cur); err != nil {
			return err
		}
	}
	return os.WriteFile(s.path(name), data, 0o644)
}
