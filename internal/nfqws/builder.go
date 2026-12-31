package nfqws

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/peacedeath/nfqws-rework/internal/config"
)

type ProfileInfo struct {
	SetID        string   `json:"set_id"`
	SetName      string   `json:"set_name"`
	Protocol     string   `json:"protocol"`
	StrategyID   string   `json:"strategy_id"`
	StrategyName string   `json:"strategy_name"`
	Mode         string   `json:"mode"` // targets | all
	Ports        string   `json:"ports"`
	L7           string   `json:"l7"`
	Domains      int      `json:"domains"`
	Subnets      int      `json:"subnets"`
	Excludes     int      `json:"excludes"`
	ListFiles    []string `json:"list_files,omitempty"`
	Notes        []string `json:"notes,omitempty"`
}

type BuildResult struct {
	Args      []string      `json:"args"`
	Command   string        `json:"command"`
	ListFiles []string      `json:"list_files"`
	Warnings  []string      `json:"warnings,omitempty"`
	Profiles  []ProfileInfo `json:"profiles"`
}

var reBlobRef = regexp.MustCompile(`(?:^|:)blob=([A-Za-z0-9_]+)`)

// Build собирает полную командную строку nfqws2 (включая бинарь в Args[0]) и
// генерирует списки доменов/IP по карточкам. Файлы списков перезаписываются атомарно.
func Build(cfg config.Config, catalog config.Catalog, sets config.SetsFile, strategies config.StrategiesFile) (BuildResult, error) {
	var res BuildResult
	var errs []string
	if err := config.ValidateConfig(cfg); err != nil {
		errs = append(errs, err.Error())
	}
	if err := config.ValidateStrategiesFile(strategies); err != nil {
		errs = append(errs, err.Error())
	}
	if err := config.ValidateCatalog(catalog); err != nil {
		errs = append(errs, err.Error())
	}
	for _, s := range sets.Sets {
		if err := config.ValidateSet(s); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if err := config.ValidateReferences(sets, strategies, catalog); err != nil {
		errs = append(errs, err.Error())
	}
	if len(errs) > 0 {
		return res, fmt.Errorf("build: %s", strings.Join(errs, "; "))
	}

	stratByID := map[string]config.Strategy{}
	for _, s := range strategies.Strategies {
		stratByID[s.ID] = s
	}
	catByID := map[string]config.CatalogItem{}
	for _, c := range catalog.Items {
		catByID[c.ID] = c
	}

	listsDir := cfg.Paths.ListsDir
	if err := os.MkdirAll(listsDir, 0o755); err != nil {
		return res, fmt.Errorf("lists dir: %w", err)
	}

	fwmark, err := config.MarkValue(cfg.Service.Mark)
	if err != nil {
		return res, err
	}

	args := []string{
		cfg.Service.BinaryPath,
		fmt.Sprintf("--qnum=%d", cfg.Service.QueueNum),
	}
	if fastpathWorkaroundEnabled(cfg.Service) {
		args = append(args, "--fastpath-workaround=auto")
	}
	if len(cfg.Network.Interfaces) > 1 {
		args = append(args, "--bind-fix4")
		if cfg.Network.IPv6 {
			args = append(args, "--bind-fix6")
		}
	}
	args = append(args, "--fwmark="+fwmark)
	if cfg.Logging.Level == 1 {
		dbg := strings.TrimSpace(cfg.Logging.DebugFile)
		switch {
		case dbg == "" || dbg == "syslog":
			args = append(args, "--debug=syslog")
		case strings.HasPrefix(dbg, "@"):
			args = append(args, "--debug="+dbg)
		default:
			args = append(args, "--debug=@"+filepath.ToSlash(dbg))
		}
	}

	luaDir := resolveLuaDir(cfg.Paths)
	for _, name := range []string{"zapret-lib.lua", "zapret-antidpi.lua", "zapret-auto.lua"} {
		args = append(args, "--lua-init=@"+filepath.ToSlash(filepath.Join(luaDir, name)))
	}

	blobs := []string{"quic_initial", "tls_clienthello"}
	declared := map[string]bool{"quic_initial": true, "tls_clienthello": true}
	// Дополнительные блобы, на которые ссылаются стратегии (blob=<имя> в lua-desync).
	var extraBlobs []string
	for _, s := range strategies.Strategies {
		for _, m := range reBlobRef.FindAllStringSubmatch(s.Args, -1) {
			name := m[1]
			if declared[name] || strings.HasPrefix(name, "0x") || len(name) <= 1 {
				continue
			}
			declared[name] = true
			extraBlobs = append(extraBlobs, name)
		}
	}
	sort.Strings(extraBlobs)
	blobs = append(blobs, extraBlobs...)
	for _, name := range blobs {
		p, ok := resolveBlob(cfg.Paths, name)
		if !ok {
			res.Warnings = append(res.Warnings, fmt.Sprintf("blob %q: файл не найден (%s)", name, filepath.Join(cfg.Paths.BlobsDir, name+".bin")))
			continue
		}
		args = append(args, "--blob="+name+":@"+filepath.ToSlash(p))
	}

	for _, set := range sets.Sets {
		if !set.Enabled {
			continue
		}
		strat, ok := stratByID[set.StrategyID]
		if set.StrategyOverride != nil {
			strat = *set.StrategyOverride
			ok = true
		}
		if !ok {
			res.Warnings = append(res.Warnings, fmt.Sprintf("set %s: стратегия %q не найдена — пропуск", set.ID, set.StrategyID))
			continue
		}

		domains, ips, excDomains, excIPs := collectTargets(set, catByID)
		mode := "targets"
		if len(domains) == 0 && len(ips) == 0 {
			mode = "all"
		}
		excludesCount := len(excDomains) + len(excIPs)

		protos := set.Protocols
		if len(protos) == 0 {
			protos = []string{strat.Type}
		}

		for _, proto := range protos {
			proto = strings.ToLower(strings.TrimSpace(proto))
			if !config.IsProtocol(proto) {
				res.Warnings = append(res.Warnings, fmt.Sprintf("set %s: неизвестный протокол %q — пропуск", set.ID, proto))
				continue
			}
			if proto != strat.Type {
				res.Warnings = append(res.Warnings, fmt.Sprintf("set %s: протокол %s не совпадает с типом стратегии %s (%s) — пропуск", set.ID, proto, strat.ID, strat.Type))
				continue
			}

			info := ProfileInfo{
				SetID:        set.ID,
				SetName:      set.Name,
				Protocol:     proto,
				StrategyID:   strat.ID,
				StrategyName: strat.Name,
				Mode:         mode,
				Domains:      len(domains),
				Subnets:      len(ips),
				Excludes:     excludesCount,
			}

			var (
				hostFile, ipFile, excHostFile, excIPFile string
				profileLists                             []string
			)
			if mode == "targets" {
				if len(domains) > 0 {
					hostFile = filepath.Join(listsDir, set.ID+".hostlist.txt")
					if err := writeLinesAtomic(hostFile, domains); err != nil {
						return res, err
					}
					profileLists = append(profileLists, hostFile)
				}
				if len(ips) > 0 {
					ipFile = filepath.Join(listsDir, set.ID+".ipset.txt")
					if err := writeLinesAtomic(ipFile, ips); err != nil {
						return res, err
					}
					profileLists = append(profileLists, ipFile)
				}
				if len(excDomains) > 0 {
					excHostFile = filepath.Join(listsDir, set.ID+".exclude.hostlist.txt")
					if err := writeLinesAtomic(excHostFile, excDomains); err != nil {
						return res, err
					}
					profileLists = append(profileLists, excHostFile)
				}
				if len(excIPs) > 0 {
					excIPFile = filepath.Join(listsDir, set.ID+".exclude.ipset.txt")
					if err := writeLinesAtomic(excIPFile, excIPs); err != nil {
						return res, err
					}
					profileLists = append(profileLists, excIPFile)
				}
			}

			var filterPorts, defaultL7 string
			switch proto {
			case "tcp":
				filterPorts = set.TCPPorts
				if filterPorts == "" {
					filterPorts = cfg.Network.TCPPorts
				}
				defaultL7 = "http,tls,mtproto"
				args = append(args, "--filter-tcp="+filterPorts)
			case "quic":
				filterPorts = "443"
				defaultL7 = "quic"
				args = append(args, "--filter-udp="+filterPorts)
			case "udp":
				filterPorts = set.UDPPorts
				if filterPorts == "" {
					filterPorts = dropPort(cfg.Network.UDPPorts, 443)
				}
				defaultL7 = "wireguard,stun,discord,mtproto,unknown"
				args = append(args, "--filter-udp="+filterPorts)
			}
			l7 := defaultL7
			if hasFilterL7(strat.Args) {
				l7 = extractFilterL7(strat.Args)
			} else {
				args = append(args, "--filter-l7="+defaultL7)
			}
			args = append(args, splitArgs(strat.Args)...)

			if mode == "targets" {
				if hostFile != "" {
					args = append(args, "--hostlist="+filepath.ToSlash(hostFile))
				}
				if ipFile != "" {
					args = append(args, "--ipset="+filepath.ToSlash(ipFile))
				}
				if excHostFile != "" {
					args = append(args, "--hostlist-exclude="+filepath.ToSlash(excHostFile))
				}
				if excIPFile != "" {
					args = append(args, "--ipset-exclude="+filepath.ToSlash(excIPFile))
				}
			}
			args = append(args, "--new")

			info.Ports = filterPorts
			info.L7 = l7
			info.ListFiles = profileLists
			res.ListFiles = append(res.ListFiles, profileLists...)
			res.Profiles = append(res.Profiles, info)
		}
	}

	// Чистим устаревшие списки, оставшиеся от удалённых/выключенных карточек.
	used := map[string]bool{}
	for _, f := range res.ListFiles {
		used[filepath.Clean(f)] = true
	}
	if entries, err := os.ReadDir(listsDir); err == nil {
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !(strings.HasSuffix(name, ".hostlist.txt") || strings.HasSuffix(name, ".ipset.txt")) {
				continue
			}
			full := filepath.Join(listsDir, name)
			if !used[filepath.Clean(full)] {
				_ = os.Remove(full)
			}
		}
	}

	if len(res.Profiles) == 0 {
		res.Warnings = append(res.Warnings, "нет активных профилей: включите хотя бы одну карточку с подходящей стратегией")
	}
	if len(args) > 0 && args[len(args)-1] == "--new" {
		args = args[:len(args)-1]
	}

	res.Args = args
	res.Command = ShellJoin(args)
	return res, nil
}

