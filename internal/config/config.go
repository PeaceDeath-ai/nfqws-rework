package config

import "time"

type Config struct {
	Version  int            `json:"version"`
	Service  ServiceConfig  `json:"service"`
	Network  NetworkConfig  `json:"network"`
	Paths    PathsConfig    `json:"paths"`
	Logging  LoggingConfig  `json:"logging"`
	Watchdog WatchdogConfig `json:"watchdog"`
	AutoPick AutoPickConfig `json:"auto_pick"`
	Updates  UpdatesConfig  `json:"updates"`
	Auth     AuthConfig     `json:"auth"`
}

type ServiceConfig struct {
	Enabled            bool   `json:"enabled"`        // rework активен и должен подниматься при загрузке
	QueueNum           int    `json:"queue_num"`      // NFQUEUE (оригинал: 300)
	Mark               string `json:"mark"`           // processed fwmark/mask, напр. 0x10000000/0x10000000
	ExcludeMark        string `json:"exclude_mark"`   // exclude fwmark/mask, напр. 0x80000000/0x80000000
	ChainPrefix        string `json:"chain_prefix"`   // префикс iptables-цепочек (nfqwsr -> nfqwsr_post и т.д.)
	PolicyName         string `json:"policy_name"`    // Keenetic policy name ("" = без policy-фильтра)
	PolicyExclude      bool   `json:"policy_exclude"` // true = всё, кроме policy; false = только policy
	PIDFile            string `json:"pid_file"`
	BinaryPath         string `json:"binary_path"`                   // какой бинарь nfqws2 запускать (read-only оригинал или managed-копия)
	FastpathWorkaround string `json:"fastpath_workaround,omitempty"` // auto|on|off: передавать --fastpath-workaround=auto (auto = проверять поддержку бинарём)
}

type NetworkConfig struct {
	Interfaces   []string `json:"interfaces"`
	TCPPorts     string   `json:"tcp_ports"` // nfqws2/iptables notation: 80,443,1984,5222
	UDPPorts     string   `json:"udp_ports"` // 443,590-600,1400,3478-3481,5349,19294-19344
	IPv6         bool     `json:"ipv6"`
	MaxPktIn     int      `json:"max_pkt_in"`
	MaxPktOutTCP int      `json:"max_pkt_out_tcp"`
	MaxPktOutUDP int      `json:"max_pkt_out_udp"`
}

type PathsConfig struct {
	DataDir         string `json:"data_dir"`
	ListsDir        string `json:"lists_dir"`
	BlobsDir        string `json:"blobs_dir"`         // read-only originals by default
	LuaDir          string `json:"lua_dir"`           // read-only originals by default
	ManagedLuaDir   string `json:"managed_lua_dir"`   // обновлённые lua из staging (перекрывают LuaDir)
	ManagedBlobsDir string `json:"managed_blobs_dir"` // обновлённые blobs (перекрывают BlobsDir по имени)
	RuntimeDir      string `json:"runtime_dir"`
	LogDir          string `json:"log_dir"`
	OriginalConf    string `json:"original_conf"`     // read-only reference
	InitScript      string `json:"init_script"`       // /opt/etc/init.d/S60nfqws-rework
	OriginalInit    string `json:"original_init"`     // /opt/etc/init.d/S51nfqws2
	OriginalPIDFile string `json:"original_pid_file"` // /opt/var/run/nfqws2.pid
	RuntimeEnvFile  string `json:"runtime_env_file"`
	RuntimeArgsFile string `json:"runtime_args_file"`
	StagingDir      string `json:"staging_dir"`
	BinDir          string `json:"bin_dir"` // managed copies of nfqws2 (updates)
}

type LoggingConfig struct {
	Level     int    `json:"level"` // 0=silent, 1=debug
	DebugFile string `json:"debug_file"`
	AppLog    string `json:"app_log"`
	MaxSizeKB int    `json:"max_size_kb"`
	MaxFiles  int    `json:"max_files"`
}

