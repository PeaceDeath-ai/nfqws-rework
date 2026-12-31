package config

import (
	"strings"
	"testing"
)

func TestDefaultConfigValid(t *testing.T) {
	cfg := DefaultConfig()
	if err := ValidateConfig(cfg); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	if err := ValidateStrategiesFile(DefaultStrategies()); err != nil {
		t.Fatalf("default strategies invalid: %v", err)
	}
	if err := ValidateCatalog(DefaultCatalog()); err != nil {
		t.Fatalf("default catalog invalid: %v", err)
	}
	sets := DefaultSets()
	for _, s := range sets.Sets {
		if err := ValidateSet(s); err != nil {
			t.Fatalf("default set invalid: %v", err)
		}
	}
	if err := ValidateReferences(sets, DefaultStrategies(), DefaultCatalog()); err != nil {
		t.Fatalf("default refs invalid: %v", err)
	}
}

func TestBuiltinCatalogExpanded(t *testing.T) {
	c := DefaultCatalog()
	if c.Version != CatalogVersion {
		t.Fatalf("version=%d want %d", c.Version, CatalogVersion)
	}
	if len(c.Items) < 50 {
		t.Fatalf("builtin catalog too small: %d items", len(c.Items))
	}
	byID := map[string]CatalogItem{}
	for _, it := range c.Items {
		byID[it.ID] = it
	}
	for _, want := range []string{"youtube", "twitch", "github", "openai", "steam", "cloudflare", "telegram", "discord", "whatsapp", "yt-video", "yt-web", "yt-api"} {
		if _, ok := byID[want]; !ok {
			t.Errorf("builtin catalog missing %q", want)
		}
	}
	if got := byID["youtube"].Group; got != "social" {
		t.Errorf("youtube group=%q, want social", got)
	}
	if len(byID["telegram"].Subnets) == 0 {
		t.Error("telegram must keep subnets")
	}
	if len(byID["twitch"].Domains) < 5 {
		t.Errorf("twitch domains=%d, want >=5", len(byID["twitch"].Domains))
	}
}

func TestUpgradeCatalogFromV1(t *testing.T) {
	old := Catalog{Version: 1, Items: []CatalogItem{
		{ID: "yt-video", Name: "YouTube Video CDN", Group: "video", Source: "builtin", Domains: []string{"googlevideo.com"}},
		{ID: "telegram", Name: "Telegram", Group: "messenger", Source: "builtin",
			Domains: []string{"t.me"}, Subnets: []string{"149.154.160.0/20"}},
		{ID: "my-site", Name: "My Site", Group: "other", Source: "manual", Domains: []string{"example.com"}},
	}}
	got, changed := UpgradeCatalog(old)
	if !changed {
		t.Fatal("expected changed=true")
	}
	if got.Version != CatalogVersion {
		t.Fatalf("version=%d want %d", got.Version, CatalogVersion)
	}
	byID := map[string]CatalogItem{}
	for _, it := range got.Items {
		byID[it.ID] = it
	}
	if _, ok := byID["twitch"]; !ok {
		t.Error("builtin services must be added")
	}
	if byID["yt-video"].Group != "media" {
		t.Errorf("yt-video group=%q, want media", byID["yt-video"].Group)
	}
	if byID["telegram"].Group != "social" {
		t.Errorf("telegram group=%q, want social", byID["telegram"].Group)
	}
	found := false
	for _, sn := range byID["telegram"].Subnets {
		if sn == "149.154.160.0/20" {
			found = true
		}
	}
	if !found {
		t.Errorf("telegram subnets lost: %v", byID["telegram"].Subnets)
	}
	if _, ok := byID["my-site"]; !ok {
		t.Error("manual item must be preserved")
	}
	if _, changed2 := UpgradeCatalog(got); changed2 {
		t.Error("second upgrade must be a no-op")
	}
}

