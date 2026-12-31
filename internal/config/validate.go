package config

import (
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

var (
	reID     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,40}$`)
	rePrefix = regexp.MustCompile(`^[a-z][a-z0-9_]{0,11}$`)
	reDomain = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
	rePorts  = regexp.MustCompile(`^[0-9]+(-[0-9]+)?(,[0-9]+(-[0-9]+)?)*$`)
	reMark   = regexp.MustCompile(`^0x[0-9a-fA-F]{1,8}/0x[0-9a-fA-F]{1,8}$`)
	reHash   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Классы протоколов, которые поддерживает builder.
var allowedProtocols = map[string]bool{"tcp": true, "quic": true, "udp": true}

func IsProtocol(p string) bool { return allowedProtocols[p] }

// Флаги, которые нельзя класть в args стратегии: они ломают структуру профилей,
// пересекаются с глобальными опциями или задаются builder'ом/init-скриптом.
var forbiddenStrategyFlags = map[string]string{
	"--new":              "разделитель профилей добавляет builder",
	"--qnum":             "задаётся сервисом",
	"--daemon":           "задаётся init-скриптом",
	"--pidfile":          "задаётся init-скриптом",
	"--user":             "задаётся init-скриптом",
	"--uid":              "задаётся init-скриптом",
	"--fwmark":           "задаётся сервисом",
	"--debug":            "задаётся сервисом",
	"--lua-init":         "задаётся builder'ом",
	"--blob":             "объявляется builder'ом; в lua-desync используйте blob=<имя>",
	"--filter-tcp":       "порты задаются в настройках сети/карточки",
	"--filter-udp":       "порты задаются в настройках сети/карточки",
	"--filter-l3":        "задаётся сервисом",
	"--hostlist":         "цели задаются карточкой",
	"--hostlist-exclude": "цели задаются карточкой",
	"--ipset":            "цели задаются карточкой",
	"--ipset-exclude":    "цели задаются карточкой",
	"--import":           "профили собирает builder",
	"--template":         "профили собирает builder",
	"--skip":             "не имеет смысла вне профиля",
	"--name":             "не имеет смысла вне профиля",
}

func NormalizeConfig(c *Config) {
	d := DefaultConfig()
	if c.Version == 0 {
		c.Version = d.Version
	}
	if c.Service.QueueNum == 0 {
		c.Service.QueueNum = d.Service.QueueNum
	}
	if c.Service.Mark == "" {
		c.Service.Mark = d.Service.Mark
	}
	if c.Service.ExcludeMark == "" {
		c.Service.ExcludeMark = d.Service.ExcludeMark
	}
	if c.Service.ChainPrefix == "" {
		c.Service.ChainPrefix = d.Service.ChainPrefix
	}
	if c.Service.PIDFile == "" {
		c.Service.PIDFile = d.Service.PIDFile
	}
	if c.Service.BinaryPath == "" {
		c.Service.BinaryPath = d.Service.BinaryPath
	}
	if c.Service.FastpathWorkaround == "" {
		c.Service.FastpathWorkaround = d.Service.FastpathWorkaround
	}
	if len(c.Network.Interfaces) == 0 {
		c.Network.Interfaces = d.Network.Interfaces
	}
	if c.Network.TCPPorts == "" {
		c.Network.TCPPorts = d.Network.TCPPorts
	}
	if c.Network.UDPPorts == "" {
		c.Network.UDPPorts = d.Network.UDPPorts
	}
	if c.Network.MaxPktIn <= 0 {
		c.Network.MaxPktIn = d.Network.MaxPktIn
	}
	if c.Network.MaxPktOutTCP <= 0 {
		c.Network.MaxPktOutTCP = d.Network.MaxPktOutTCP
	}
	if c.Network.MaxPktOutUDP <= 0 {
		c.Network.MaxPktOutUDP = d.Network.MaxPktOutUDP
	}
	if c.Paths.DataDir == "" {
		c.Paths.DataDir = d.Paths.DataDir
	}
	if c.Paths.ListsDir == "" {
		c.Paths.ListsDir = d.Paths.ListsDir
	}
	if c.Paths.BlobsDir == "" {
		c.Paths.BlobsDir = d.Paths.BlobsDir
	}
	if c.Paths.LuaDir == "" {
		c.Paths.LuaDir = d.Paths.LuaDir
	}
	if c.Paths.ManagedLuaDir == "" {
		c.Paths.ManagedLuaDir = d.Paths.ManagedLuaDir
	}
	if c.Paths.ManagedBlobsDir == "" {
		c.Paths.ManagedBlobsDir = d.Paths.ManagedBlobsDir
	}
	if c.Paths.RuntimeDir == "" {
		c.Paths.RuntimeDir = d.Paths.RuntimeDir
	}
	if c.Paths.LogDir == "" {
		c.Paths.LogDir = d.Paths.LogDir
	}
	if c.Paths.OriginalConf == "" {
		c.Paths.OriginalConf = d.Paths.OriginalConf
	}
	if c.Paths.InitScript == "" {
		c.Paths.InitScript = d.Paths.InitScript
	}
	if c.Paths.OriginalInit == "" {
		c.Paths.OriginalInit = d.Paths.OriginalInit
	}
	if c.Paths.OriginalPIDFile == "" {
		c.Paths.OriginalPIDFile = d.Paths.OriginalPIDFile
	}
	if c.Paths.RuntimeEnvFile == "" {
		c.Paths.RuntimeEnvFile = d.Paths.RuntimeEnvFile
	}
	if c.Paths.RuntimeArgsFile == "" {
		c.Paths.RuntimeArgsFile = d.Paths.RuntimeArgsFile
	}
	if c.Paths.StagingDir == "" {
		c.Paths.StagingDir = d.Paths.StagingDir
	}
	if c.Paths.BinDir == "" {
		c.Paths.BinDir = d.Paths.BinDir
	}
	if c.Logging.DebugFile == "" {
		c.Logging.DebugFile = d.Logging.DebugFile
	}
	if c.Logging.AppLog == "" {
		c.Logging.AppLog = d.Logging.AppLog
	}
	if c.Logging.MaxSizeKB <= 0 {
		c.Logging.MaxSizeKB = d.Logging.MaxSizeKB
	}
	if c.Logging.MaxFiles <= 0 {
		c.Logging.MaxFiles = d.Logging.MaxFiles
	}
	if c.Watchdog.IntervalSec <= 0 {
		c.Watchdog.IntervalSec = d.Watchdog.IntervalSec
	}
	if c.Watchdog.CooldownSec <= 0 {
		c.Watchdog.CooldownSec = d.Watchdog.CooldownSec
	}
	if c.Watchdog.ConnectivityURL == "" {
		c.Watchdog.ConnectivityURL = d.Watchdog.ConnectivityURL
	}
	if c.AutoPick.ProbeTimeout <= 0 {
		c.AutoPick.ProbeTimeout = d.AutoPick.ProbeTimeout
	}
	if c.Updates.Repo == "" {
		c.Updates.Repo = d.Updates.Repo
	}
	if c.Updates.IntervalHours <= 0 {
		c.Updates.IntervalHours = d.Updates.IntervalHours
	}
	if c.Auth.Username == "" {
		c.Auth.Username = d.Auth.Username
	}
}

func ValidateConfig(c Config) error {
	var errs []string
	add := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }

	if c.Service.QueueNum < 1 || c.Service.QueueNum > 65535 {
		add("service.queue_num: вне диапазона 1..65535")
	}
	if !rePrefix.MatchString(c.Service.ChainPrefix) {
		add("service.chain_prefix: допустимо [a-z][a-z0-9_]{0,11}")
	}
	v1, m1, err := parseMark(c.Service.Mark)
	if err != nil {
		add("service.mark: %v", err)
	}
	v2, m2, err := parseMark(c.Service.ExcludeMark)
	if err != nil {
		add("service.exclude_mark: %v", err)
	}
	if err == nil {
		for name, mk := range map[string][2]uint32{"mark": {v1, m1}, "exclude_mark": {v2, m2}} {
			v, m := mk[0], mk[1]
			if v == 0 || v&^m != 0 {
				add("service.%s: значение должно быть ненулевым подмножеством маски", name)
			}
			// Запрещаем биты оригинала и младшие 28 бит (Keenetic policy).
			if v&m&0x60000000 != 0 {
				add("service.%s: пересекается с марками оригинала (0x20000000/0x40000000)", name)
			}
			if v&m&0x0fffffff != 0 {
				add("service.%s: пересекается с младшими 28 битами политик Keenetic", name)
			}
		}
		if v1&m1&v2&m2 != 0 {
			add("service.mark и service.exclude_mark: маски пересекаются")
		}
	}
	if strings.TrimSpace(c.Service.BinaryPath) == "" {
		add("service.binary_path: пусто")
	}
	switch strings.ToLower(strings.TrimSpace(c.Service.FastpathWorkaround)) {
	case "", "auto", "on", "off":
	default:
		add("service.fastpath_workaround: допустимо auto|on|off")
	}
	if strings.TrimSpace(c.Service.PIDFile) == "" {
		add("service.pid_file: пусто")
	}

	if len(c.Network.Interfaces) == 0 {
		add("network.interfaces: нужен хотя бы один интерфейс")
	}
	for _, iface := range c.Network.Interfaces {
		if strings.TrimSpace(iface) == "" || strings.ContainsAny(iface, " \t\n\"'$`;|&") {
			add("network.interfaces: некорректное имя %q", iface)
		}
	}
	if err := ValidatePorts(c.Network.TCPPorts); err != nil {
		add("network.tcp_ports: %v", err)
	}
	if err := ValidatePorts(c.Network.UDPPorts); err != nil {
		add("network.udp_ports: %v", err)
	}
	if c.Network.MaxPktIn <= 0 || c.Network.MaxPktOutTCP <= 0 || c.Network.MaxPktOutUDP <= 0 {
		add("network.max_pkt_*: должны быть > 0")
	}

	for name, v := range map[string]string{
		"paths.data_dir": c.Paths.DataDir, "paths.lists_dir": c.Paths.ListsDir,
		"paths.blobs_dir": c.Paths.BlobsDir, "paths.lua_dir": c.Paths.LuaDir,
		"paths.log_dir": c.Paths.LogDir, "paths.original_conf": c.Paths.OriginalConf,
		"paths.init_script": c.Paths.InitScript, "paths.original_init": c.Paths.OriginalInit,
		"paths.runtime_env_file": c.Paths.RuntimeEnvFile, "paths.runtime_args_file": c.Paths.RuntimeArgsFile,
	} {
		if strings.TrimSpace(v) == "" {
			add("%s: пусто", name)
		}
	}

	if c.Logging.Level != 0 && c.Logging.Level != 1 {
		add("logging.level: допустимо 0 или 1")
	}
	if c.Logging.MaxSizeKB <= 0 || c.Logging.MaxFiles <= 0 {
		add("logging.max_size_kb/max_files: должны быть > 0")
	}
	if c.Watchdog.IntervalSec < 5 {
		add("watchdog.interval_sec: минимум 5")
	}
	if c.Watchdog.CooldownSec < 0 {
		add("watchdog.cooldown_sec: не может быть отрицательным")
	}
	if c.AutoPick.ProbeTimeout < 1 || c.AutoPick.ProbeTimeout > 120 {
		add("auto_pick.probe_timeout_sec: 1..120")
	}
	if c.Updates.IntervalHours < 1 {
		add("updates.interval_hours: минимум 1")
	}
	if c.Auth.Enabled {
		if strings.TrimSpace(c.Auth.Username) == "" {
			add("auth.username: пусто при включённой авторизации")
		}
		if !reHash.MatchString(c.Auth.PasswordHash) {
			add("auth.password_hash: ожидается sha256 hex (64 символа)")
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("config: %s", strings.Join(errs, "; "))
	}
	return nil
}

