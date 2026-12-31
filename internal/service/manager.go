package service

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/peacedeath/nfqws-rework/internal/applog"
	"github.com/peacedeath/nfqws-rework/internal/config"
	"github.com/peacedeath/nfqws-rework/internal/nfqws"
	"github.com/peacedeath/nfqws-rework/internal/storage"
)

const (
	originalBinary = "/opt/usr/bin/nfqws2"
	// штатный watchdog оригинала; на время rework приостанавливается, при откате возвращается
	originalWatchdogInit = "/opt/etc/init.d/S99nfqws2-watchdog"
)

type Status struct {
	ServiceEnabled  bool   `json:"service_enabled"`
	ReworkRunning   bool   `json:"rework_running"`
	ReworkPID       int    `json:"rework_pid,omitempty"`
	OriginalRunning bool   `json:"original_running"`
	OriginalPID     int    `json:"original_pid,omitempty"`
	ActiveProfile   string `json:"active_profile"` // rework | original | none
	QueueNum        int    `json:"queue_num"`
	BinaryPath      string `json:"binary_path"`
	LastApply       string `json:"last_apply,omitempty"`
	LastError       string `json:"last_error,omitempty"`
	LastWatchdog    string `json:"last_watchdog,omitempty"`
	LastAutoPick    string `json:"last_auto_pick,omitempty"`
	UpdatedAt       string `json:"updated_at,omitempty"`
}

type ApplyResult struct {
	DryRun    bool              `json:"dry_run"`
	Build     nfqws.BuildResult `json:"build"`
	Simulated bool              `json:"simulated,omitempty"`
	Message   string            `json:"message"`
}

type Manager struct {
	store       *storage.Store
	log         *applog.Logger
	simulate    bool
	mu          sync.Mutex
	lastRestart time.Time
}

type WatchdogResult struct {
	Enabled bool   `json:"enabled"`
	OK      bool   `json:"ok"`
	Action  string `json:"action"` // none | restart-requested | start-requested | skipped
	Detail  string `json:"detail"`
}

func NewManager(store *storage.Store, log *applog.Logger, simulate bool) *Manager {
	if log == nil {
		log = applog.New("", 1024, 1)
	}
	return &Manager{store: store, log: log, simulate: simulate}
}

func (m *Manager) Log() *applog.Logger { return m.log }

// Status вычисляет живое состояние по pid-файлам, не доверяя state.json.
func (m *Manager) Status() Status {
	cfg, err := m.store.LoadConfig()
	st := Status{}
	if err == nil {
		st.ServiceEnabled = cfg.Service.Enabled
		st.QueueNum = cfg.Service.QueueNum
		st.BinaryPath = cfg.Service.BinaryPath
		if pid, err := ReadPIDFile(cfg.Service.PIDFile); err == nil {
			if ProcessMatches(pid, cfg.Service.BinaryPath) || ProcessMatches(pid, originalBinary) {
				st.ReworkRunning = true
				st.ReworkPID = pid
			}
		}
		if pid, err := ReadPIDFile(cfg.Paths.OriginalPIDFile); err == nil {
			if ProcessMatches(pid, originalBinary) || ProcessMatches(pid, cfg.Service.BinaryPath) {
				st.OriginalRunning = true
				st.OriginalPID = pid
			}
		}
	}
	switch {
	case st.ReworkRunning:
		st.ActiveProfile = "rework"
	case st.OriginalRunning:
		st.ActiveProfile = "original"
	default:
		st.ActiveProfile = "none"
	}
	if state, err := m.store.LoadState(); err == nil {
		st.LastApply = state.LastApply
		st.LastError = state.LastError
		st.LastWatchdog = state.LastWatchdog
		st.LastAutoPick = state.LastAutoPick
		if !state.UpdatedAt.IsZero() {
			st.UpdatedAt = state.UpdatedAt.UTC().Format(time.RFC3339)
		}
	}
	return st
}

// BuildPreview собирает профили без записи runtime-файлов и без перезапуска.
func (m *Manager) BuildPreview() (nfqws.BuildResult, error) {
	cfg, err := m.store.LoadConfig()
	if err != nil {
		return nfqws.BuildResult{}, err
	}
	catalog, err := m.store.LoadCatalog()
	if err != nil {
		return nfqws.BuildResult{}, err
	}
	sets, err := m.store.LoadSets()
	if err != nil {
		return nfqws.BuildResult{}, err
	}
	strategies, err := m.store.LoadStrategies()
	if err != nil {
		return nfqws.BuildResult{}, err
	}
	return nfqws.Build(cfg, catalog, sets, strategies)
}

