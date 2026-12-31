package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/peacedeath/nfqws-rework/internal/config"
	"github.com/peacedeath/nfqws-rework/internal/service"
	"github.com/peacedeath/nfqws-rework/internal/storage"
)

//go:embed web
var webFS embed.FS

type Server struct {
	store *storage.Store
	mgr   *service.Manager
	extra Extras
}

// Extras — необязательные подсистемы (автоподбор, watchdog, обновления).
type Extras struct {
	AutoPickJSON func() (any, error)
	AutoPickRun  func(r *http.Request) (any, error)
	WatchdogRun  func() (any, error)
	UpdatesCheck func(r *http.Request) (any, error)
	UpdatesApply func(r *http.Request) (any, error)
}

func New(store *storage.Store, mgr *service.Manager) *Server {
	return &Server{store: store, mgr: mgr}
}

func (s *Server) SetExtras(e Extras) { s.extra = e }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/config", s.handleConfigGet)
	mux.HandleFunc("PUT /api/config", s.handleConfigPut)
	mux.HandleFunc("POST /api/config/password", s.handlePassword)

	mux.HandleFunc("GET /api/catalog", s.handleCatalogGet)
	mux.HandleFunc("POST /api/catalog", s.handleCatalogCreate)
	mux.HandleFunc("PUT /api/catalog/{id}", s.handleCatalogUpdate)
	mux.HandleFunc("DELETE /api/catalog/{id}", s.handleCatalogDelete)

	mux.HandleFunc("GET /api/sets", s.handleSetsGet)
	mux.HandleFunc("POST /api/sets", s.handleSetCreate)
	mux.HandleFunc("PUT /api/sets/{id}", s.handleSetUpdate)
	mux.HandleFunc("DELETE /api/sets/{id}", s.handleSetDelete)

	mux.HandleFunc("GET /api/strategies", s.handleStrategiesGet)
	mux.HandleFunc("POST /api/strategies", s.handleStrategyCreate)
	mux.HandleFunc("PUT /api/strategies/{id}", s.handleStrategyUpdate)
	mux.HandleFunc("DELETE /api/strategies/{id}", s.handleStrategyDelete)

	mux.HandleFunc("POST /api/build", s.handleBuild)
	mux.HandleFunc("POST /api/apply", s.handleApply)
	mux.HandleFunc("POST /api/start", s.handleStart)
	mux.HandleFunc("POST /api/stop", s.handleStop)
	mux.HandleFunc("POST /api/restart", s.handleRestart)
	mux.HandleFunc("POST /api/switch", s.handleSwitch)

	mux.HandleFunc("GET /api/logs", s.handleLogs)
	mux.HandleFunc("GET /api/backups", s.handleBackupsList)
	mux.HandleFunc("POST /api/backups/restore", s.handleBackupRestore)

	mux.HandleFunc("GET /api/autopick", s.handleAutoPickGet)
	mux.HandleFunc("POST /api/autopick", s.handleAutoPickRun)
	mux.HandleFunc("POST /api/watchdog/check", s.handleWatchdog)
	mux.HandleFunc("POST /api/updates/check", s.handleUpdatesCheck)
	mux.HandleFunc("POST /api/updates/apply", s.handleUpdatesApply)

	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("/", http.FileServerFS(sub))
	return s.authMiddleware(mux)
}

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg, err := s.store.LoadConfig()
		if err != nil || !cfg.Auth.Enabled {
			next.ServeHTTP(w, r)
			return
		}
		user, pass, ok := r.BasicAuth()
		sum := sha256.Sum256([]byte(pass))
		passOK := subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(cfg.Auth.PasswordHash)) == 1
		userOK := subtle.ConstantTimeCompare([]byte(user), []byte(cfg.Auth.Username)) == 1
		if !ok || !passOK || !userOK {
			w.Header().Set("WWW-Authenticate", `Basic realm="nfqws-rework"`)
			writeError(w, http.StatusUnauthorized, errors.New("требуется авторизация"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "nfqws-rework"})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mgr.Status())
}

