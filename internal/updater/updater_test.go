package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/peacedeath/nfqws-rework/internal/storage"
)

func TestBinaryVersionMissing(t *testing.T) {
	if got := binaryVersion(""); got != "" {
		t.Fatalf("empty path: %q", got)
	}
	if got := binaryVersion(filepath.Join(t.TempDir(), "no-such-bin")); got != "" {
		t.Fatalf("missing bin: %q", got)
	}
}

func TestFindSHA256(t *testing.T) {
	dir := t.TempDir()
	sum := strings.Repeat("a", 64)
	other := strings.Repeat("b", 64)
	binSum := strings.Repeat("c", 64)
	content := fmt.Sprintf(
		"%s  zapret2-v1.0.9.zip\n%s  zapret2-v1.0.9/binaries/linux-arm64/nfqws2\n%s  zapret2-v1.0.9/binaries/linux-x86_64/nfqws2\n",
		other, binSum, sum,
	)
	path := filepath.Join(dir, "sha256sum.txt")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := findSHA256(path, "zapret2-v1.0.9.zip")
	if err != nil {
		t.Fatalf("findSHA256: %v", err)
	}
	if got != other {
		t.Fatalf("zip hash: got %s want %s", got, other)
	}
	if _, err := findSHA256(path, "zapret2-v1.0.9-openwrt-embedded.tar.gz"); !errors.Is(err, errSHA256NotFound) {
		t.Fatalf("expected errSHA256NotFound for archive, got %v", err)
	}
	got, err = findSHA256BySuffix(path, "/binaries/linux-arm64/nfqws2")
	if err != nil {
		t.Fatalf("findSHA256BySuffix: %v", err)
	}
	if got != binSum {
		t.Fatalf("bin hash: got %s want %s", got, binSum)
	}
	if _, err := findSHA256BySuffix(path, "/binaries/linux-mips/nfqws2"); !errors.Is(err, errSHA256NotFound) {
		t.Fatalf("expected errSHA256NotFound for mips, got %v", err)
	}
}