// Apply собирает профили, пишет args/env и (если не dry-run) применяет сервис.
func (m *Manager) Apply(ctx context.Context, dryRun bool) (ApplyResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applyLocked(ctx, dryRun, "")
}

// applyLocked умеет подменять argsFile (для автоподбора): argsOverride != "".
func (m *Manager) applyLocked(ctx context.Context, dryRun bool, argsOverride string) (ApplyResult, error) {
	cfg, err := m.store.LoadConfig()
	if err != nil {
		return ApplyResult{}, err
	}
	res, err := m.BuildPreview()
	if err != nil {
		return ApplyResult{}, err
	}
	out := ApplyResult{DryRun: dryRun, Build: res}
	if dryRun {
		out.Message = "dry-run: runtime-файлы не записаны, сервис не тронут"
		return out, nil
	}

	argsFile := cfg.Paths.RuntimeArgsFile
	envFile := cfg.Paths.RuntimeEnvFile
	if argsOverride != "" {
		argsFile = argsOverride
	}
	if err := nfqws.WriteArgsFile(argsFile, res.Args[1:]); err != nil {
		m.setError(err)
		return out, err
	}
	if err := WriteEnvFile(envFile, cfg, argsFile); err != nil {
		m.setError(err)
		return out, err
	}
	if m.simulate {
		out.Simulated = true
		out.Message = "simulate: runtime-файлы записаны, init-скрипт не вызывался"
		m.log.Printf("apply (simulate): args=%s env=%s profiles=%d warnings=%d", argsFile, envFile, len(res.Profiles), len(res.Warnings))
		return out, nil
	}

	action := "restart"
	if !cfg.Service.Enabled {
		action = "stop"
	}
	outText, err := m.runInit(ctx, action)
	if err != nil {
		m.setError(err)
		m.log.Printf("apply failed (%s): %v: %s", action, err, outText)
		return out, err
	}
	// rework выключен: трафик не оставляем без обхода — возвращаем оригинал и его watchdog.
	if !cfg.Service.Enabled {
		msg, oerr := m.ensureOriginalRunning(ctx, cfg)
		if oerr != nil {
			m.setError(oerr)
			m.log.Printf("apply: возврат на оригинал не удался: %v", oerr)
			return out, oerr
		}
		if msg != "" {
			outText += "\n" + msg
		}
	}
	state, _ := m.store.LoadState()
	state.LastApply = time.Now().UTC().Format(time.RFC3339)
	state.LastError = ""
	_ = m.store.SaveState(state)
	m.log.Printf("apply ok: %s; profiles=%d warnings=%d", action, len(res.Profiles), len(res.Warnings))
	out.Message = strings.TrimSpace(outText)
	if out.Message == "" {
		out.Message = "применено"
	}
	return out, nil
}

func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out, err := m.runInit(ctx, "start")
	if err != nil {
		m.setError(err)
		m.log.Printf("start failed: %v: %s", err, out)
		return err
	}
	m.log.Printf("start ok: %s", strings.TrimSpace(out))
	m.clearError()
	return nil
}

func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out, err := m.runInit(ctx, "stop")
	if err != nil {
		m.setError(err)
		m.log.Printf("stop failed: %v: %s", err, out)
		return err
	}
	m.log.Printf("stop ok: %s", strings.TrimSpace(out))
	return nil
}

func (m *Manager) Restart(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out, err := m.runInit(ctx, "restart")
	if err != nil {
		m.setError(err)
		m.log.Printf("restart failed: %v: %s", err, out)
		return err
	}
	m.log.Printf("restart ok: %s", strings.TrimSpace(out))
	m.clearError()
	return nil
}

// SwitchToOriginal останавливает rework и запускает оригинальный S51nfqws2.
func (m *Manager) SwitchToOriginal(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg, err := m.store.LoadConfig()
	if err != nil {
		return err
	}
	var msgs []string
	if !m.simulate {
		// 1. Остановить rework (чистит свои цепочки и гасит процесс).
		if out, err := m.runInit(ctx, "stop"); err != nil {
			return fmt.Errorf("остановка rework: %w: %s", err, out)
		} else if strings.TrimSpace(out) != "" {
			msgs = append(msgs, strings.TrimSpace(out))
		}
		// 2. Снять флаг enabled, чтобы после ребута rework не перехватил сервис обратно.
	}
	cfg.Service.Enabled = false
	if err := m.store.SaveConfig(cfg); err != nil {
		return err
	}
	if !m.simulate {
		msg, err := m.ensureOriginalRunning(ctx, cfg)
		if err != nil {
			m.setError(err)
			return err
		}
		if msg != "" {
			msgs = append(msgs, msg)
		}
	}
	target := "original"
	if m.simulate {
		target = "none(simulate)"
	}
	state, _ := m.store.LoadState()
	state.ActiveProfile = target
	state.LastError = ""
	state.UpdatedAt = time.Now().UTC()
	_ = m.store.SaveState(state)
	m.log.Printf("switch -> original: %s", strings.Join(msgs, "; "))
	return nil
}

