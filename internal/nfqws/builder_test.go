package nfqws

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/peacedeath/nfqws-rework/internal/config"
)

func testConfig(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.Paths.DataDir = dir
	cfg.Paths.ListsDir = filepath.Join(dir, "lists")
	cfg.Paths.BlobsDir = filepath.Join(dir, "blobs")
	cfg.Paths.LuaDir = filepath.Join(dir, "lua")
	cfg.Paths.LogDir = filepath.Join(dir, "log")
	cfg.Paths.ManagedLuaDir = filepath.Join(dir, "managed-lua")
	cfg.Paths.ManagedBlobsDir = filepath.Join(dir, "managed-blobs")
	for _, d := range []string{cfg.Paths.BlobsDir, cfg.Paths.LuaDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	for _, n := range []string{"quic_initial", "tls_clienthello"} {
		if err := os.WriteFile(filepath.Join(cfg.Paths.BlobsDir, n+".bin"), []byte("blob"), 0o644); err != nil {
			t.Fatalf("write blob %s: %v", n, err)
		}
	}
	for _, n := range []string{"zapret-lib.lua", "zapret-antidpi.lua", "zapret-auto.lua"} {
		if err := os.WriteFile(filepath.Join(cfg.Paths.LuaDir, n), []byte("-- lua"), 0o644); err != nil {
			t.Fatalf("write lua %s: %v", n, err)
		}
	}
	return cfg
}

func TestManagedLuaAndBlobsOverride(t *testing.T) {
	cfg := testConfig(t)
	if err := os.MkdirAll(cfg.Paths.ManagedLuaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"zapret-lib.lua.gz", "zapret-antidpi.lua.gz", "zapret-auto.lua.gz"} {
		if err := os.WriteFile(filepath.Join(cfg.Paths.ManagedLuaDir, n), []byte("gz"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(cfg.Paths.ManagedBlobsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.Paths.ManagedBlobsDir, "tls_clienthello.bin"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Build(cfg, config.Catalog{}, config.SetsFile{}, config.DefaultStrategies())
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	wantLua := "--lua-init=@" + filepath.ToSlash(filepath.Join(cfg.Paths.ManagedLuaDir, "zapret-lib.lua"))
	wantTLS := "--blob=tls_clienthello:@" + filepath.ToSlash(filepath.Join(cfg.Paths.ManagedBlobsDir, "tls_clienthello.bin"))
	wantQUIC := "--blob=quic_initial:@" + filepath.ToSlash(filepath.Join(cfg.Paths.BlobsDir, "quic_initial.bin"))
	joined := strings.Join(res.Args, "\n")
	for _, want := range []string{wantLua, wantTLS, wantQUIC} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q\nargs:\n%s", want, joined)
		}
	}
}

func TestBuildDefaults(t *testing.T) {
	cfg := testConfig(t)
	res, err := Build(cfg, config.DefaultCatalog(), config.DefaultSets(), config.DefaultStrategies())
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", res.Warnings)
	}
	if len(res.Profiles) != 3 {
		t.Fatalf("expected 3 profiles, got %d: %+v", len(res.Profiles), res.Profiles)
	}
	cmd := res.Command
	for _, want := range []string{
		"--qnum=301", "--fwmark=0x10000000",
		"--filter-tcp=80,443,1984,2053,2083,2087,2096,5222,8443",
		"--filter-l7=http,tls,mtproto", "--lua-desync=http_methodeol:badsum",
		"--filter-udp=443 --filter-l7=quic",
		"--hostlist=", "--new",
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("command missing %q\n%s", want, cmd)
		}
	}
	if strings.HasSuffix(strings.TrimSpace(cmd), "--new") {
		t.Errorf("command must not end with --new")
	}
	// В режиме auto без доступного бинаря опция fastpath не добавляется.
	if strings.Contains(cmd, "--fastpath-workaround") {
		t.Errorf("auto mode without binary must not add fastpath option: %s", cmd)
	}
	if strings.Contains(cmd, "@@") {
		t.Errorf("double @ in debug path: %s", cmd)
	}
	// UDP-профиль без целей должен генерироваться без hostlist и без порта 443.
	var udp ProfileInfo
	for _, p := range res.Profiles {
		if p.Protocol == "udp" {
			udp = p
		}
	}
	if udp.Mode != "all" {
		t.Errorf("udp profile mode=%q, want all", udp.Mode)
	}
	if strings.Contains(udp.Ports, "443") {
		t.Errorf("udp profile must not include 443: %s", udp.Ports)
	}
	// Списки YouTube должны быть записаны.
	for _, f := range []string{"youtube-tcp.hostlist.txt", "youtube-tcp.exclude.hostlist.txt"} {
		if _, err := os.Stat(filepath.Join(cfg.Paths.ListsDir, f)); err != nil && !strings.Contains(f, "exclude") {
			t.Errorf("list file %s: %v", f, err)
		}
	}
	hostData, _ := os.ReadFile(filepath.Join(cfg.Paths.ListsDir, "youtube-tcp.hostlist.txt"))
	if !strings.Contains(string(hostData), "youtubei.googleapis.com") {
		t.Errorf("youtube api domain missing in hostlist: %s", hostData)
	}
	hostArgs := map[string]int{}
	for _, a := range res.Args {
		if strings.HasPrefix(a, "--hostlist=") {
			hostArgs[a]++
		}
	}
	for _, id := range []string{"youtube-tcp", "youtube-quic"} {
		want := "--hostlist=" + filepath.ToSlash(filepath.Join(cfg.Paths.ListsDir, id+".hostlist.txt"))
		if hostArgs[want] != 1 {
			t.Errorf("missing %s in built args\nargs: %v", want, res.Args)
		}
	}
}

func TestFastpathWorkaroundModes(t *testing.T) {
	for _, tc := range []struct {
		mode string
		want bool
	}{
		{"on", true},
		{"off", false},
	} {
		cfg := testConfig(t)
		cfg.Service.FastpathWorkaround = tc.mode
		res, err := Build(cfg, config.Catalog{}, config.SetsFile{}, config.DefaultStrategies())
		if err != nil {
			t.Fatalf("mode %s: build: %v", tc.mode, err)
		}
		has := false
		for _, a := range res.Args {
			if a == "--fastpath-workaround=auto" {
				has = true
			}
		}
		if has != tc.want {
			t.Errorf("mode %s: fastpath option present=%v, want %v", tc.mode, has, tc.want)
		}
	}
}

func TestBuildExcludesAndOverrides(t *testing.T) {
	cfg := testConfig(t)
	cfg.Network.TCPPorts = "443,8443"
	sets := config.SetsFile{Version: 1, Sets: []config.Set{{
		ID: "custom", Name: "Custom", Enabled: true,
		Domains:    []string{"Example.COM", "example.com", "sub.example.com"},
		Subnets:    []string{"10.0.0.0/24"},
		Excludes:   []string{"sub.example.com", "10.0.0.5"},
		Protocols:  []string{"tcp"},
		TCPPorts:   "443",
		StrategyID: "tcp-fake-multisplit-google",
	}}}
	res, err := Build(cfg, config.Catalog{}, sets, config.DefaultStrategies())
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(res.Profiles) != 1 {
		t.Fatalf("profiles=%d", len(res.Profiles))
	}
	cmd := res.Command
	for _, want := range []string{
		"--filter-tcp=443 --filter-l7=http,tls,mtproto",
		"--hostlist=" + filepath.ToSlash(filepath.Join(cfg.Paths.ListsDir, "custom.hostlist.txt")),
		"--ipset=" + filepath.ToSlash(filepath.Join(cfg.Paths.ListsDir, "custom.ipset.txt")),
		"--hostlist-exclude=" + filepath.ToSlash(filepath.Join(cfg.Paths.ListsDir, "custom.exclude.hostlist.txt")),
		"--ipset-exclude=" + filepath.ToSlash(filepath.Join(cfg.Paths.ListsDir, "custom.exclude.ipset.txt")),
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("command missing %q\n%s", want, cmd)
		}
	}
	dom, _ := os.ReadFile(filepath.Join(cfg.Paths.ListsDir, "custom.hostlist.txt"))
	if strings.Count(string(dom), "example.com") != 2 { // example.com + sub.example.com
		t.Errorf("unexpected domain list:\n%s", dom)
	}
	exc, _ := os.ReadFile(filepath.Join(cfg.Paths.ListsDir, "custom.exclude.hostlist.txt"))
	if strings.TrimSpace(string(exc)) != "sub.example.com" {
		t.Errorf("unexpected exclude list: %q", exc)
	}
}