func parseMark(s string) (uint32, uint32, error) {
	if !reMark.MatchString(s) {
		return 0, 0, fmt.Errorf("ожидается формат 0xHEX/0xHEX, получено %q", s)
	}
	parts := strings.SplitN(s, "/", 2)
	v, err := strconv.ParseUint(parts[0][2:], 16, 32)
	if err != nil {
		return 0, 0, err
	}
	m, err := strconv.ParseUint(parts[1][2:], 16, 32)
	if err != nil {
		return 0, 0, err
	}
	if m == 0 {
		return 0, 0, fmt.Errorf("маска не может быть нулевой")
	}
	return uint32(v), uint32(m), nil
}

// MarkValue возвращает значение fwmark (левую часть "value/mask") для --fwmark.
func MarkValue(s string) (string, error) {
	parts := strings.SplitN(s, "/", 2)
	if len(parts) != 2 {
		return "", fmt.Errorf("bad mark %q", s)
	}
	if _, _, err := parseMark(s); err != nil {
		return "", err
	}
	return parts[0], nil
}

func ValidatePorts(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("пустой список портов")
	}
	if !rePorts.MatchString(s) {
		return fmt.Errorf("некорректный список %q (ожидается 443 или 80,443,8000-8100)", s)
	}
	for _, part := range strings.Split(s, ",") {
		lo, hi := part, part
		if i := strings.IndexByte(part, '-'); i >= 0 {
			lo, hi = part[:i], part[i+1:]
		}
		a, _ := strconv.Atoi(lo)
		b, _ := strconv.Atoi(hi)
		if a < 1 || a > 65535 || b < 1 || b > 65535 || a > b {
			return fmt.Errorf("порт вне 1..65535 или перевёрнут диапазон: %q", part)
		}
	}
	return nil
}