func makeArchive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, data := range files {
		hdr := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(data))}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractArchive(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "zapret2-v1.0.9-openwrt-embedded.tar.gz")
	data := makeArchive(t, map[string]string{
		"zapret2-v1.0.9/binaries/linux-arm64/nfqws2":                "BIN",
		"zapret2-v1.0.9/binaries/linux-x86_64/nfqws2":               "OTHER",
		"zapret2-v1.0.9/lua/zapret-lib.lua.gz":                      "LUA",
		"zapret2-v1.0.9/lua/zapret-auto.lua.gz":                     "LUA",
		"zapret2-v1.0.9/files/fake/quic_initial_www_google_com.bin": "BLOB",
		"zapret2-v1.0.9/files/fake/readme.txt":                      "SKIP",
	})
	if err := os.WriteFile(archive, data, 0o644); err != nil {
		t.Fatal(err)
	}
	binDst := filepath.Join(dir, "bin.new")
	luaDir := filepath.Join(dir, "lua")
	blobDir := filepath.Join(dir, "blobs")
	// Старый распакованный .lua должен исчезнуть при установке .lua.gz.
	if err := os.MkdirAll(luaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(luaDir, "zapret-lib.lua"), []byte("OLD"), 0o644); err != nil {
		t.Fatal(err)
	}
	luaN, blobN, err := extractArchive(archive, "linux-arm64", binDst, luaDir, blobDir)
	if err != nil {
		t.Fatalf("extractArchive: %v", err)
	}
	if luaN != 2 || blobN != 1 {
		t.Fatalf("counts lua=%d blob=%d", luaN, blobN)
	}
	got, _ := os.ReadFile(binDst)
	if string(got) != "BIN" {
		t.Fatalf("wrong binary extracted: %q", got)
	}
	if _, err := os.Stat(filepath.Join(luaDir, "zapret-lib.lua.gz")); err != nil {
		t.Fatalf("lua not extracted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(luaDir, "zapret-lib.lua")); err == nil {
		t.Fatal("stale uncompressed lua must be removed")
	}
	if _, err := os.Stat(filepath.Join(blobDir, "quic_initial_www_google_com.bin")); err != nil {
		t.Fatalf("blob not extracted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(blobDir, "readme.txt")); err == nil {
		t.Fatal("non-bin file must not be extracted")
	}
	// Архив без бинаря для запрошенной архитектуры — ошибка.
	_, _, err = extractArchive(archive, "linux-mips", filepath.Join(dir, "x"), luaDir, blobDir)
	if err == nil {
		t.Fatal("expected error for missing arch")
	}
}

func newTestUpdater(t *testing.T) (*Updater, *storage.Store) {
	t.Helper()
	st := storage.New(t.TempDir())
	if err := st.EnsureLayout(); err != nil {
		t.Fatal(err)
	}
	cfg, err := st.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	base := st.Base()
	cfg.Paths.DataDir = base
	cfg.Paths.StagingDir = filepath.Join(base, "staging")
	cfg.Paths.BinDir = filepath.Join(base, "bin")
	cfg.Paths.ManagedLuaDir = filepath.Join(base, "lua")
	cfg.Paths.ManagedBlobsDir = filepath.Join(base, "blobs")
	if err := st.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	return New(st, nil), st
}

func TestCheckAndApplyChecksumMismatch(t *testing.T) {
	archiveData := makeArchive(t, map[string]string{
		"zapret2-v2.0.0/binaries/" + archName() + "/nfqws2": "BIN",
		"zapret2-v2.0.0/lua/zapret-lib.lua.gz":              "LUA",
	})
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/release", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v2.0.0",
			"body":     "notes",
			"html_url": "https://example.invalid",
			"assets": []map[string]any{
				{"name": "zapret2-v2.0.0-openwrt-embedded.tar.gz", "size": len(archiveData), "browser_download_url": srv.URL + "/archive.tar.gz"},
				{"name": "sha256sum.txt", "size": 100, "browser_download_url": srv.URL + "/sha256sum.txt"},
			},
		})
	})
	mux.HandleFunc("/archive.tar.gz", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archiveData)
	})
	mux.HandleFunc("/sha256sum.txt", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "%s  zapret2-v2.0.0/binaries/%s/nfqws2\n", strings.Repeat("0", 64), archName())
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	u, st := newTestUpdater(t)
	cfg, _ := st.LoadConfig()
	cfg.Updates.CheckURL = srv.URL + "/release"
	if err := st.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}

	res, err := u.Check(t.Context())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.LatestVersion != "v2.0.0" || !res.UpdateAvailable {
		t.Fatalf("unexpected check result: %+v", res)
	}
	if res.Recommended != "zapret2-v2.0.0-openwrt-embedded.tar.gz" {
		t.Fatalf("recommended=%q", res.Recommended)
	}
	if _, err := u.LastCheck(); err != nil {
		t.Fatalf("LastCheck: %v", err)
	}

	// Неверная sha256 — установка должна быть отвергнута, бинарь не создан.
	if _, err := u.Apply(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("expected sha256 mismatch, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(st.Base(), "bin", "nfqws2")); err == nil {
		t.Fatal("binary must not be installed on checksum mismatch")
	}
}

func TestApplyRejectsTamperedArchive(t *testing.T) {
	// Проверяем, что при совпадении sha256 установка доходит до проверки ELF
	// (на не-Linux бинарь не запустится, поэтому ошибка проверки ожидаема и безопасна).
	binData := "\x7fELF-not-really"
	archiveData := makeArchive(t, map[string]string{
		"zapret2-v2.0.0/binaries/" + archName() + "/nfqws2": binData,
	})
	sum := sha256.Sum256([]byte(binData))
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/release", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v2.0.0",
			"assets": []map[string]any{
				{"name": "zapret2-v2.0.0-openwrt-embedded.tar.gz", "size": len(archiveData), "browser_download_url": srv.URL + "/a.tar.gz"},
				{"name": "sha256sum.txt", "size": 100, "browser_download_url": srv.URL + "/sha256sum.txt"},
			},
		})
	})
	mux.HandleFunc("/a.tar.gz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(archiveData) })
	mux.HandleFunc("/sha256sum.txt", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "%s  zapret2-v2.0.0/binaries/%s/nfqws2\n", hex.EncodeToString(sum[:]), archName())
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	u, st := newTestUpdater(t)
	cfg, _ := st.LoadConfig()
	cfg.Updates.CheckURL = srv.URL + "/release"
	_ = st.SaveConfig(cfg)
	if _, err := u.Check(t.Context()); err != nil {
		t.Fatalf("Check: %v", err)
	}
	_, err := u.Apply(t.Context(), "")
	if err == nil {
		t.Fatalf("expected error installing fake ELF, got nil")
	}
	if _, statErr := os.Stat(filepath.Join(st.Base(), "bin", "nfqws2")); statErr == nil {
		t.Fatal("binary must not be installed when verification fails")
	}
}
