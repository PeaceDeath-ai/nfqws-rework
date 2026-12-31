package config

import (
	_ "embed"
	"encoding/json"
	"strings"
	"time"
)

const (
	// Оригинал занимает 0x20000000 (exclude) и 0x40000000 (processed).
	// Младшие 28 бит (0x0fffffff) использует Keenetic policy routing.
	// Свободные верхние биты для rework: 0x10000000 (28) и 0x80000000 (31).
	DefaultMark        = "0x10000000/0x10000000"
	DefaultExcludeMark = "0x80000000/0x80000000"
	DefaultQueue       = 301
	DefaultPrefix      = "nfqwsr"

	// CatalogVersion — версия встроенного каталога сервисов.
	// v2: расширенный каталог (категории social/media/ai/developer/cloud/gaming).
	CatalogVersion = 2
)

//go:embed builtin_catalog.json
var builtinCatalogJSON []byte

func DefaultConfig() Config {
	return Config{
		Version: 1,
		Service: ServiceConfig{
			Enabled:            false,
			QueueNum:           DefaultQueue,
			Mark:               DefaultMark,
			ExcludeMark:        DefaultExcludeMark,
			ChainPrefix:        DefaultPrefix,
			PolicyName:         "nfqws",
			PIDFile:            "/opt/var/run/nfqws-rework.pid",
			BinaryPath:         "/opt/usr/bin/nfqws2",
			FastpathWorkaround: "auto",
		},
		Network: NetworkConfig{
			Interfaces:   []string{"eth3"},
			TCPPorts:     "80,443,1984,2053,2083,2087,2096,5222,8443",
			UDPPorts:     "443,590-600,1400,3478-3481,5349,19294-19344",
			IPv6:         false,
			MaxPktIn:     15,
			MaxPktOutTCP: 64,
			MaxPktOutUDP: 15,
		},
		Paths: PathsConfig{
			DataDir:         "/opt/etc/nfqws-rework",
			ListsDir:        "/opt/etc/nfqws-rework/lists",
			BlobsDir:        "/opt/etc/nfqws2/blobs",
			LuaDir:          "/opt/etc/nfqws2/lua",
			ManagedLuaDir:   "/opt/etc/nfqws-rework/lua",
			ManagedBlobsDir: "/opt/etc/nfqws-rework/blobs",
			RuntimeDir:      "/opt/var/run",
			LogDir:          "/opt/var/log/nfqws-rework",
			OriginalConf:    "/opt/etc/nfqws2/nfqws2.conf",
			InitScript:      "/opt/etc/init.d/S60nfqws-rework",
			OriginalInit:    "/opt/etc/init.d/S51nfqws2",
			OriginalPIDFile: "/opt/var/run/nfqws2.pid",
			RuntimeEnvFile:  "/opt/etc/nfqws-rework/runtime/service.env",
			RuntimeArgsFile: "/opt/etc/nfqws-rework/runtime/nfqws2.args",
			StagingDir:      "/opt/etc/nfqws-rework/staging",
			BinDir:          "/opt/etc/nfqws-rework/bin",
		},
		Logging: LoggingConfig{
			Level:     0,
			DebugFile: "/opt/var/log/nfqws-rework/debug.log",
			AppLog:    "/opt/var/log/nfqws-rework/app.log",
			MaxSizeKB: 1024,
			MaxFiles:  3,
		},
		Watchdog: WatchdogConfig{
			Enabled:           false,
			IntervalSec:       60,
			RestartOnFail:     true,
			CheckProcess:      true,
			CheckRules:        true,
			CheckConnectivity: false,
			ConnectivityURL:   "https://www.google.com/generate_204",
			CooldownSec:       120,
		},
		AutoPick: AutoPickConfig{
			Enabled:      true,
			ProbeTimeout: 8,
			Candidates:   []string{},
		},
		Updates: UpdatesConfig{
			AutoCheck:     false,
			AutoDownload:  false,
			Repo:          "bol-van/zapret2",
			CheckURL:      "https://api.github.com/repos/bol-van/zapret2/releases/latest",
			BlobsSource:   "https://github.com/bol-van/zapret2",
			IntervalHours: 24,
		},
		Auth: AuthConfig{Enabled: false, Username: "admin"},
	}
}

const httpMethodEOL = "--payload=http_req --lua-desync=http_methodeol:badsum"