func TestMarksMustNotCollideWithOriginal(t *testing.T) {
	cases := []string{
		"0x40000000/0x40000000", // processed оригинал
		"0x20000000/0x20000000", // exclude оригинал
		"0x40010000/0x40010000", // старый косячный дефолт
		"0x00000001/0x00000001", // младшие биты политик Keenetic
		"0x10000000/0x00000000", // нулевая маска
		"0x30000000/0x10000000", // value не подмножество маски
		"0x10000000",            // нет маски
	}
	for _, mk := range cases {
		cfg := DefaultConfig()
		cfg.Service.Mark = mk
		if err := ValidateConfig(cfg); err == nil {
			t.Errorf("mark %q accepted, want error", mk)
		}
	}
	cfg := DefaultConfig()
	cfg.Service.Mark = DefaultMark
	cfg.Service.ExcludeMark = DefaultMark
	if err := ValidateConfig(cfg); err == nil {
		t.Errorf("overlapping marks accepted")
	}
}

func TestStrategyRejectsDangerousFlags(t *testing.T) {
	bad := []string{
		"--new --lua-desync=drop",
		"--lua-desync=fake --qnum=5",
		"--lua-desync=fake --uid=0",
		"--filter-udp=443 --lua-desync=drop",
		"--hostlist=/etc/passwd --lua-desync=drop",
		"--lua-desync=fake --fwmark=0x1",
	}
	for _, args := range bad {
		s := DefaultStrategies().Strategies[0]
		s.Args = args
		if err := ValidateStrategy(s); err == nil {
			t.Errorf("args %q accepted, want error", args)
		}
	}
	s := DefaultStrategies().Strategies[0]
	s.Args = "--lua-desync=drop"
	if err := ValidateStrategy(s); err != nil {
		t.Errorf("valid strategy rejected: %v", err)
	}
}

func TestSetValidation(t *testing.T) {
	base := Set{ID: "s1", Name: "S1", StrategyID: "tcp-fake-multisplit-google", Protocols: []string{"tcp"}}
	if err := ValidateSet(base); err != nil {
		t.Fatalf("valid set rejected: %v", err)
	}
	for name, mutate := range map[string]func(*Set){
		"bad id":       func(s *Set) { s.ID = "Bad ID!" },
		"bad protocol": func(s *Set) { s.Protocols = []string{"icmp"} },
		"bad domain":   func(s *Set) { s.Domains = []string{"http://example.com/x"} },
		"bad subnet":   func(s *Set) { s.Subnets = []string{"10.0.0.300"} },
		"bad exclude":  func(s *Set) { s.Excludes = []string{"не домен"} },
		"bad ports":    func(s *Set) { s.TCPPorts = "443-80" },
		"no strategy":  func(s *Set) { s.StrategyID = "" },
	} {
		s := base
		mutate(&s)
		if err := ValidateSet(s); err == nil {
			t.Errorf("%s: accepted invalid set", name)
		}
	}
}

func TestPortsForIptables(t *testing.T) {
	if got := PortsForIptables("443,590-600,3478-3481"); got != "443,590:600,3478:3481" {
		t.Fatalf("got %q", got)
	}
}

func TestSlugFromName(t *testing.T) {
	cases := map[string]string{
		"YouTube TCP": "youtube-tcp",
		"Игры / UDP":  "igry-udp",
		"  a__b  ":    "a__b",
		"!!!":         "",
	}
	for in, want := range cases {
		if got := SlugFromName(in); got != want {
			t.Errorf("SlugFromName(%q)=%q want %q", in, got, want)
		}
	}
}

func TestNormalizeSetDedup(t *testing.T) {
	s := Set{ID: " A B ", Name: " x ", Domains: []string{"Example.com", "example.com", " "}, Protocols: []string{"TCP", "tcp"}}
	NormalizeSet(&s)
	if s.ID != "a-b" || len(s.Domains) != 1 || s.Domains[0] != "example.com" || len(s.Protocols) != 1 || s.Protocols[0] != "tcp" {
		t.Fatalf("normalized=%+v", s)
	}
}

func TestValidateAuthHash(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Auth.Enabled = true
	cfg.Auth.PasswordHash = "not-a-hash"
	err := ValidateConfig(cfg)
	if err == nil || !strings.Contains(err.Error(), "password_hash") {
		t.Fatalf("expected password_hash error, got %v", err)
	}
}