// SwitchToRework останавливает оригинал, ставит enabled и применяет конфиг rework.
func (m *Manager) SwitchToRework(ctx context.Context) (ApplyResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg, err := m.store.LoadConfig()
	if err != nil {
		return ApplyResult{}, err
	}
	// Сначала гасим оригинал, если он жив (S60 тоже это сделает, но делаем явно).
	if !m.simulate {
		if st := m.Status(); st.OriginalRunning {
			if out, err := runCommand(ctx, "/bin/sh", cfg.Paths.OriginalInit, "stop"); err != nil {
				m.log.Printf("switch: original stop предупреждение: %v: %s", err, out)
			}
		}
	}
	cfg.Service.Enabled = true
	if err := m.store.SaveConfig(cfg); err != nil {
		return ApplyResult{}, err
	}
	return m.applyLocked(ctx, false, "")
}

// ensureOriginalRunning поднимает S51nfqws2 (если он не активен) и возвращает
// штатный watchdog оригинала. Вызывается только после остановки rework.
func (m *Manager) ensureOriginalRunning(ctx context.Context, cfg config.Config) (string, error) {
	var msgs []string
	if st := m.Status(); !st.OriginalRunning {
		out, err := runCommand(ctx, "/bin/sh", cfg.Paths.OriginalInit, "start")
		if err != nil {
			return "", fmt.Errorf("запуск оригинала: %w: %s", err, out)
		}
		if s := strings.TrimSpace(out); s != "" {
			msgs = append(msgs, s)
		}
	}
	if _, err := os.Stat(originalWatchdogInit); err == nil {
		if out, err := runCommand(ctx, "/bin/sh", originalWatchdogInit, "start"); err != nil {
			// watchdog не критичен для связности — только предупреждаем в лог
			m.log.Printf("watchdog оригинала не запущен: %v: %s", err, strings.TrimSpace(out))
		}
	}
	return strings.Join(msgs, "; "), nil
}

// SetEnabled меняет флаг автозапуска/активности rework и применяет его.
func (m *Manager) SetEnabled(ctx context.Context, enabled bool) (ApplyResult, error) {
	return m.SwitchToReworkOrStop(ctx, enabled)
}

func (m *Manager) SwitchToReworkOrStop(ctx context.Context, enabled bool) (ApplyResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg, err := m.store.LoadConfig()
	if err != nil {
		return ApplyResult{}, err
	}
	cfg.Service.Enabled = enabled
	if err := m.store.SaveConfig(cfg); err != nil {
		return ApplyResult{}, err
	}
	if !enabled {
		if st := m.Status(); st.OriginalRunning && !st.ReworkRunning {
			return ApplyResult{Message: "rework выключен"}, nil
		}
	}
	return m.applyLocked(ctx, false, "")
}

func (m *Manager) setError(err error) {
	state, _ := m.store.LoadState()
	state.LastError = err.Error()
	state.UpdatedAt = time.Now().UTC()
	_ = m.store.SaveState(state)
}

func (m *Manager) clearError() {
	state, _ := m.store.LoadState()
	if state.LastError == "" {
		return
	}
	state.LastError = ""
	state.UpdatedAt = time.Now().UTC()
	_ = m.store.SaveState(state)
}

func (m *Manager) runInit(ctx context.Context, action string) (string, error) {
	cfg, err := m.store.LoadConfig()
	if err != nil {
		return "", err
	}
	if m.simulate {
		return "simulate", nil
	}
	return runCommand(ctx, "/bin/sh", cfg.Paths.InitScript, action)
}

