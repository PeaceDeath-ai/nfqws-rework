package updater

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/peacedeath/nfqws-rework/internal/applog"
	"github.com/peacedeath/nfqws-rework/internal/storage"
)

const (
	checkFile    = "runtime/updates_check.json"
	upstreamFile = "runtime/upstream.json"
	maxAssetSize = 200 << 20
)

type Asset struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	URL  string `json:"url"`
}

type CheckResult struct {
	CurrentVersion  string  `json:"current_version"`
	LatestVersion   string  `json:"latest_version"`
	UpdateAvailable bool    `json:"update_available"`
	Tag             string  `json:"tag"`
	Notes           string  `json:"notes"`
	HTMLURL         string  `json:"html_url"`
	Assets          []Asset `json:"assets"`
	Recommended     string  `json:"recommended_asset"`
	CheckedAt       string  `json:"checked_at"`
}

type Upstream struct {
	InstalledTag string `json:"installed_tag,omitempty"`
	Asset        string `json:"asset,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	InstalledAt  string `json:"installed_at,omitempty"`
	BinaryPath   string `json:"binary_path,omitempty"`
}

type ApplyResult struct {
	Message      string `json:"message"`
	InstalledTag string `json:"installed_tag"`
	BinaryPath   string `json:"binary_path"`
	LuaFiles     int    `json:"lua_files"`
	BlobFiles    int    `json:"blob_files"`
}

type Updater struct {
	store *storage.Store
	log   *applog.Logger
	// client — отдельный HTTP-клиент загрузок; в тестах подменяется.
	client *http.Client
}

func New(store *storage.Store, log *applog.Logger) *Updater {
	return &Updater{store: store, log: log, client: &http.Client{Timeout: 180 * time.Second}}
}

func archName() string {
	switch runtime.GOARCH {
	case "arm64":
		return "linux-arm64"
	case "amd64":
		return "linux-x86_64"
	case "386":
		return "linux-x86"
	case "arm":
		return "linux-arm"
	case "mipsle":
		return "linux-mipsel"
	case "mips":
		return "linux-mips"
	case "mips64":
		return "linux-mips64"
	case "mips64le":
		return "linux-mips64el"
	case "riscv64":
		return "linux-riscv64"
	case "ppc":
		return "linux-ppc"
	default:
		return "linux-" + runtime.GOARCH
	}
}

func (u *Updater) Installed() Upstream {
	var up Upstream
	_ = u.store.LoadJSON(upstreamFile, &up)
	return up
}

func (u *Updater) LastCheck() (CheckResult, error) {
	var res CheckResult
	err := u.store.LoadJSON(checkFile, &res)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return res, nil
		}
		return res, err
	}
	return res, nil
}

func (u *Updater) Check(ctx context.Context) (CheckResult, error) {
	cfg, err := u.store.LoadConfig()
	if err != nil {
		return CheckResult{}, err
	}
	url := strings.TrimSpace(cfg.Updates.CheckURL)
	if url == "" && cfg.Updates.Repo != "" {
		url = "https://api.github.com/repos/" + cfg.Updates.Repo + "/releases/latest"
	}
	if url == "" {
		return CheckResult{}, errors.New("не задан updates.repo / updates.check_url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return CheckResult{}, err
	}
	req.Header.Set("User-Agent", "nfqws-rework/1.0")
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return CheckResult{}, fmt.Errorf("GitHub API: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return CheckResult{}, fmt.Errorf("GitHub API вернул HTTP %d (лимит запросов?)", resp.StatusCode)
	}
	var gh struct {
		TagName string `json:"tag_name"`
		Name    string `json:"name"`
		Body    string `json:"body"`
		HTMLURL string `json:"html_url"`
		Assets  []struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&gh); err != nil {
		return CheckResult{}, fmt.Errorf("разбор ответа GitHub: %w", err)
	}
	up := u.Installed()
	current := up.InstalledTag
	if current == "" {
		// Установленных через rework обновлений ещё не было — определяем версию по бинарю.
		current = binaryVersion(cfg.Service.BinaryPath)
	}
	if current == "" {
		current = "не отслеживается"
	}
	res := CheckResult{
		CurrentVersion:  current,
		LatestVersion:   gh.TagName,
		UpdateAvailable: current != gh.TagName,
		Tag:             gh.TagName,
		Notes:           gh.Body,
		HTMLURL:         gh.HTMLURL,
		CheckedAt:       time.Now().UTC().Format(time.RFC3339),
	}
	if len(res.Notes) > 4000 {
		res.Notes = res.Notes[:4000]
	}
	for _, a := range gh.Assets {
		res.Assets = append(res.Assets, Asset{Name: a.Name, Size: a.Size, URL: a.URL})
		if a.Name == "zapret2-"+gh.TagName+"-openwrt-embedded.tar.gz" {
			res.Recommended = a.Name
		}
	}
	if res.Recommended == "" {
		for _, a := range res.Assets {
			if strings.Contains(a.Name, "openwrt-embedded") && strings.HasSuffix(a.Name, ".tar.gz") {
				res.Recommended = a.Name
				break
			}
		}
	}
	if err := u.store.SaveJSONAtomic(checkFile, res); err != nil {
		return res, fmt.Errorf("сохранение результата: %w", err)
	}
	if u.log != nil {
		u.log.Printf("updates check: latest=%s installed=%s", res.LatestVersion, res.CurrentVersion)
	}
	return res, nil
}

// binaryVersion запускает `<bin> --version` и вытаскивает первую версию вида vX.Y.Z.
func binaryVersion(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, path, "--version").CombinedOutput()
	if err != nil && len(out) == 0 {
		return ""
	}
	for _, f := range strings.Fields(string(out)) {
		if len(f) > 1 && f[0] == 'v' && f[1] >= '0' && f[1] <= '9' {
			return strings.TrimRight(f, ".,;()")
		}
	}
	return ""
}

// Apply скачивает openwrt-embedded архив (или указанный ассет), проверяет sha256,
// кладёт бинарь/lua/blobs в managed-каталоги rework с бэкапом.
func (u *Updater) Apply(ctx context.Context, assetName string) (ApplyResult, error) {
	cfg, err := u.store.LoadConfig()
	if err != nil {
		return ApplyResult{}, err
	}
	check, err := u.LastCheck()
	if err != nil {
		return ApplyResult{}, err
	}
	if check.Tag == "" {
		return ApplyResult{}, errors.New("нет данных о релизе: сначала выполните проверку обновлений")
	}
	if assetName == "" {
		assetName = check.Recommended
	}
	var asset *Asset
	for i := range check.Assets {
		if check.Assets[i].Name == assetName {
			asset = &check.Assets[i]
			break
		}
	}
	if asset == nil {
		return ApplyResult{}, fmt.Errorf("ассет %q не найден в релизе %s", assetName, check.Tag)
	}
	if asset.Size > maxAssetSize {
		return ApplyResult{}, fmt.Errorf("ассет подозрительно большой: %d байт", asset.Size)
	}

	stagingDir := cfg.Paths.StagingDir
	if stagingDir == "" {
		stagingDir = filepath.Join(cfg.Paths.DataDir, "staging")
	}
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return ApplyResult{}, err
	}
	archivePath := filepath.Join(stagingDir, asset.Name)

	u.logf("updates: download %s", asset.URL)
	sum, err := u.download(ctx, asset.URL, archivePath, false)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("скачивание: %w", err)
	}

	// sha256sum.txt релиза (если ассет есть): хеши архивов и/или отдельных бинарников.
	// В релизах zapret2 там лежат записи вида "<sha>  zapret2-<tag>/binaries/<os>/<tool>",
	// поэтому хеш архива проверяется только при наличии записи, а бинарь — отдельно ниже.
	shaPath := ""
	for _, a := range check.Assets {
		if a.Name == "sha256sum.txt" {
			p := filepath.Join(stagingDir, "sha256sum.txt")
			if _, err := u.download(ctx, a.URL, p, true); err != nil {
				return ApplyResult{}, fmt.Errorf("скачивание sha256sum.txt: %w", err)
			}
			shaPath = p
			break
		}
	}
	if shaPath != "" {
		if expected, err := findSHA256(shaPath, asset.Name); err == nil {
			if !strings.EqualFold(expected, sum) {
				_ = os.Remove(archivePath)
				return ApplyResult{}, fmt.Errorf("sha256 архива не совпадает: ожидалось %s, получено %s", expected, sum)
			}
		} else if !errors.Is(err, errSHA256NotFound) {
			return ApplyResult{}, err
		} else {
			u.logf("updates: в sha256sum.txt нет хеша архива %s; проверю бинарь", asset.Name)
		}
	}

	// Бэкап текущих managed-файлов.
	stamp := time.Now().UTC().Format("20060102-150405")
	backupDir := filepath.Join(cfg.Paths.DataDir, "backups", "update-"+stamp)
	for _, d := range []string{cfg.Paths.BinDir, cfg.Paths.ManagedLuaDir, cfg.Paths.ManagedBlobsDir} {
		_ = backupDirCopy(d, backupDir, cfg.Paths.DataDir)
	}

	arch := archName()
	binDir := cfg.Paths.BinDir
	if binDir == "" {
		binDir = filepath.Join(cfg.Paths.DataDir, "bin")
	}
	binTarget := filepath.Join(binDir, "nfqws2")
	binTmp := binTarget + ".new"
	_ = os.Remove(binTmp)
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return ApplyResult{}, err
	}

	// Распаковка: бинарь, lua, blobs.
	luaCount, blobCount, err := extractArchive(archivePath, arch, binTmp, cfg.Paths.ManagedLuaDir, cfg.Paths.ManagedBlobsDir)
	if err != nil {
		_ = os.Remove(binTmp)
		return ApplyResult{}, err
	}
	// Сверяем sha256 извлечённого бинаря с sha256sum.txt релиза.
	if shaPath != "" {
		expected, err := findSHA256BySuffix(shaPath, "/binaries/"+arch+"/nfqws2")
		if err != nil {
			if !errors.Is(err, errSHA256NotFound) {
				_ = os.Remove(binTmp)
				return ApplyResult{}, err
			}
			u.logf("updates: в sha256sum.txt нет хеша binaries/%s/nfqws2 — сверка бинаря пропущена", arch)
		} else {
			got, err := fileSHA256(binTmp)
			if err != nil {
				_ = os.Remove(binTmp)
				return ApplyResult{}, err
			}
			if !strings.EqualFold(expected, got) {
				_ = os.Remove(binTmp)
				return ApplyResult{}, fmt.Errorf("sha256 бинаря не совпадает: ожидалось %s, получено %s", expected, got)
			}
		}
	}
	// Проверяем, что новый бинарь запускается на этой машине.
	if err := verifyBinary(ctx, binTmp); err != nil {
		_ = os.Remove(binTmp)
		return ApplyResult{}, fmt.Errorf("новый бинарь не прошёл проверку: %w", err)
	}
	if err := os.Chmod(binTmp, 0o755); err != nil {
		return ApplyResult{}, err
	}
	if err := os.Rename(binTmp, binTarget); err != nil {
		return ApplyResult{}, err
	}

	up := Upstream{
		InstalledTag: check.Tag,
		Asset:        asset.Name,
		SHA256:       sum,
		InstalledAt:  time.Now().UTC().Format(time.RFC3339),
		BinaryPath:   binTarget,
	}
	if err := u.store.SaveJSONAtomic(upstreamFile, up); err != nil {
		return ApplyResult{}, err
	}
	check.CurrentVersion = check.Tag
	check.UpdateAvailable = false
	_ = u.store.SaveJSONAtomic(checkFile, check)

	// Переключаем конфиг на managed-бинарь (применение — за пользователем).
	// S60 при смене пути добивает старый процесс по --pidfile, так что смена бинаря безопасна.
	prevBin := cfg.Service.BinaryPath
	cfg.Service.BinaryPath = binTarget
	if err := u.store.SaveConfig(cfg); err != nil {
		return ApplyResult{}, err
	}
	u.logf("updates: installed %s (bin=%s, prev_bin=%s, lua=%d, blobs=%d), backup=%s",
		check.Tag, binTarget, prevBin, luaCount, blobCount, backupDir)
	msg := fmt.Sprintf("Установлено %s: бинарь %s, lua %d, blobs %d. Нажмите «Применить» для перезапуска.", check.Tag, binTarget, luaCount, blobCount)
	if prevBin != "" && prevBin != binTarget {
		msg += fmt.Sprintf(" binary_path: %s → %s.", prevBin, binTarget)
	}
	return ApplyResult{
		Message:      msg,
		InstalledTag: check.Tag,
		BinaryPath:   binTarget,
		LuaFiles:     luaCount,
		BlobFiles:    blobCount,
	}, nil
}

func (u *Updater) download(ctx context.Context, url, dst string, small bool) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "nfqws-rework/1.0")
	resp, err := u.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	limit := int64(maxAssetSize)
	if small {
		limit = 1 << 20
	}
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, limit+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if n > limit {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("файл превышает лимит %d байт", limit)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

var errSHA256NotFound = errors.New("запись не найдена в sha256sum.txt")

// findSHA256 ищет строку sha256sum.txt, у которой basename совпадает с assetName.
func findSHA256(shaFile, assetName string) (string, error) {
	return scanSHA256(shaFile, func(name string) bool { return filepath.Base(name) == assetName }, assetName)
}

// findSHA256BySuffix ищет строку по хвосту пути (например "/binaries/linux-arm64/nfqws2").
func findSHA256BySuffix(shaFile, suffix string) (string, error) {
	return scanSHA256(shaFile, func(name string) bool { return strings.HasSuffix(name, suffix) }, suffix)
}

func scanSHA256(shaFile string, match func(string) bool, what string) (string, error) {
	f, err := os.Open(shaFile)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[len(fields)-1], "*")
		if match(name) {
			if len(fields[0]) != 64 {
				return "", fmt.Errorf("некорректный sha256 для %s", what)
			}
			return fields[0], nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("%w: %s", errSHA256NotFound, what)
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// extractArchive достаёт из tar.gz нужный бинарь, lua и blobs.
func extractArchive(archive, arch, binTmp, luaDir, blobDir string) (luaCount, blobCount int, err error) {
	f, err := os.Open(archive)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, 0, fmt.Errorf("gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	binSuffix := "binaries/" + arch + "/nfqws2"
	wroteBin := false
	if err := os.MkdirAll(luaDir, 0o755); err != nil {
		return 0, 0, err
	}
	if err := os.MkdirAll(blobDir, 0o755); err != nil {
		return 0, 0, err
	}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, fmt.Errorf("tar: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		name := strings.TrimPrefix(filepath.ToSlash(hdr.Name), "./")
		base := filepath.Base(name)
		switch {
		case strings.HasSuffix(name, "/"+binSuffix) || name == binSuffix:
			if err := writeStreamAtomic(binTmp, tr, 0o755); err != nil {
				return 0, 0, err
			}
			wroteBin = true
		case strings.HasPrefix(name, "zapret2-") && strings.Contains(name, "/lua/") && (strings.HasSuffix(base, ".lua.gz") || strings.HasSuffix(base, ".lua")):
			dst := filepath.Join(luaDir, base)
			if err := writeStreamAtomic(dst, tr, 0o644); err != nil {
				return 0, 0, err
			}
			// Убираем парный файл с другим расширением: иначе nfqws2 подхватит старую версию.
			if strings.HasSuffix(base, ".lua.gz") {
				_ = os.Remove(filepath.Join(luaDir, strings.TrimSuffix(base, ".gz")))
			} else {
				_ = os.Remove(dst + ".gz")
			}
			luaCount++
		case strings.Contains(name, "/files/fake/") && strings.HasSuffix(base, ".bin"):
			if err := writeStreamAtomic(filepath.Join(blobDir, base), tr, 0o644); err != nil {
				return 0, 0, err
			}
			blobCount++
		}
	}
	if !wroteBin {
		return luaCount, blobCount, fmt.Errorf("в архиве нет бинаря для архитектуры %s (%s)", arch, binSuffix)
	}
	return luaCount, blobCount, nil
}

func writeStreamAtomic(dst string, r io.Reader, mode os.FileMode) error {
	tmp := dst + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(r, 64<<20)); err != nil {
		f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Chmod(tmp, mode)
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func verifyBinary(ctx context.Context, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	magic := make([]byte, 4)
	_, err = io.ReadFull(f, magic)
	f.Close()
	if err != nil {
		return fmt.Errorf("файл слишком мал: %w", err)
	}
	if string(magic) != "\x7fELF" {
		return errors.New("это не ELF-бинарник")
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, path, "--version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || strings.Contains(string(out), "exec format") || strings.Contains(err.Error(), "exec format") {
			return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
		}
		return fmt.Errorf("--version завершился ошибкой: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if len(out) == 0 {
		return errors.New("бинарь не выдал версию (несовместимая архитектура?)")
	}
	return nil
}

func backupDirCopy(src, backupRoot, dataDir string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(dataDir, src)
	if err != nil {
		rel = filepath.Base(src)
	}
	dst := filepath.Join(backupRoot, rel)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		in, err := os.Open(filepath.Join(src, e.Name()))
		if err != nil {
			continue
		}
		out, err := os.Create(filepath.Join(dst, e.Name()))
		if err != nil {
			in.Close()
			continue
		}
		_, _ = io.Copy(out, in)
		in.Close()
		out.Close()
	}
	return nil
}

func (u *Updater) logf(format string, args ...any) {
	if u.log != nil {
		u.log.Printf(format, args...)
	}
}
