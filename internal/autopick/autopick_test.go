package autopick

import (
	"context"
	"reflect"
	"testing"

	"github.com/peacedeath/nfqws-rework/internal/config"
	"github.com/peacedeath/nfqws-rework/internal/storage"
)

func TestProbeTargets(t *testing.T) {
	cat := config.Catalog{Items: []config.CatalogItem{
		{ID: "yt", Domains: []string{"googlevideo.com", "*.youtube.com"}},
	}}
	set := config.Set{
		CatalogIDs: []string{"yt"},
		Domains:    []string{"example.com", "EXAMPLE.COM", "skip.example.com"},
		Excludes:   []string{"skip.example.com"},
	}
	got := probeTargets(set, cat)
	want := []string{"example.com", "googlevideo.com", "youtube.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestProbeTargetsLimitsToThreeAndSkipsSubnets(t *testing.T) {
	set := config.Set{
		Domains: []string{"a.example", "b.example", "c.example", "d.example"},
		Subnets: []string{"10.0.0.0/8"},
	}
	got := probeTargets(set, config.Catalog{})
	if len(got) != 3 {
		t.Fatalf("want 3 targets, got %v", got)
	}
}

func TestHistoryMissingFileIsEmpty(t *testing.T) {
	p := &Picker{store: newTestStore(t)}
	h, err := p.History()
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if len(h.Runs) != 0 {
		t.Fatalf("want empty history, got %+v", h)
	}
}

func TestRunRejectsWhenServiceInactive(t *testing.T) {
	st := newTestStore(t)
	if _, err := st.LoadConfig(); err != nil {
		t.Fatal(err)
	}
	cfg, _ := st.LoadConfig()
	cfg.AutoPick.Enabled = true
	if err := st.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	p := New(st, nil, fakeRunner{active: false})
	run, err := p.Run(t.Context(), "youtube-tcp")
	if err == nil {
		t.Fatalf("expected error, got run %+v", run)
	}
	if run.Status != "error" {
		t.Fatalf("status=%q", run.Status)
	}
	// Неудачный прогон должен попасть в историю.
	h, _ := p.History()
	if len(h.Runs) != 1 {
		t.Fatalf("history not saved: %+v", h)
	}
}

type fakeRunner struct{ active bool }

func (f fakeRunner) ApplyCandidate(ctx context.Context, setID, strategyID string) error {
	return nil
}
func (f fakeRunner) Restore(ctx context.Context) error { return nil }
func (f fakeRunner) ServiceActive() bool               { return f.active }

func newTestStore(t *testing.T) *storage.Store {
	t.Helper()
	s := storage.New(t.TempDir())
	if err := s.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	return s
}