func (s *Server) handleConfigGet(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.LoadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleConfigPut(w http.ResponseWriter, r *http.Request) {
	var cfg config.Config
	if err := decodeBody(r, &cfg); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	config.NormalizeConfig(&cfg)
	if err := config.ValidateConfig(cfg); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.SaveConfig(cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": cfg})
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled  bool   `json:"enabled"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	cfg, err := s.store.LoadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	cfg.Auth.Enabled = req.Enabled
	if strings.TrimSpace(req.Username) != "" {
		cfg.Auth.Username = strings.TrimSpace(req.Username)
	}
	if req.Password != "" {
		sum := sha256.Sum256([]byte(req.Password))
		cfg.Auth.PasswordHash = hex.EncodeToString(sum[:])
	}
	if cfg.Auth.Enabled && cfg.Auth.PasswordHash == "" {
		writeError(w, http.StatusBadRequest, errors.New("для включения авторизации нужен пароль"))
		return
	}
	if err := config.ValidateConfig(cfg); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.SaveConfig(cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "auth": map[string]any{"enabled": cfg.Auth.Enabled, "username": cfg.Auth.Username}})
}

// ---------- Catalog ----------

func (s *Server) handleCatalogGet(w http.ResponseWriter, r *http.Request) {
	v, err := s.store.LoadCatalog()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleCatalogCreate(w http.ResponseWriter, r *http.Request) {
	var it config.CatalogItem
	if err := decodeBody(r, &it); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(it.ID) == "" {
		it.ID = config.SlugFromName(it.Name)
	}
	config.NormalizeCatalogItem(&it)
	if it.Source == "" {
		it.Source = "manual"
	}
	it.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := config.ValidateCatalogItem(it); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	cat, err := s.store.LoadCatalog()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	for _, x := range cat.Items {
		if x.ID == it.ID {
			writeError(w, http.StatusConflict, fmt.Errorf("элемент каталога %q уже существует", it.ID))
			return
		}
	}
	cat.Items = append(cat.Items, it)
	if err := s.store.SaveCatalog(cat); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, it)
}

func (s *Server) handleCatalogUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var it config.CatalogItem
	if err := decodeBody(r, &it); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	it.ID = id
	config.NormalizeCatalogItem(&it)
	if it.Source == "" {
		it.Source = "manual"
	}
	it.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := config.ValidateCatalogItem(it); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	cat, err := s.store.LoadCatalog()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	found := false
	for i := range cat.Items {
		if cat.Items[i].ID == id {
			cat.Items[i] = it
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("элемент каталога %q не найден", id))
		return
	}
	sets, _ := s.store.LoadSets()
	strategies, _ := s.store.LoadStrategies()
	if err := config.ValidateReferences(sets, strategies, cat); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.SaveCatalog(cat); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, it)
}

func (s *Server) handleCatalogDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sets, err := s.store.LoadSets()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	for _, set := range sets.Sets {
		for _, cid := range set.CatalogIDs {
			if cid == id {
				writeError(w, http.StatusConflict, fmt.Errorf("элемент %q используется в карточке %q", id, set.ID))
				return
			}
		}
	}
	cat, err := s.store.LoadCatalog()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out := cat.Items[:0]
	found := false
	for _, it := range cat.Items {
		if it.ID == id {
			found = true
			continue
		}
		out = append(out, it)
	}
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("элемент каталога %q не найден", id))
		return
	}
	cat.Items = out
	if err := s.store.SaveCatalog(cat); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- Sets ----------

func (s *Server) handleSetsGet(w http.ResponseWriter, r *http.Request) {
	v, err := s.store.LoadSets()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleSetCreate(w http.ResponseWriter, r *http.Request) {
	var set config.Set
	if err := decodeBody(r, &set); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(set.ID) == "" {
		set.ID = config.SlugFromName(set.Name)
	}
	config.NormalizeSet(&set)
	now := time.Now().UTC().Format(time.RFC3339)
	set.CreatedAt, set.UpdatedAt = now, now
	if err := config.ValidateSet(set); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	sets, err := s.store.LoadSets()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	for _, x := range sets.Sets {
		if x.ID == set.ID {
			writeError(w, http.StatusConflict, fmt.Errorf("карточка %q уже существует", set.ID))
			return
		}
	}
	sets.Sets = append(sets.Sets, set)
	strategies, _ := s.store.LoadStrategies()
	catalog, _ := s.store.LoadCatalog()
	if err := config.ValidateReferences(sets, strategies, catalog); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.SaveSets(sets); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, set)
}

func (s *Server) handleSetUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var set config.Set
	if err := decodeBody(r, &set); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	set.ID = id
	config.NormalizeSet(&set)
	set.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := config.ValidateSet(set); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	sets, err := s.store.LoadSets()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	found := false
	for i := range sets.Sets {
		if sets.Sets[i].ID == id {
			set.CreatedAt = sets.Sets[i].CreatedAt
			sets.Sets[i] = set
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("карточка %q не найдена", id))
		return
	}
	strategies, _ := s.store.LoadStrategies()
	catalog, _ := s.store.LoadCatalog()
	if err := config.ValidateReferences(sets, strategies, catalog); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.SaveSets(sets); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, set)
}

func (s *Server) handleSetDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sets, err := s.store.LoadSets()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out := sets.Sets[:0]
	found := false
	for _, set := range sets.Sets {
		if set.ID == id {
			found = true
			continue
		}
		out = append(out, set)
	}
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("карточка %q не найдена", id))
		return
	}
	sets.Sets = out
	if err := s.store.SaveSets(sets); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- Strategies ----------

func (s *Server) handleStrategiesGet(w http.ResponseWriter, r *http.Request) {
	v, err := s.store.LoadStrategies()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleStrategyCreate(w http.ResponseWriter, r *http.Request) {
	var st config.Strategy
	if err := decodeBody(r, &st); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(st.ID) == "" {
		st.ID = config.SlugFromName(st.Name)
	}
	config.NormalizeStrategy(&st)
	st.Builtin = false
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := config.ValidateStrategy(st); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	file, err := s.store.LoadStrategies()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	for _, x := range file.Strategies {
		if x.ID == st.ID {
			writeError(w, http.StatusConflict, fmt.Errorf("стратегия %q уже существует", st.ID))
			return
		}
	}
	file.Strategies = append(file.Strategies, st)
	if err := s.store.SaveStrategies(file); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusCreated, st)
}

func (s *Server) handleStrategyUpdate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var st config.Strategy
	if err := decodeBody(r, &st); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	st.ID = id
	config.NormalizeStrategy(&st)
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := config.ValidateStrategy(st); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	file, err := s.store.LoadStrategies()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	found := false
	for i := range file.Strategies {
		if file.Strategies[i].ID == id {
			st.Builtin = file.Strategies[i].Builtin
			file.Strategies[i] = st
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("стратегия %q не найдена", id))
		return
	}
	if err := s.store.SaveStrategies(file); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleStrategyDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	file, err := s.store.LoadStrategies()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	var target *config.Strategy
	idx := -1
	for i := range file.Strategies {
		if file.Strategies[i].ID == id {
			target = &file.Strategies[i]
			idx = i
			break
		}
	}
	if target == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("стратегия %q не найдена", id))
		return
	}
	if target.Builtin {
		writeError(w, http.StatusConflict, errors.New("встроенную стратегию удалить нельзя; создайте копию с другим id"))
		return
	}
	sets, _ := s.store.LoadSets()
	for _, set := range sets.Sets {
		if set.StrategyID == id {
			writeError(w, http.StatusConflict, fmt.Errorf("стратегия используется в карточке %q", set.ID))
			return
		}
	}
	file.Strategies = append(file.Strategies[:idx], file.Strategies[idx+1:]...)
	if err := s.store.SaveStrategies(file); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- Runtime ----------

func (s *Server) handleBuild(w http.ResponseWriter, r *http.Request) {
	res, err := s.mgr.BuildPreview()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleApply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DryRun bool `json:"dry_run"`
	}
	_ = decodeBody(r, &req)
	res, err := s.mgr.Apply(r.Context(), req.DryRun)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	if err := s.mgr.Start(r.Context()); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, s.mgr.Status())
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	if err := s.mgr.Stop(r.Context()); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, s.mgr.Status())
}

func (s *Server) handleRestart(w http.ResponseWriter, r *http.Request) {
	if err := s.mgr.Restart(r.Context()); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, s.mgr.Status())
}

func (s *Server) handleSwitch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string `json:"target"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	switch req.Target {
	case "original":
		if err := s.mgr.SwitchToOriginal(r.Context()); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	case "rework":
		if _, err := s.mgr.SwitchToRework(r.Context()); err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
	default:
		writeError(w, http.StatusBadRequest, errors.New("target должен быть original или rework"))
		return
	}
	writeJSON(w, http.StatusOK, s.mgr.Status())
}

// ---------- Logs / backups ----------

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	src := r.URL.Query().Get("src")
	lines := 200
	if n, err := strconv.Atoi(r.URL.Query().Get("lines")); err == nil && n > 0 && n <= 5000 {
		lines = n
	}
	switch src {
	case "", "app":
		writeJSON(w, http.StatusOK, map[string]any{"src": "app", "lines": s.mgr.Log().Tail(lines)})
	case "debug":
		cfg, err := s.store.LoadConfig()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"src": "debug", "path": cfg.Logging.DebugFile, "lines": tailFile(cfg.Logging.DebugFile, lines)})
	default:
		writeError(w, http.StatusBadRequest, errors.New("src должен быть app или debug"))
	}
}