func TestBuildSkipsMismatchedProtocol(t *testing.T) {
	cfg := testConfig(t)
	sets := config.SetsFile{Version: 1, Sets: []config.Set{{
		ID: "mix", Name: "Mix", Enabled: true, Domains: []string{"example.com"},
		Protocols: []string{"tcp", "quic"}, StrategyID: "tcp-hostfakesplit",
	}}}
	res, err := Build(cfg, config.Catalog{}, sets, config.DefaultStrategies())
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(res.Profiles) != 1 || res.Profiles[0].Protocol != "tcp" {
		t.Fatalf("profiles=%+v", res.Profiles)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "не совпадает") {
		t.Fatalf("warnings=%v", res.Warnings)
	}
}

func TestDebugAtNotDoubled(t *testing.T) {
	cfg := testConfig(t)
	cfg.Logging.Level = 1
	cfg.Logging.DebugFile = "@/opt/var/log/nfqws-rework/debug.log"
	res, err := Build(cfg, config.Catalog{}, config.SetsFile{}, config.DefaultStrategies())
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if !strings.Contains(res.Command, "--debug=@/opt/var/log/nfqws-rework/debug.log") || strings.Contains(res.Command, "@@") {
		t.Fatalf("bad debug arg: %s", res.Command)
	}
}
