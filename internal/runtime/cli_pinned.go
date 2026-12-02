package runtime

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// OpenCodePinnedVersion is the OpenCode 2 release the platform drives. OpenCode
// 1 and OpenCode 2 are separate command surfaces (different install packages,
// different subagent tool), so the version is fixed instead of following npm's
// `latest` tag. Change it only with a new verified release in the table below.
const OpenCodePinnedVersion = "2.4.3"

const (
	pinnedDownloadTimeout = 10 * time.Minute
	pinnedArchiveLimit    = 400 << 20
)

// pinnedCLIRelease is one platform build of a fixed CLI: the exact archive it
// comes from, that archive's SHA-512, and the SHA-256 of the executable inside.
// Both hashes are checked before the executable is activated, so a changed
// registry entry or mirror cannot swap the binary.
type pinnedCLIRelease struct {
	Engine        string
	Version       string
	Binary        string
	URL           string
	ArchiveSHA512 string
	BinarySHA256  string
}

// openCodePinnedReleases lists the verified OpenCode 2 builds. The platform is
// runtime.GOOS + "/" + runtime.GOARCH of the control plane, which is also the
// platform of the sandbox image and of the CLI directory it mounts.
var openCodePinnedReleases = map[string]pinnedCLIRelease{
	"linux/arm64": {
		Engine:        "opencode",
		Version:       OpenCodePinnedVersion,
		Binary:        "opencode",
		URL:           "https://registry.npmjs.org/@opencode/cli-linux-arm64/-/cli-linux-arm64-" + OpenCodePinnedVersion + ".tgz",
		ArchiveSHA512: "oDzDRdet9y+pKrhpKpbLxBgijo21QmnrXyj5FpkZYCrnCa/vU1Jq9dVDJDpX1iggM4vn0TRbwUvE4CzlxwgcgA==",
		BinarySHA256:  "fc5b7d0be9244aa524cc462a9680206199ee1495f86f697c755168af7b9f48c9",
	},
	"linux/amd64": {
		Engine:        "opencode",
		Version:       OpenCodePinnedVersion,
		Binary:        "opencode",
		URL:           "https://registry.npmjs.org/@opencode/cli-linux-x64/-/cli-linux-x64-" + OpenCodePinnedVersion + ".tgz",
		ArchiveSHA512: "omqmwxOaacxdw7hsHRZ2d7MX6ivX0iUUBX3WxUIrCXwcliFW9xcnkj86Mn+Cd4PMnc1ACqMKDcOJKjVEIO8NaA==",
		BinarySHA256:  "a96b460eb050b92ae49ab6598d6652790870c8e211c325ad907f89ebd54ea184",
	},
	"darwin/arm64": {
		Engine:        "opencode",
		Version:       OpenCodePinnedVersion,
		Binary:        "opencode",
		URL:           "https://registry.npmjs.org/@opencode/cli-darwin-arm64/-/cli-darwin-arm64-" + OpenCodePinnedVersion + ".tgz",
		ArchiveSHA512: "KFNPhfu4arZQU2wbR0pSfXzzuMuwXHp0WyVnsxAk/RPiVtkDxFbtJFGmBa7+TREyvpCER3on0W/US7eqo4HZEw==",
		BinarySHA256:  "2e6df47d81d3e5783a4d559ae9d502efe6f62c0a29a9497daa931106366c10f8",
	},
	"darwin/amd64": {
		Engine:        "opencode",
		Version:       OpenCodePinnedVersion,
		Binary:        "opencode",
		URL:           "https://registry.npmjs.org/@opencode/cli-darwin-x64/-/cli-darwin-x64-" + OpenCodePinnedVersion + ".tgz",
		ArchiveSHA512: "MPsTitWktx7iXL4nI7TH4P7kx2olvJQcj2OSzAwtVagoVB2ZiwT11CRWAE2ZIMT5pdplnUVttfxyAeG6Qsje1g==",
		BinarySHA256:  "524fac8caf2b0c5c07c80b865e48bbfa9c64fd34e5ad085fe6b76d86de348d63",
	},
}

// OpenCodePinnedRelease returns the verified OpenCode build for one platform.
func OpenCodePinnedRelease(goos, goarch string) (pinnedCLIRelease, bool) {
	release, ok := openCodePinnedReleases[goos+"/"+goarch]
	return release, ok
}

// installPinnedCLI downloads one verified release into root/<engine>/<version>
// and returns the executable. An already installed copy that still matches its
// SHA-256 is reused; anything else is replaced only after the download passed
// both hash checks.
func installPinnedCLI(ctx context.Context, root string, release pinnedCLIRelease, report CLIInstallReporter) (string, error) {
	if release.Engine == "" || release.Version == "" || release.Binary == "" {
		return "", errors.New("固定版本的 CLI 缺少引擎、版本或二进制名")
	}
	parent := filepath.Join(root, release.Engine)
	target := filepath.Join(parent, release.Version)
	binary := filepath.Join(target, release.Binary)
	if fileMatchesSHA256(binary, release.BinarySHA256) {
		return binary, nil
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", fmt.Errorf("准备安装目录失败：%w", err)
	}
	stage, err := os.MkdirTemp(parent, ".install-")
	if err != nil {
		return "", fmt.Errorf("准备安装目录失败：%w", err)
	}
	defer os.RemoveAll(stage)
	report.phase(CLIInstallInstalling)
	if err := downloadPinnedBinary(ctx, release, filepath.Join(stage, release.Binary)); err != nil {
		return "", err
	}
	report.phase(CLIInstallVerifying)
	if !fileMatchesSHA256(filepath.Join(stage, release.Binary), release.BinarySHA256) {
		return "", fmt.Errorf("%s %s 的二进制 SHA-256 不匹配", release.Engine, release.Version)
	}
	if err := os.RemoveAll(target); err != nil {
		return "", err
	}
	if err := os.Rename(stage, target); err != nil {
		return "", fmt.Errorf("启用安装结果失败：%w", err)
	}
	return binary, nil
}