var backupableFiles = map[string]bool{
	"config.json": true, "catalog.json": true, "sets.json": true, "strategies.json": true,
}

func (s *Server) handleBackupsList(w http.ResponseWriter, r *http.Request) {
	file := r.URL.Query().Get("file")
	if !backupableFiles[file] {
		writeError(w, http.StatusBadRequest, errors.New("неизвестный файл"))
		return
	}
	list, err := s.store.BackupList(file)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if list == nil {
		list = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"file": file, "backups": list})
}

func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	var req struct {
		File   string `json:"file"`
		Backup string `json:"backup"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !backupableFiles[req.File] {
		writeError(w, http.StatusBadRequest, errors.New("неизвестный файл"))
		return
	}
	if err := s.store.RestoreBackup(req.File, req.Backup); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- Extras (autopick/watchdog/updates) ----------

func (s *Server) handleAutoPickGet(w http.ResponseWriter, r *http.Request) {
	if s.extra.AutoPickJSON == nil {
		writeJSON(w, http.StatusOK, map[string]any{"history": []any{}})
		return
	}
	v, err := s.extra.AutoPickJSON()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleAutoPickRun(w http.ResponseWriter, r *http.Request) {
	if s.extra.AutoPickRun == nil {
		writeError(w, http.StatusNotImplemented, errors.New("автоподбор недоступен"))
		return
	}
	v, err := s.extra.AutoPickRun(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleWatchdog(w http.ResponseWriter, r *http.Request) {
	if s.extra.WatchdogRun == nil {
		writeError(w, http.StatusNotImplemented, errors.New("watchdog недоступен"))
		return
	}
	v, err := s.extra.WatchdogRun()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleUpdatesCheck(w http.ResponseWriter, r *http.Request) {
	if s.extra.UpdatesCheck == nil {
		writeError(w, http.StatusNotImplemented, errors.New("обновления недоступны"))
		return
	}
	v, err := s.extra.UpdatesCheck(r)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleUpdatesApply(w http.ResponseWriter, r *http.Request) {
	if s.extra.UpdatesApply == nil {
		writeError(w, http.StatusNotImplemented, errors.New("обновления недоступны"))
		return
	}
	v, err := s.extra.UpdatesApply(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// ---------- helpers ----------

func decodeBody(r *http.Request, v any) error {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("некорректный JSON: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
}

func tailFile(path string, n int) []string {
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil
	}
	const window = 256 * 1024
	start := fi.Size() - window
	if start < 0 {
		start = 0
	}
	buf := make([]byte, fi.Size()-start)
	_, _ = f.ReadAt(buf, start)
	lines := strings.Split(strings.ReplaceAll(string(buf), "\r\n", "\n"), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := make([]string, len(lines))
	copy(out, lines)
	return out
}
