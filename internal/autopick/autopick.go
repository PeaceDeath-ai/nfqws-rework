package autopick

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/peacedeath/nfqws-rework/internal/applog"
	"github.com/peacedeath/nfqws-rework/internal/config"
	"github.com/peacedeath/nfqws-rework/internal/storage"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

const maxHistory = 20

type CandidateResult struct {
	StrategyID string `json:"strategy_id"`
	Name       string `json:"name"`
	OK         bool   `json:"ok"`
	Detail     string `json:"detail"`
	LatencyMS  int64  `json:"latency_ms"`
	StatusCode int    `json:"status_code,omitempty"`
	Passed     int    `json:"passed"`
	Total      int    `json:"total"`
}

type Run struct {
	ID           string            `json:"id"`
	SetID        string            `json:"set_id"`
	StartedAt    string            `json:"started_at"`
	FinishedAt   string            `json:"finished_at,omitempty"`
	Status       string            `json:"status"` // ok | failed | error
	BestStrategy string            `json:"best_strategy,omitempty"`
	Message      string            `json:"message,omitempty"`
	Candidates   []CandidateResult `json:"candidates"`
}

type History struct {
	Runs []Run `json:"runs"`
}

// Runner — узкий интерфейс к Manager: временно запустить сервис с стратегией
// и вернуть штатное состояние.
type Runner interface {
	ApplyCandidate(ctx context.Context, setID, strategyID string) error
	Restore(ctx context.Context) error
	ServiceActive() bool
}

type Picker struct {
	store *storage.Store
	log   *applog.Logger
	run   Runner
	mu    sync.Mutex
}

func New(store *storage.Store, log *applog.Logger, run Runner) *Picker {
	return &Picker{store: store, log: log, run: run}
}

func (p *Picker) History() (History, error) {
	var h History
	err := p.store.LoadJSON("autopick.json", &h)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return History{}, nil
		}
		return h, err
	}
	return h, nil
}

func (p *Picker) appendRun(r Run) {
	h, _ := p.History()
	h.Runs = append(h.Runs, r)
	if len(h.Runs) > maxHistory {
		h.Runs = h.Runs[len(h.Runs)-maxHistory:]
	}
	if err := p.store.SaveJSONAtomic("autopick.json", h); err != nil && p.log != nil {
		p.log.Printf("autopick: save history: %v", err)
	}
}

// Run подбирает стратегию для карточки setID.
func (p *Picker) Run(ctx context.Context, setID string) (Run, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	run := Run{
		ID:        time.Now().UTC().Format("20060102-150405"),
		SetID:     setID,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
		Status:    "error",
	}
	fail := func(err error) (Run, error) {
		run.Message = err.Error()
		run.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		p.appendRun(run)
		if p.log != nil {
			p.log.Printf("autopick %s: error: %v", setID, err)
		}
		return run, err
	}

	cfg, err := p.store.LoadConfig()
	if err != nil {
		return fail(err)
	}
	if !cfg.AutoPick.Enabled {
		return fail(errors.New("автоподбор выключен в настройках (auto_pick.enabled=false)"))
	}
	if p.run == nil || !p.run.ServiceActive() {
		return fail(errors.New("сервис rework не активен: сначала переключите управление на rework"))
	}

	sets, err := p.store.LoadSets()
	if err != nil {
		return fail(err)
	}
	strategies, err := p.store.LoadStrategies()
	if err != nil {
		return fail(err)
	}
	catalog, err := p.store.LoadCatalog()
	if err != nil {
		return fail(err)
	}

	var set config.Set
	found := false
	for _, s := range sets.Sets {
		if s.ID == setID {
			set, found = s, true
			break
		}
	}
	if !found {
		return fail(fmt.Errorf("карточка %q не найдена", setID))
	}
	for _, ex := range cfg.AutoPick.ExcludeSets {
		if strings.TrimSpace(ex) == setID {
			return fail(fmt.Errorf("автоподбор запрещён для карточки %q (auto_pick.exclude_sets)", setID))
		}
	}
	if set.StrategyOverride != nil {
		return fail(errors.New("у карточки задана ручная стратегия (strategy_override) — автоподбор неприменим"))
	}

	proto := ""
	if len(set.Protocols) > 0 {
		proto = set.Protocols[0]
	} else {
		for _, s := range strategies.Strategies {
			if s.ID == set.StrategyID {
				proto = s.Type
				break
			}
		}
	}
	if proto != "tcp" && proto != "quic" {
		return fail(fmt.Errorf("автоподбор поддерживается только для tcp и quic (у карточки %q)", proto))
	}

	targets := probeTargets(set, catalog)
	if len(targets) == 0 {
		return fail(errors.New("у карточки нет доменов-целей: пробу не по чему делать (подсети/IP не подходят для HTTPS-пробы)"))
	}

	allowed := map[string]bool{}
	for _, id := range cfg.AutoPick.Candidates {
		allowed[id] = true
	}
	var candidates []config.Strategy
	for _, s := range strategies.Strategies {
		if s.Type != proto {
			continue
		}
		if len(allowed) > 0 && !allowed[s.ID] {
			continue
		}
		candidates = append(candidates, s)
	}
	if len(candidates) == 0 {
		return fail(fmt.Errorf("нет стратегий типа %s для перебора", proto))
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].ID == set.StrategyID })

	timeout := time.Duration(cfg.AutoPick.ProbeTimeout) * time.Second
	if timeout <= 0 {
		timeout = 8 * time.Second
	}

	// При любом исходе возвращаем штатный запуск сервиса.
	defer func() {
		rctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if err := p.run.Restore(rctx); err != nil && p.log != nil {
			p.log.Printf("autopick %s: restore: %v", setID, err)
		}
	}()

	best := -1
	for _, cand := range candidates {
		if err := ctx.Err(); err != nil {
			run.Message = "прервано: " + err.Error()
			break
		}
		cr := CandidateResult{StrategyID: cand.ID, Name: cand.Name, Total: len(targets)}
		if err := p.run.ApplyCandidate(ctx, setID, cand.ID); err != nil {
			cr.Detail = "запуск: " + err.Error()
			run.Candidates = append(run.Candidates, cr)
			if p.log != nil {
				p.log.Printf("autopick %s: candidate %s apply: %v", setID, cand.ID, err)
			}
			continue
		}
		res := probe(ctx, proto, targets, timeout)
		cr.OK = res.ok
		cr.Detail = res.detail
		cr.LatencyMS = res.latencyMS
		cr.StatusCode = res.statusCode
		cr.Passed = res.passed
		run.Candidates = append(run.Candidates, cr)
		if p.log != nil {
			p.log.Printf("autopick %s: candidate %s ok=%v passed=%d/%d latency=%dms %s", setID, cand.ID, cr.OK, cr.Passed, cr.Total, cr.LatencyMS, cr.Detail)
		}
		if cr.OK && (best == -1 || cr.LatencyMS < run.Candidates[best].LatencyMS) {
			best = len(run.Candidates) - 1
		}
	}

	run.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	if best >= 0 {
		winner := run.Candidates[best]
		run.Status = "ok"
		run.BestStrategy = winner.StrategyID
		run.Message = fmt.Sprintf("выбрана %s: %d/%d целей, %d мс", winner.StrategyID, winner.Passed, winner.Total, winner.LatencyMS)
		// Сохраняем победителя в карточку.
		for i := range sets.Sets {
			if sets.Sets[i].ID == setID {
				sets.Sets[i].StrategyID = winner.StrategyID
				sets.Sets[i].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
				break
			}
		}
		if err := p.store.SaveSets(sets); err != nil {
			run.Message += "; не удалось сохранить карточку: " + err.Error()
			run.Status = "failed"
		}
	} else {
		run.Status = "failed"
		run.Message = "ни одна стратегия не прошла пробу; исходная стратегия сохранена"
	}
	p.appendRun(run)
	return run, nil
}

