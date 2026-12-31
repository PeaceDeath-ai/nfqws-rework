package service

import (
	"os"
	"strings"
	"testing"

	"github.com/peacedeath/nfqws-rework/internal/config"
	"github.com/peacedeath/nfqws-rework/internal/storage"
)

func TestWriteEnvFileQuotesAndPorts(t *testing.T) {
	dir := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.Paths.RuntimeEnvFile = dir + "/service.env"
	cfg.Service.PolicyName = "my 'policy'"
	cfg.Service.Enabled = true
	cfg.Network.UDPPorts = "443,590-600,1400"

	argsFile := dir + "/nfqws2.args"
	if err := WriteEnvFile(cfg.Paths.RuntimeEnvFile, cfg, argsFile); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(cfg.Paths.RuntimeEnvFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	checks := []string{
		"SERVICE_ENABLED=1\n",
		"ARGS_FILE='" + argsFile + "'\n",
		"POLICY_NAME='my '\\''policy'\\'''\n",
		"MARK_PROCESSED='0x10000000/0x10000000'\n",
		"MARK_EXCLUDE='0x80000000/0x80000000'\n",
		"NFQUEUE_NUM=301\n",
		"CHAIN_PREFIX='nfqwsr'\n",
	}
	for _, want := range checks {
		if !strings.Contains(text, want) {
			t.Errorf("env file missing %q\n%s", want, text)
		}
	}
	// UDP-порты для iptables должны быть в нотации с двоеточием.
	if !strings.Contains(text, "UDP_PORTS='443,590:600,1400'\n") {
		t.Errorf("UDP_PORTS not converted for iptables:\n%s", text)
	}
}

func TestStatusSimulateDefaults(t *testing.T) {
	st := storage.New(t.TempDir())
	if err := st.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LoadConfig(); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, nil, true)
	got := m.Status()
	if got.ActiveProfile != "none" {
		t.Fatalf("active_profile=%q", got.ActiveProfile)
	}
	if got.QueueNum != 301 {
		t.Fatalf("queue=%d", got.QueueNum)
	}
	if m.ServiceActive() {
		t.Fatal("service must not be active initially")
	}
}

func TestWatchdogDisabledSkips(t *testing.T) {
	st := storage.New(t.TempDir())
	if err := st.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LoadConfig(); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, nil, true)
	res := m.WatchdogCheck(t.Context())
	if res.Action != "skipped" {
		t.Fatalf("unexpected watchdog result: %+v", res)
	}
}