func DefaultStrategies() StrategiesFile {
	now := time.Now().UTC().Format(time.RFC3339)
	return StrategiesFile{Version: 1, Strategies: []Strategy{
		{
			ID: "tcp-fake-multisplit-google", Name: "TCP fake+multisplit (google)", Type: "tcp",
			Builtin: true, UpdatedAt: now,
			Args: "--payload=tls_client_hello,mtproto_initial " +
				"--lua-desync=circular:fails=1:time=60:retrans=1:reset " +
				"--lua-desync=fake:blob=0x00000000:tcp_ack=-66000:tls_mod=rnd,dupsid,sni=www.google.com:repeats=2:strategy=1 " +
				"--lua-desync=multisplit:pos=1,midsld:strategy=1 " + httpMethodEOL,
			Tags:        []string{"tcp", "youtube", "googlevideo"},
			Description: "Рабочая для googlevideo TCP (наблюдение 31.12.2026).",
		},
		{
			ID: "tcp-fake-multisplit-seqovl", Name: "TCP fake+multisplit seqovl", Type: "tcp",
			Builtin: true, UpdatedAt: now,
			Args: "--payload=tls_client_hello,mtproto_initial " +
				"--lua-desync=fake:blob=tls_clienthello:tls_mod=rnd,dupsid,sni=fonts.google.com:tcp_seq=10000 " +
				"--lua-desync=multisplit:pos=1,midsld:seqovl=1:seqovl_pattern=tls_clienthello:tcp_ts_up " + httpMethodEOL,
			Tags:        []string{"tcp"},
			Description: "Бывшая стратегия 1 из оригинального конфига.",
		},
		{
			ID: "tcp-hostfakesplit", Name: "TCP hostfakesplit (ozon)", Type: "tcp",
			Builtin: true, UpdatedAt: now,
			Args: "--payload=tls_client_hello,mtproto_initial " +
				"--lua-desync=hostfakesplit:host=ozon.ru:midhost=host-2:seqovl=sniext+3:seqovl_pattern=tls_clienthello:badsum:tcp_md5:tcp_ts_up:strategy=1 " +
				"--lua-desync=hostfakesplit:tcp_md5:tcp_ts_up:strategy=1 " + httpMethodEOL,
			Tags:        []string{"tcp"},
			Description: "Hostfakesplit (стратегия 3 оригинала).",
		},
		{
			ID: "tcp-multidisorder-google", Name: "TCP multidisorder (google)", Type: "tcp",
			Builtin: true, UpdatedAt: now,
			Args: "--payload=tls_client_hello,mtproto_initial " +
				"--lua-desync=circular:fails=1:time=60:retrans=1:reset " +
				"--lua-desync=fake:blob=0x00000000:tcp_ack=-66000:tls_mod=rnd,dupsid,sni=www.google.com:repeats=2:strategy=1 " +
				"--lua-desync=multidisorder:pos=1,midsld:strategy=1 " + httpMethodEOL,
			Tags:        []string{"tcp", "youtube", "googlevideo", "research"},
			Description: "Google-ядро с multidisorder: проверено на видео 31.12.2026, 0 залипаний.",
		},
		{
			ID: "tcp-google-padencap", Name: "TCP google + padencap", Type: "tcp",
			Builtin: true, UpdatedAt: now,
			Args: "--payload=tls_client_hello,mtproto_initial " +
				"--lua-desync=circular:fails=1:time=60:retrans=1:reset " +
				"--lua-desync=fake:blob=0x00000000:tcp_ack=-66000:tls_mod=rnd,dupsid,sni=www.google.com,padencap:repeats=2:strategy=1 " +
				"--lua-desync=multisplit:pos=1,midsld:strategy=1 " + httpMethodEOL,
			Tags:        []string{"tcp", "youtube", "googlevideo", "research"},
			Description: "Google-ядро с tls_mod padencap: проверено на видео 31.12.2026, 0 залипаний.",
		},
		{
			ID: "quic-fake-repeats5", Name: "QUIC fake repeats=5", Type: "quic",
			Builtin: true, UpdatedAt: now,
			Args:        "--payload=quic_initial --lua-desync=fake:blob=quic_initial:repeats=5",
			Tags:        []string{"quic"},
			Description: "Стабильный QUIC (31.12.2026).",
		},
		{
			ID: "quic-fake-repeats11", Name: "QUIC fake repeats=11", Type: "quic",
			Builtin: true, UpdatedAt: now,
			Args:        "--payload=quic_initial --lua-desync=fake:blob=quic_initial:repeats=11",
			Tags:        []string{"quic"},
			Description: "Более агрессивный QUIC fake.",
		},
		{
			ID: "quic-drop", Name: "QUIC drop (force TCP)", Type: "quic",
			Builtin: true, UpdatedAt: now,
			Args:        "--payload=quic_initial --lua-desync=drop",
			Tags:        []string{"quic"},
			Description: "Отбрасывает QUIC Initial, форсит TCP fallback. Может ломать приложения, где TCP тоже заблокирован.",
		},
		{
			ID: "udp-fake-discord-stun", Name: "UDP fake (voice/stun)", Type: "udp",
			Builtin: true, UpdatedAt: now,
			Args: "--filter-l7=wireguard,stun,discord,mtproto,unknown " +
				"--out-range=<n2 " +
				"--payload=wireguard_initiation,wireguard_response,wireguard_cookie,stun,discord_ip_discovery,mtproto_initial,unknown " +
				"--lua-desync=circular:fails=2:time=300:retrans=3:nld=2 " +
				"--lua-desync=fake:repeats=6:strategy=1 " +
				"--lua-desync=fake:blob=quic_initial:repeats=11:strategy=2",
			Tags:        []string{"udp"},
			Description: "Профиль для WG/STUN/Discord/MTProto/unknown из оригинала.",
		},
	}}
}