// PortsForIptables переводит nfqws2-нотацию диапазонов (590-600) в multiport (590:600).
func PortsForIptables(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(s), "-", ":")
}

func ValidateStrategy(s Strategy) error {
	var errs []string
	add := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }

	if !reID.MatchString(s.ID) {
		add("id: допустимо [a-z0-9][a-z0-9_-]{0,40}")
	}
	if strings.TrimSpace(s.Name) == "" {
		add("name: пусто")
	}
	if !allowedProtocols[s.Type] {
		add("type: допустимо tcp|quic|udp, получено %q", s.Type)
	}
	if strings.TrimSpace(s.Args) == "" {
		add("args: пусто")
	}
	if strings.ContainsAny(s.Args, "\r\n\x00") {
		add("args: не должно быть переводов строк и NUL")
	}
	for _, tok := range strings.Fields(s.Args) {
		if strings.HasPrefix(tok, "-") {
			flag := tok
			if i := strings.IndexByte(tok, '='); i >= 0 {
				flag = tok[:i]
			}
			if reason, bad := forbiddenStrategyFlags[flag]; bad {
				add("args: флаг %s запрещён (%s)", flag, reason)
			}
		}
		if strings.ContainsAny(tok, "`$;|&") {
			add("args: недопустимый символ в %q", tok)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("strategy %s: %s", s.ID, strings.Join(errs, "; "))
	}
	return nil
}