type WatchdogConfig struct {
	Enabled           bool   `json:"enabled"`
	IntervalSec       int    `json:"interval_sec"`
	RestartOnFail     bool   `json:"restart_on_fail"`
	CheckProcess      bool   `json:"check_process"`
	CheckRules        bool   `json:"check_rules"`
	CheckConnectivity bool   `json:"check_connectivity"`
	ConnectivityURL   string `json:"connectivity_url"`
	CooldownSec       int    `json:"cooldown_sec"`
}

type AutoPickConfig struct {
	Enabled      bool     `json:"enabled"`
	ProbeTimeout int      `json:"probe_timeout_sec"`
	Candidates   []string `json:"candidates"`   // пусто = все стратегии подходящего типа
	ExcludeSets  []string `json:"exclude_sets"` // карточки, которые автоподбор не трогает (временный запрет)
}

type UpdatesConfig struct {
	AutoCheck     bool   `json:"auto_check"`
	AutoDownload  bool   `json:"auto_download"` // только скачать в staging; установка — вручную
	Repo          string `json:"repo"`          // owner/repo для GitHub API
	CheckURL      string `json:"check_url"`     // полный URL API (если пусто — собирается из repo)
	BlobsSource   string `json:"blobs_source"`
	IntervalHours int    `json:"interval_hours"`
	LastCheck     string `json:"last_check,omitempty"`
}

type AuthConfig struct {
	Enabled      bool   `json:"enabled"`
	Username     string `json:"username"`
	PasswordHash string `json:"password_hash"` // sha256 hex от пароля
}

type CatalogItem struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Group       string   `json:"group"`
	Domains     []string `json:"domains"`
	Subnets     []string `json:"subnets"`
	Ports       []string `json:"ports,omitempty"`
	Source      string   `json:"source"` // builtin/manual/imported
	Description string   `json:"description,omitempty"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
}

type Catalog struct {
	Version int           `json:"version"`
	Items   []CatalogItem `json:"items"`
}

type Set struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Enabled          bool      `json:"enabled"`
	CatalogIDs       []string  `json:"catalog_ids"`
	Domains          []string  `json:"domains"`
	Subnets          []string  `json:"subnets"`
	Excludes         []string  `json:"excludes"`            // домены или IP/CIDR, исключаются из обработки
	Protocols        []string  `json:"protocols"`           // tcp, quic, udp; пусто = тип стратегии
	TCPPorts         string    `json:"tcp_ports,omitempty"` // override, nfqws2 notation
	UDPPorts         string    `json:"udp_ports,omitempty"` // override, nfqws2 notation
	StrategyID       string    `json:"strategy_id"`
	StrategyOverride *Strategy `json:"strategy_override,omitempty"`
	Notes            string    `json:"notes,omitempty"`
	CreatedAt        string    `json:"created_at,omitempty"`
	UpdatedAt        string    `json:"updated_at,omitempty"`
}

type SetsFile struct {
	Version int   `json:"version"`
	Sets    []Set `json:"sets"`
}

type Strategy struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Type        string   `json:"type"` // tcp, quic, udp
	Args        string   `json:"args"` // args после фильтров профиля (payload/lua-desync и т.п.)
	Builtin     bool     `json:"builtin"`
	Tags        []string `json:"tags,omitempty"`
	Description string   `json:"description,omitempty"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
}

type StrategiesFile struct {
	Version    int        `json:"version"`
	Strategies []Strategy `json:"strategies"`
}

type RuntimeState struct {
	ServiceRunning  bool      `json:"service_running"`
	PID             int       `json:"pid,omitempty"`
	StartedAt       string    `json:"started_at,omitempty"`
	OriginalRunning bool      `json:"original_running"`
	ActiveProfile   string    `json:"active_profile,omitempty"` // original/rework/none
	LastApply       string    `json:"last_apply,omitempty"`
	LastError       string    `json:"last_error,omitempty"`
	LastWatchdog    string    `json:"last_watchdog,omitempty"`
	LastAutoPick    string    `json:"last_auto_pick,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}