// downloadPinnedBinary fetches the release archive, checks its SHA-512 and
// writes package/bin/opencode to destination with mode 0755.
func downloadPinnedBinary(ctx context.Context, release pinnedCLIRelease, destination string) error {
	ctx, cancel := context.WithTimeout(ctx, pinnedDownloadTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, release.URL, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("下载 %s %s 失败：%w", release.Engine, release.Version, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 %s %s 失败：HTTP %d", release.Engine, release.Version, response.StatusCode)
	}
	archive, err := os.CreateTemp(filepath.Dir(destination), ".download-")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	hash := sha512.New()
	size, err := io.Copy(io.MultiWriter(archive, hash), io.LimitReader(response.Body, pinnedArchiveLimit+1))
	closeErr := archive.Close()
	if err := errors.Join(err, closeErr); err != nil {
		return err
	}
	if size > pinnedArchiveLimit {
		return fmt.Errorf("%s %s 的安装包超过大小上限", release.Engine, release.Version)
	}
	if got := base64.StdEncoding.EncodeToString(hash.Sum(nil)); got != release.ArchiveSHA512 {
		return fmt.Errorf("%s %s 的安装包 SHA-512 不匹配", release.Engine, release.Version)
	}
	return extractPinnedBinary(archive.Name(), destination)
}

func extractPinnedBinary(archive, destination string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gzipReader.Close()
	reader := tar.NewReader(gzipReader)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("安装包里没有可执行文件")
		}
		if err != nil {
			return err
		}
		if header.Name != "package/bin/opencode" || !header.FileInfo().Mode().IsRegular() {
			continue
		}
		executable, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(executable, reader)
		closeErr := executable.Close()
		if err := errors.Join(copyErr, closeErr); err != nil {
			return err
		}
		return os.Chmod(destination, 0o755)
	}
}

// fileMatchesSHA256 reports whether path is a regular executable whose bytes
// are exactly the expected SHA-256. An unreadable or missing file is a miss.
func fileMatchesSHA256(path, want string) bool {
	if strings.TrimSpace(want) == "" {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return false
	}
	return hex.EncodeToString(hash.Sum(nil)) == want
}

// PinnedCLIPlatformSupported reports whether a verified build exists for the
// running platform, so a preflight check can say why installation is refused.
func PinnedCLIPlatformSupported() bool {
	_, ok := OpenCodePinnedRelease(runtime.GOOS, runtime.GOARCH)
	return ok
}

// pinnedCLIInstallerShell installs the release inside a container. python3 is
// a documented prerequisite of the conversation sandbox and is used to verify
// both hashes before the binary is written.
func pinnedCLIInstallerShell(release pinnedCLIRelease) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(release.ArchiveSHA512)
	if err != nil || len(raw) != sha512.Size {
		return "", fmt.Errorf("%s %s 的安装包哈希无效", release.Engine, release.Version)
	}
	binary, err := hex.DecodeString(release.BinarySHA256)
	if err != nil || len(binary) != sha256.Size {
		return "", fmt.Errorf("%s %s 的二进制哈希无效", release.Engine, release.Version)
	}
	return `pinned_archive=$(mktemp)
trap 'rm -f "$pinned_archive"' EXIT
pinned_url=` + shellSingleQuote(release.URL) + `
if ! curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 10 --max-time 300 -o "$pinned_archive" "$pinned_url"; then
  sleep 1
  curl -fsSL --proto '=https' --tlsv1.2 --connect-timeout 10 --max-time 300 -o "$pinned_archive" "$pinned_url"
fi
python3 - "$pinned_archive" ` + shellSingleQuote(hex.EncodeToString(raw)) + ` ` + shellSingleQuote(hex.EncodeToString(binary)) + ` <<'LOOPFORGE_PINNED'
import hashlib, sys, tarfile
archive, want_archive, want_binary = sys.argv[1:4]
data = open(archive, "rb").read()
if hashlib.sha512(data).hexdigest() != want_archive:
    sys.exit("pinned CLI archive SHA-512 mismatch")
with tarfile.open(archive, "r:gz") as bundle:
    payload = bundle.extractfile("package/bin/opencode").read()
if hashlib.sha256(payload).hexdigest() != want_binary:
    sys.exit("pinned CLI binary SHA-256 mismatch")
open("/opt/loopforge/conversation-cli/bin/opencode", "wb").write(payload)
LOOPFORGE_PINNED
chmod 0755 /opt/loopforge/conversation-cli/bin/opencode
`, nil
}