// luaFileExists: nfqws2 умеет открывать .lua, подхватывая .lua.gz рядом.
func luaFileExists(dir, name string) bool {
	if dir == "" {
		return false
	}
	for _, p := range []string{filepath.Join(dir, name), filepath.Join(dir, name+".gz")} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return true
		}
	}
	return false
}

// resolveLuaDir выбирает managed-каталог lua, только если в нём есть весь обязательный набор.
func resolveLuaDir(p config.PathsConfig) string {
	required := []string{"zapret-lib.lua", "zapret-antidpi.lua", "zapret-auto.lua"}
	managedOK := p.ManagedLuaDir != ""
	for _, name := range required {
		if !luaFileExists(p.ManagedLuaDir, name) {
			managedOK = false
			break
		}
	}
	if managedOK {
		return p.ManagedLuaDir
	}
	return p.LuaDir
}

// resolveBlob ищет blob сначала в managed-каталоге (обновления), затем в оригинальном.
func resolveBlob(p config.PathsConfig, name string) (string, bool) {
	for _, dir := range []string{p.ManagedBlobsDir, p.BlobsDir} {
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, name+".bin")
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
			return path, true
		}
	}
	return "", false
}

// WriteArgsFile пишет аргументы nfqws2 (без argv[0]) по одному на строку.
// Формат читается init-скриптом без eval, поэтому спецсимволы безопасны.
func WriteArgsFile(path string, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("пустой список аргументов")
	}
	for _, a := range args {
		if strings.ContainsAny(a, "\n\r\x00") {
			return fmt.Errorf("аргумент содержит перевод строки/NUL: %q", a)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	content := strings.Join(args, "\n") + "\n"
	return writeFileAtomic(path, []byte(content), 0o644)
}

func ShellJoin(args []string) string {
	quoted := make([]string, 0, len(args))
	for _, a := range args {
		if strings.ContainsAny(a, " \t\n\"'\\$`&|;<>()*?") {
			quoted = append(quoted, "'"+strings.ReplaceAll(a, "'", `'\''`)+"'")
		} else {
			quoted = append(quoted, a)
		}
	}
	return strings.Join(quoted, " ")
}

func hasFilterL7(args string) bool {
	for _, tok := range strings.Fields(args) {
		if strings.HasPrefix(tok, "--filter-l7=") {
			return true
		}
	}
	return false
}

func extractFilterL7(args string) string {
	for _, tok := range strings.Fields(args) {
		if strings.HasPrefix(tok, "--filter-l7=") {
			return strings.TrimPrefix(tok, "--filter-l7=")
		}
	}
	return ""
}

// collectTargets собирает домены/IP из каталога и ручных полей карточки, плюс исключения.
func collectTargets(set config.Set, catByID map[string]config.CatalogItem) (domains, ips, excDomains, excIPs []string) {
	domSet := map[string]struct{}{}
	ipSet := map[string]struct{}{}
	add := func(v string, into *map[string]struct{}) {
		v = strings.TrimSpace(strings.ToLower(v))
		if v == "" || strings.HasPrefix(v, "#") {
			return
		}
		(*into)[v] = struct{}{}
	}
	for _, id := range set.CatalogIDs {
		item, ok := catByID[id]
		if !ok {
			continue
		}
		for _, d := range item.Domains {
			add(d, &domSet)
		}
		for _, n := range item.Subnets {
			add(n, &ipSet)
		}
	}
	for _, d := range set.Domains {
		add(d, &domSet)
	}
	for _, n := range set.Subnets {
		add(n, &ipSet)
	}
	excDomSet := map[string]struct{}{}
	excIPSet := map[string]struct{}{}
	for _, e := range set.Excludes {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if config.IsIPOrCIDR(e) {
			add(e, &excIPSet)
		} else {
			add(e, &excDomSet)
		}
	}
	return sortedKeys(domSet), sortedKeys(ipSet), sortedKeys(excDomSet), sortedKeys(excIPSet)
}

// dropPort убирает один порт из списка nfqws2-нотации (443,590-600,1400...).
func dropPort(ports string, port int) string {
	var out []string
	for _, part := range strings.Split(strings.TrimSpace(ports), ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if i := strings.IndexByte(part, '-'); i >= 0 {
			lo, _ := strconv.Atoi(part[:i])
			hi, _ := strconv.Atoi(part[i+1:])
			if port < lo || port > hi {
				out = append(out, part)
				continue
			}
			if lo <= port-1 {
				out = append(out, fmt.Sprintf("%d-%d", lo, port-1))
			}
			if port+1 <= hi {
				out = append(out, fmt.Sprintf("%d-%d", port+1, hi))
			}
			continue
		}
		if v, _ := strconv.Atoi(part); v != port {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return "*"
	}
	return strings.Join(out, ",")
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func writeLinesAtomic(path string, lines []string) error {
	if len(lines) == 0 {
		return nil
	}
	return writeFileAtomic(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	_ = os.Chmod(name, mode)
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// fastpathWorkaroundEnabled решает, передавать ли --fastpath-workaround=auto.
// В официальных релизах zapret2 (v1.0.9) такой опции нет, а штатный бинарь Keenetic её знает,
// поэтому в режиме auto поддержка определяется пробным --dry-run.
func fastpathWorkaroundEnabled(s config.ServiceConfig) bool {
	switch strings.ToLower(strings.TrimSpace(s.FastpathWorkaround)) {
	case "on":
		return true
	case "off":
		return false
	default:
		return fastpathOptionSupported(s.BinaryPath, s.QueueNum)
	}
}

func fastpathOptionSupported(binPath string, qnum int) bool {
	binPath = strings.TrimSpace(binPath)
	if binPath == "" || qnum < 1 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "--dry-run", fmt.Sprintf("--qnum=%d", qnum), "--fastpath-workaround=auto")
	return cmd.Run() == nil
}

func splitArgs(s string) []string {
	var out []string
	for _, f := range strings.Fields(s) {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}