// DefaultCatalog возвращает встроенный каталог сервисов из builtin_catalog.json.
func DefaultCatalog() Catalog {
	var c Catalog
	if err := json.Unmarshal(builtinCatalogJSON, &c); err != nil {
		panic("builtin_catalog.json: " + err.Error())
	}
	if c.Version == 0 {
		c.Version = CatalogVersion
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for i := range c.Items {
		if c.Items[i].Source == "" {
			c.Items[i].Source = "builtin"
		}
		if c.Items[i].UpdatedAt == "" {
			c.Items[i].UpdatedAt = now
		}
	}
	return c
}

// UpgradeCatalog приводит каталог пользователя к текущей версии встроенного:
// добавляет недостающие встроенные сервисы, дополняет домены/подсети у совпадающих
// по id, нормализует устаревшие группы (video→media, messenger→social).
// Пользовательские записи (не из встроенного набора) не трогает.
func UpgradeCatalog(c Catalog) (Catalog, bool) {
	if c.Version >= CatalogVersion {
		return c, false
	}
	builtin := DefaultCatalog()
	byID := make(map[string]CatalogItem, len(builtin.Items))
	for _, b := range builtin.Items {
		byID[b.ID] = b
	}
	now := time.Now().UTC().Format(time.RFC3339)
	seen := make(map[string]bool, len(c.Items))
	out := make([]CatalogItem, 0, len(c.Items)+len(builtin.Items))

	addBuiltin := func(b CatalogItem) {
		if b.UpdatedAt == "" {
			b.UpdatedAt = now
		}
		if b.Source == "" {
			b.Source = "builtin"
		}
		out = append(out, b)
	}

	// 1. Встроенные сервисы в их порядке; существующие дополняем, а не перетираем.
	for _, b := range builtin.Items {
		var e *CatalogItem
		for i := range c.Items {
			if c.Items[i].ID == b.ID {
				e = &c.Items[i]
				break
			}
		}
		if e == nil {
			addBuiltin(b)
			continue
		}
		seen[e.ID] = true
		if e.Group == "video" || e.Group == "messenger" {
			e.Group = b.Group
		}
		if strings.TrimSpace(e.Group) == "" {
			e.Group = b.Group
		}
		if strings.TrimSpace(e.Description) == "" && b.Description != "" {
			e.Description = b.Description
		}
		e.Domains = unionStrings(e.Domains, b.Domains, true)
		e.Subnets = unionStrings(e.Subnets, b.Subnets, false)
		out = append(out, *e)
	}
	// 2. Пользовательские записи, которых нет среди встроенных.
	for _, e := range c.Items {
		if !seen[e.ID] {
			out = append(out, e)
		}
	}
	c.Items = out
	c.Version = CatalogVersion
	return c, true
}

// unionStrings объединяет a и b без дублей, сохраняя порядок a.
func unionStrings(a, b []string, foldCase bool) []string {
	seen := make(map[string]bool, len(a)+len(b))
	res := make([]string, 0, len(a)+len(b))
	add := func(s string) {
		key := s
		if foldCase {
			key = strings.ToLower(s)
		}
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		res = append(res, s)
	}
	for _, x := range a {
		add(x)
	}
	for _, x := range b {
		add(x)
	}
	return res
}

func DefaultSets() SetsFile {
	now := time.Now().UTC().Format(time.RFC3339)
	return SetsFile{Version: 1, Sets: []Set{
		{
			ID: "youtube-tcp", Name: "YouTube (TCP)", Enabled: true,
			CatalogIDs: []string{"yt-video", "yt-web", "yt-api"},
			Protocols:  []string{"tcp"},
			StrategyID: "tcp-fake-multisplit-google",
			Notes:      "TCP-профиль YouTube: googlevideo + web + API.",
			CreatedAt:  now, UpdatedAt: now,
		},
		{
			ID: "youtube-quic", Name: "YouTube (QUIC)", Enabled: true,
			CatalogIDs: []string{"yt-video", "yt-web", "yt-api"},
			Protocols:  []string{"quic"},
			StrategyID: "quic-fake-repeats5",
			Notes:      "QUIC-профиль YouTube. Приложение YouTube требует рабочий QUIC.",
			CreatedAt:  now, UpdatedAt: now,
		},
		{
			ID: "udp-voice", Name: "UDP voice/games (всё)", Enabled: true,
			Protocols:  []string{"udp"},
			StrategyID: "udp-fake-discord-stun",
			Notes:      "Без списков целей = обрабатывает весь UDP на портах из настроек сети.",
			CreatedAt:  now, UpdatedAt: now,
		},
	}}
}