func runCommand(ctx context.Context, name string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, name, args...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

// WriteEnvFile формирует service.env для init-скрипта (shell-совместимый).
func WriteEnvFile(path string, cfg config.Config, argsFile string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b := &strings.Builder{}
	fmt.Fprintf(b, "# generated by nfqws-rework at %s; do not edit\n", time.Now().UTC().Format(time.RFC3339))
	fmt.Fprintf(b, "SERVICE_ENABLED=%s\n", boolInt(cfg.Service.Enabled))
	fmt.Fprintf(b, "NFQWS_BIN=%s\n", shQuote(cfg.Service.BinaryPath))
	fmt.Fprintf(b, "PIDFILE=%s\n", shQuote(cfg.Service.PIDFile))
	fmt.Fprintf(b, "ORIGINAL_PIDFILE=%s\n", shQuote(cfg.Paths.OriginalPIDFile))
	fmt.Fprintf(b, "ORIGINAL_INIT=%s\n", shQuote(cfg.Paths.OriginalInit))
	fmt.Fprintf(b, "ARGS_FILE=%s\n", shQuote(argsFile))
	fmt.Fprintf(b, "ISP_INTERFACE=%s\n", shQuote(strings.Join(cfg.Network.Interfaces, " ")))
	fmt.Fprintf(b, "IPV6_ENABLED=%s\n", boolInt(cfg.Network.IPv6))
	fmt.Fprintf(b, "TCP_PORTS=%s\n", shQuote(config.PortsForIptables(cfg.Network.TCPPorts)))
	fmt.Fprintf(b, "UDP_PORTS=%s\n", shQuote(config.PortsForIptables(cfg.Network.UDPPorts)))
	fmt.Fprintf(b, "MARK_PROCESSED=%s\n", shQuote(cfg.Service.Mark))
	fmt.Fprintf(b, "MARK_EXCLUDE=%s\n", shQuote(cfg.Service.ExcludeMark))
	fmt.Fprintf(b, "NFQUEUE_NUM=%d\n", cfg.Service.QueueNum)
	fmt.Fprintf(b, "CHAIN_PREFIX=%s\n", shQuote(cfg.Service.ChainPrefix))
	fmt.Fprintf(b, "POLICY_NAME=%s\n", shQuote(cfg.Service.PolicyName))
	fmt.Fprintf(b, "POLICY_EXCLUDE=%s\n", boolInt(cfg.Service.PolicyExclude))
	fmt.Fprintf(b, "MAX_PKT_IN=%d\n", cfg.Network.MaxPktIn)
	fmt.Fprintf(b, "MAX_PKT_OUT_TCP=%d\n", cfg.Network.MaxPktOutTCP)
	fmt.Fprintf(b, "MAX_PKT_OUT_UDP=%d\n", cfg.Network.MaxPktOutUDP)
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return err
	}
	return nil
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func boolInt(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func Platform() string { return runtime.GOOS }

// ServiceActive сообщает, что rework реально запущен (используется автоподбором).
func (m *Manager) ServiceActive() bool {
	return m.Status().ReworkRunning
}

// ApplyCandidate временно запускает сервис с указанной стратегией для карточки setID,
// не изменяя sets.json. Используется автоподбором.
func (m *Manager) ApplyCandidate(ctx context.Context, setID, strategyID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg, err := m.store.LoadConfig()
	if err != nil {
		return err
	}
	catalog, err := m.store.LoadCatalog()
	if err != nil {
		return err
	}
	sets, err := m.store.LoadSets()
	if err != nil {
		return err
	}
	strategies, err := m.store.LoadStrategies()
	if err != nil {
		return err
	}
	found := false
	for i := range sets.Sets {
		if sets.Sets[i].ID == setID {
			if sets.Sets[i].StrategyOverride != nil {
				return fmt.Errorf("карточка %s: задан strategy_override, автоподбор неприменим", setID)
			}
			sets.Sets[i].StrategyID = strategyID
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("карточка %s не найдена", setID)
	}
	res, err := nfqws.Build(cfg, catalog, sets, strategies)
	if err != nil {
		return err
	}
	argsFile := filepath.Join(filepath.Dir(cfg.Paths.RuntimeArgsFile), "autopick.args")
	if err := nfqws.WriteArgsFile(argsFile, res.Args[1:]); err != nil {
		return err
	}
	if err := WriteEnvFile(cfg.Paths.RuntimeEnvFile, cfg, argsFile); err != nil {
		return err
	}
	if m.simulate {
		return nil
	}
	if out, err := m.runInit(ctx, "restart"); err != nil {
		return fmt.Errorf("restart: %w: %s", err, strings.TrimSpace(out))
	}
	return nil
}

// Restore возвращает штатный запуск после автоподбора.
func (m *Manager) Restore(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, err := m.applyLocked(ctx, false, "")
	return err
}

// WatchdogCheck выполняет одну проверку и при необходимости перезапуск.
func (m *Manager) WatchdogCheck(ctx context.Context) WatchdogResult {
	cfg, err := m.store.LoadConfig()
	if err != nil {
		return WatchdogResult{Action: "skipped", Detail: err.Error()}
	}
	res := WatchdogResult{Enabled: cfg.Watchdog.Enabled, OK: true, Action: "none"}
	if !cfg.Watchdog.Enabled || !cfg.Service.Enabled {
		res.Action = "skipped"
		res.Detail = "watchdog выключен или сервис не активен"
		return res
	}
	// Статус читаем под тем же mutex, что и apply: иначе watchdog может застать
	// середину restart (stop уже прошёл, start ещё нет) и запустить лишний рестарт.
	m.mu.Lock()
	st := m.Status()
	m.mu.Unlock()
	// При ServiceEnabled=true (в т.ч. сразу после загрузки роутера) активен должен быть
	// только rework. Если S99-watchdog оригинала успел поднять S51 до нас — это не
	// повод отступать, а повод вернуть rework. Откат на оригинал всегда выставляет
	// ServiceEnabled=false (SwitchToOriginal), и тогда watchdog молчит.
	var problems []string
	if st.ReworkRunning && st.OriginalRunning {
		problems = append(problems, "одновременно работают rework и оригинал")
	}
	if cfg.Watchdog.CheckProcess && !st.ReworkRunning {
		if st.OriginalRunning {
			problems = append(problems, "процесс rework не запущен (активен оригинал)")
		} else {
			problems = append(problems, "процесс rework не запущен")
		}
	}
	if cfg.Watchdog.CheckRules && st.ReworkRunning {
		if out, err := m.runInit(ctx, "check_rules"); err != nil {
			problems = append(problems, "правила iptables отсутствуют: "+strings.TrimSpace(out))
		}
	}
	if cfg.Watchdog.CheckConnectivity && st.ReworkRunning {
		if err := checkConnectivity(ctx, cfg.Watchdog.ConnectivityURL, 6*time.Second); err != nil {
			problems = append(problems, "нет связности: "+err.Error())
		}
	}
	now := time.Now()
	if len(problems) == 0 {
		res.Detail = "все проверки пройдены"
	} else {
		res.OK = false
		res.Detail = strings.Join(problems, "; ")
		if !cfg.Watchdog.RestartOnFail {
			res.Action = "none"
		} else if !m.lastRestart.IsZero() && now.Sub(m.lastRestart) < time.Duration(cfg.Watchdog.CooldownSec)*time.Second {
			res.Action = "skipped"
			res.Detail += "; cooldown"
		} else {
			res.Action = "restart-requested"
			m.lastRestart = now
			m.mu.Lock()
			_, applyErr := m.applyLocked(ctx, false, "")
			m.mu.Unlock()
			if applyErr != nil {
				res.Detail += "; перезапуск не удался: " + applyErr.Error()
				m.log.Printf("watchdog: restart failed: %v", applyErr)
			} else {
				res.Detail += "; сервис перезапущен"
				res.OK = true
				m.log.Printf("watchdog: restart ok (%s)", res.Detail)
			}
		}
	}
	state, _ := m.store.LoadState()
	state.LastWatchdog = now.UTC().Format(time.RFC3339) + " " + res.Action + ": " + res.Detail
	state.UpdatedAt = now.UTC()
	_ = m.store.SaveState(state)
	return res
}

func checkConnectivity(ctx context.Context, url string, timeout time.Duration) error {
	if strings.TrimSpace(url) == "" {
		return fmt.Errorf("connectivity_url пуст")
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: timeout, Transport: &http.Transport{DisableKeepAlives: true}}
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = resp.Body.Read(make([]byte, 512))
	if resp.StatusCode >= 500 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// RunWatchdogLoop крутит watchdog в фоне, подхватывая интервал из конфига на каждом тике.
func (m *Manager) RunWatchdogLoop(ctx context.Context) {
	last := time.Time{}
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cfg, err := m.store.LoadConfig()
			if err != nil || !cfg.Watchdog.Enabled {
				continue
			}
			interval := time.Duration(cfg.Watchdog.IntervalSec) * time.Second
			if interval < 5*time.Second {
				interval = 5 * time.Second
			}
			if !last.IsZero() && time.Since(last) < interval {
				continue
			}
			last = time.Now()
			cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
			m.WatchdogCheck(cctx)
			cancel()
		}
	}
}