type probeResult struct {
	ok         bool
	detail     string
	latencyMS  int64
	statusCode int
	passed     int
}

// probeTargets — домены карточки (каталог + ручные), без исключений; до 3 штук.
func probeTargets(set config.Set, catalog config.Catalog) []string {
	exc := map[string]bool{}
	for _, e := range set.Excludes {
		if e != "" {
			exc[strings.ToLower(strings.TrimSpace(e))] = true
		}
	}
	catByID := map[string]config.CatalogItem{}
	for _, it := range catalog.Items {
		catByID[it.ID] = it
	}
	seen := map[string]bool{}
	var out []string
	add := func(d string) {
		d = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(d), "*.")))
		if d == "" || seen[d] || exc[d] || strings.ContainsAny(d, " :/") {
			return
		}
		seen[d] = true
		out = append(out, d)
	}
	for _, d := range set.Domains {
		add(d)
	}
	for _, id := range set.CatalogIDs {
		if it, ok := catByID[id]; ok {
			for _, d := range it.Domains {
				add(d)
			}
		}
	}
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

func probe(ctx context.Context, proto string, targets []string, timeout time.Duration) probeResult {
	var totalNS int64
	var lastStatus int
	var lastErr error
	passed := 0
	for _, host := range targets {
		url := "https://" + host + "/"
		start := time.Now()
		status, err := probeOne(ctx, proto, url, timeout)
		if err != nil {
			lastErr = err
			continue
		}
		passed++
		totalNS += time.Since(start).Nanoseconds()
		lastStatus = status
	}
	res := probeResult{passed: passed, statusCode: lastStatus}
	switch {
	case passed == 0:
		res.ok = false
		res.detail = "нет ответа: " + errText(lastErr)
	case passed*2 > len(targets):
		res.ok = true
		res.latencyMS = (totalNS / int64(passed)) / int64(time.Millisecond)
		res.detail = fmt.Sprintf("%d/%d целей, HTTP %d", passed, len(targets), lastStatus)
	default:
		res.ok = false
		res.latencyMS = (totalNS / int64(passed)) / int64(time.Millisecond)
		res.detail = fmt.Sprintf("%d/%d целей (мало)", passed, len(targets))
	}
	return res
}

func errText(err error) string {
	if err == nil {
		return "таймаут или отказ"
	}
	s := err.Error()
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

func probeOne(ctx context.Context, proto, url string, timeout time.Duration) (int, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	var client *http.Client
	var closeFn func()
	switch proto {
	case "tcp":
		tr := &http.Transport{
			DisableKeepAlives:     true,
			ForceAttemptHTTP2:     true,
			TLSClientConfig:       tlsCfg,
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
		}
		client = &http.Client{Transport: tr, Timeout: timeout}
		closeFn = tr.CloseIdleConnections
	case "quic":
		tr := &http3.Transport{
			TLSClientConfig: tlsCfg,
			QUICConfig:      &quic.Config{HandshakeIdleTimeout: timeout, MaxIdleTimeout: timeout},
		}
		client = &http.Client{Transport: tr, Timeout: timeout}
		closeFn = func() { _ = tr.Close() }
	default:
		return 0, fmt.Errorf("проба для протокола %s не поддерживается", proto)
	}
	defer closeFn()

	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (nfqws-rework probe)")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, nil
}
