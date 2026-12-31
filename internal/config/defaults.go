package config

import "time"

const (
	// Оригинал занимает 0x20000000 (exclude) и 0x40000000 (processed).
	// Младшие 28 бит (0x0fffffff) использует Keenetic policy routing.
	// Свободные верхние биты для rework: 0x10000000 (28) и 0x80000000 (31).
	DefaultMark        = "0x10000000/0x10000000"
	DefaultExcludeMark = "0x80000000/0x80000000"
	DefaultQueue       = 301
	DefaultPrefix      = "nfqwsr"
)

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

func DefaultCatalog() Catalog {
	now := time.Now().UTC().Format(time.RFC3339)
	return Catalog{Version: 1, Items: []CatalogItem{
		{ID: "yt-video", Name: "YouTube Video CDN", Group: "video", Source: "builtin", UpdatedAt: now,
			Domains:     []string{"googlevideo.com", "manifest.googlevideo.com"},
			Description: "Видеопоток YouTube (googlevideo)."},
		{ID: "yt-web", Name: "YouTube Web/UI", Group: "video", Source: "builtin", UpdatedAt: now,
			Domains:     []string{"youtube.com", "youtu.be", "youtube-nocookie.com", "ytimg.com", "ggpht.com", "yt3.ggpht.com"},
			Description: "Интерфейс YouTube, превью, статика."},
		{ID: "yt-api", Name: "YouTube API", Group: "video", Source: "builtin", UpdatedAt: now,
			Domains:     []string{"youtubei.googleapis.com", "youtube.googleapis.com", "youtubeembeddedplayer.googleapis.com"},
			Description: "API YouTube (часто режется по TCP/SNI)."},
		{ID: "telegram", Name: "Telegram", Group: "messenger", Source: "builtin", UpdatedAt: now,
			Domains:     []string{"t.me", "telegram.org", "telegram.me", "tg.dev"},
			Subnets:     []string{"149.154.160.0/20", "185.76.151.0/24", "91.105.192.0/23", "91.108.16.0/21", "91.108.4.0/22", "91.108.56.0/22", "91.108.8.0/21"},
			Description: "Telegram домены и подсети."},
		{ID: "discord", Name: "Discord", Group: "messenger", Source: "builtin", UpdatedAt: now,
			Domains:     []string{"discord.com", "discord.gg", "discord.media", "discordapp.com", "discordapp.net", "discord-attachments-uploads-prd.storage.googleapis.com"},
			Description: "Discord."},
		{ID: "whatsapp", Name: "WhatsApp", Group: "messenger", Source: "builtin", UpdatedAt: now,
			Domains:     []string{"whatsapp.com", "whatsapp.net", "wa.me"},
			Description: "WhatsApp."},
	}}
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