func ValidateCatalogItem(it CatalogItem) error {
	var errs []string
	add := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }
	if !reID.MatchString(it.ID) {
		add("id: допустимо [a-z0-9][a-z0-9_-]{0,40}")
	}
	if strings.TrimSpace(it.Name) == "" {
		add("name: пусто")
	}
	if len(it.Domains) == 0 && len(it.Subnets) == 0 {
		add("нужен хотя бы один домен или подсеть")
	}
	for _, d := range it.Domains {
		if err := validateDomain(d); err != nil {
			add("domains: %v", err)
		}
	}
	for _, n := range it.Subnets {
		if err := validateSubnet(n); err != nil {
			add("subnets: %v", err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("catalog item %s: %s", it.ID, strings.Join(errs, "; "))
	}
	return nil
}

func ValidateSet(s Set) error {
	var errs []string
	add := func(f string, a ...any) { errs = append(errs, fmt.Sprintf(f, a...)) }
	if !reID.MatchString(s.ID) {
		add("id: допустимо [a-z0-9][a-z0-9_-]{0,40}")
	}
	if strings.TrimSpace(s.Name) == "" {
		add("name: пусто")
	}
	for _, p := range s.Protocols {
		if !allowedProtocols[p] {
			add("protocols: допустимо tcp|quic|udp, получено %q", p)
		}
	}
	if s.StrategyID == "" && s.StrategyOverride == nil {
		add("strategy_id: пусто и нет strategy_override")
	}
	if s.StrategyOverride != nil {
		if err := ValidateStrategy(*s.StrategyOverride); err != nil {
			add("strategy_override: %v", err)
		}
	}
	if s.TCPPorts != "" {
		if err := ValidatePorts(s.TCPPorts); err != nil {
			add("tcp_ports: %v", err)
		}
	}
	if s.UDPPorts != "" {
		if err := ValidatePorts(s.UDPPorts); err != nil {
			add("udp_ports: %v", err)
		}
	}
	for _, d := range s.Domains {
		if err := validateDomain(d); err != nil {
			add("domains: %v", err)
		}
	}
	for _, n := range s.Subnets {
		if err := validateSubnet(n); err != nil {
			add("subnets: %v", err)
		}
	}
	for _, e := range s.Excludes {
		if IsIPOrCIDR(e) {
			if err := validateSubnet(e); err != nil {
				add("excludes: %v", err)
			}
		} else if err := validateDomain(e); err != nil {
			add("excludes: %v", err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("set %s: %s", s.ID, strings.Join(errs, "; "))
	}
	return nil
}

// ValidateReferences проверяет, что карточки ссылаются на существующие стратегии/каталог.
func ValidateReferences(sets SetsFile, strategies StrategiesFile, catalog Catalog) error {
	strats := map[string]bool{}
	for _, s := range strategies.Strategies {
		strats[s.ID] = true
	}
	cats := map[string]bool{}
	for _, c := range catalog.Items {
		cats[c.ID] = true
	}
	var errs []string
	seen := map[string]bool{}
	for _, s := range sets.Sets {
		if seen[s.ID] {
			errs = append(errs, fmt.Sprintf("set %s: дублирующийся id", s.ID))
		}
		seen[s.ID] = true
		if s.StrategyOverride == nil && !strats[s.StrategyID] {
			errs = append(errs, fmt.Sprintf("set %s: стратегия %q не найдена", s.ID, s.StrategyID))
		}
		for _, cid := range s.CatalogIDs {
			if !cats[cid] {
				errs = append(errs, fmt.Sprintf("set %s: элемент каталога %q не найден", s.ID, cid))
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

func ValidateStrategiesFile(f StrategiesFile) error {
	var errs []string
	seen := map[string]bool{}
	for _, s := range f.Strategies {
		if err := ValidateStrategy(s); err != nil {
			errs = append(errs, err.Error())
		}
		if seen[s.ID] {
			errs = append(errs, fmt.Sprintf("strategy %s: дублирующийся id", s.ID))
		}
		seen[s.ID] = true
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

func ValidateCatalog(c Catalog) error {
	var errs []string
	seen := map[string]bool{}
	for _, it := range c.Items {
		if err := ValidateCatalogItem(it); err != nil {
			errs = append(errs, err.Error())
		}
		if seen[it.ID] {
			errs = append(errs, fmt.Sprintf("catalog item %s: дублирующийся id", it.ID))
		}
		seen[it.ID] = true
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

// NormalizeSet приводит списки к нижнему регистру, убирает дубли и пустые значения.
func NormalizeSet(s *Set) {
	s.ID = NormalizeID(s.ID)
	s.Name = strings.TrimSpace(s.Name)
	s.CatalogIDs = UniqueStrings(lowerAll(s.CatalogIDs))
	s.Domains = UniqueStrings(lowerAll(s.Domains))
	s.Subnets = UniqueStrings(s.Subnets)
	s.Excludes = UniqueStrings(lowerAll(s.Excludes))
	s.Protocols = UniqueStrings(lowerAll(s.Protocols))
	s.TCPPorts = strings.TrimSpace(s.TCPPorts)
	s.UDPPorts = strings.TrimSpace(s.UDPPorts)
	if s.StrategyOverride != nil {
		NormalizeStrategy(s.StrategyOverride)
	}
}

func NormalizeCatalogItem(it *CatalogItem) {
	it.ID = NormalizeID(it.ID)
	it.Name = strings.TrimSpace(it.Name)
	it.Group = strings.TrimSpace(it.Group)
	it.Domains = UniqueStrings(lowerAll(it.Domains))
	it.Subnets = UniqueStrings(it.Subnets)
	it.Description = strings.TrimSpace(it.Description)
}

func NormalizeStrategy(s *Strategy) {
	s.ID = NormalizeID(s.ID)
	s.Name = strings.TrimSpace(s.Name)
	s.Type = strings.ToLower(strings.TrimSpace(s.Type))
	s.Args = strings.Join(strings.Fields(s.Args), " ")
	s.Description = strings.TrimSpace(s.Description)
	s.Tags = UniqueStrings(lowerAll(s.Tags))
}

// NormalizeID оставляет только допустимые символы id: строчные латинские, цифры, '-' и '_'.
func NormalizeID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == ' ' || r == '.' || r == '/':
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	out := strings.TrimRight(b.String(), "-")
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

// SlugFromName строит id из имени (для UI «создать из названия»).
func SlugFromName(name string) string {
	translit := map[rune]string{
		'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh",
		'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o",
		'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "h", 'ц': "ts",
		'ч': "ch", 'ш': "sh", 'щ': "sch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
	}
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if t, ok := translit[r]; ok {
			b.WriteString(t)
		} else {
			b.WriteRune(r)
		}
	}
	return NormalizeID(b.String())
}

func IsIPOrCIDR(v string) bool {
	v = strings.TrimSpace(v)
	if strings.Contains(v, "/") {
		_, _, err := net.ParseCIDR(v)
		return err == nil
	}
	return net.ParseIP(v) != nil
}

func validateDomain(v string) error {
	v = strings.TrimSpace(strings.ToLower(v))
	if v == "" {
		return fmt.Errorf("пустой домен")
	}
	if strings.HasPrefix(v, "*.") {
		v = v[2:]
	}
	if !reDomain.MatchString(v) {
		return fmt.Errorf("некорректный домен %q", v)
	}
	return nil
}

func validateSubnet(v string) error {
	v = strings.TrimSpace(v)
	if strings.Contains(v, "/") {
		if _, _, err := net.ParseCIDR(v); err != nil {
			return fmt.Errorf("некорректный CIDR %q", v)
		}
		return nil
	}
	if net.ParseIP(v) == nil {
		return fmt.Errorf("некорректный IP %q", v)
	}
	return nil
}

func lowerAll(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(strings.ToLower(s))
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func UniqueStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
