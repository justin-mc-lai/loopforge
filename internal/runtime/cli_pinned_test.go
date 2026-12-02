package runtime

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func pinnedTestArchive(t *testing.T, payload []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gzipWriter := gzip.NewWriter(&buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	if err := tarWriter.WriteHeader(&tar.Header{Name: "package/bin/opencode", Mode: 0o755, Size: int64(len(payload))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tarWriter.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func pinnedTestRelease(t *testing.T, server *httptest.Server, payload []byte) pinnedCLIRelease {
	t.Helper()
	archive := pinnedTestArchive(t, payload)
	archiveHash := sha512.Sum512(archive)
	binaryHash := sha256.Sum256(payload)
	return pinnedCLIRelease{
		Engine:        "opencode",
		Version:       "9.9.9",
		Binary:        "opencode",
		URL:           server.URL,
		ArchiveSHA512: base64.StdEncoding.EncodeToString(archiveHash[:]),
		BinarySHA256:  hex.EncodeToString(binaryHash[:]),
	}
}

func TestInstallPinnedCLIInstallsVerifiedReleaseOnce(t *testing.T) {
	payload := []byte("#!/bin/sh\necho 2.4.3\n")
	var requests int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&requests, 1)
		_, _ = w.Write(pinnedTestArchive(t, payload))
	}))
	defer server.Close()
	release := pinnedTestRelease(t, server, payload)
	root := t.TempDir()

	binary, err := installPinnedCLI(context.Background(), root, release, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "opencode", "9.9.9", "opencode")
	if binary != want {
		t.Fatalf("binary %q want %q", binary, want)
	}
	got, err := os.ReadFile(binary)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("payload %q %v", got, err)
	}
	if info, err := os.Stat(binary); err != nil || info.Mode()&0o111 == 0 {
		t.Fatalf("installed binary is not executable: %v", err)
	}

	again, err := installPinnedCLI(context.Background(), root, release, nil)
	if err != nil || again != binary {
		t.Fatalf("reuse %q %v", again, err)
	}
	if atomic.LoadInt32(&requests) != 1 {
		t.Fatalf("verified install redownloaded: %d requests", requests)
	}
}

func TestInstallPinnedCLIReplacesTamperedBinary(t *testing.T) {
	payload := []byte("#!/bin/sh\necho 2.4.3\n")
	var requests int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&requests, 1)
		_, _ = w.Write(pinnedTestArchive(t, payload))
	}))
	defer server.Close()
	release := pinnedTestRelease(t, server, payload)
	root := t.TempDir()
	binary, err := installPinnedCLI(context.Background(), root, release, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("tampered"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := installPinnedCLI(context.Background(), root, release, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(binary)
	if !bytes.Equal(got, payload) || atomic.LoadInt32(&requests) != 2 {
		t.Fatalf("tampered install was not replaced: %q requests=%d", got, requests)
	}
}

func TestInstallPinnedCLIRejectsArchiveHash(t *testing.T) {
	payload := []byte("binary")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(pinnedTestArchive(t, payload))
	}))
	defer server.Close()
	release := pinnedTestRelease(t, server, payload)
	release.ArchiveSHA512 = base64.StdEncoding.EncodeToString(make([]byte, sha512.Size))
	root := t.TempDir()
	if _, err := installPinnedCLI(context.Background(), root, release, nil); err == nil || !strings.Contains(err.Error(), "SHA-512") {
		t.Fatalf("archive hash mismatch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "opencode", release.Version)); !os.IsNotExist(err) {
		t.Fatalf("rejected archive left an installation: %v", err)
	}
}

func TestInstallPinnedCLIRejectsBinaryHash(t *testing.T) {
	payload := []byte("binary")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(pinnedTestArchive(t, payload))
	}))
	defer server.Close()
	release := pinnedTestRelease(t, server, payload)
	release.BinarySHA256 = strings.Repeat("0", 64)
	root := t.TempDir()
	if _, err := installPinnedCLI(context.Background(), root, release, nil); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("binary hash mismatch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "opencode", release.Version)); !os.IsNotExist(err) {
		t.Fatalf("rejected binary left an installation: %v", err)
	}
}

func TestOpenCodePinnedReleasesAreComplete(t *testing.T) {
	for _, platform := range []string{"linux/arm64", "linux/amd64", "darwin/arm64", "darwin/amd64"} {
		release, ok := OpenCodePinnedRelease(strings.Split(platform, "/")[0], strings.Split(platform, "/")[1])
		if !ok {
			t.Fatalf("%s: no verified release", platform)
		}
		if release.Version != OpenCodePinnedVersion || release.Engine != "opencode" || release.Binary != "opencode" || !strings.HasPrefix(release.URL, "https://registry.npmjs.org/@opencode/") {
			t.Fatalf("%s: %+v", platform, release)
		}
		archiveHash, err := base64.StdEncoding.DecodeString(release.ArchiveSHA512)
		if err != nil || len(archiveHash) != sha512.Size {
			t.Fatalf("%s: archive SHA-512 %q", platform, release.ArchiveSHA512)
		}
		binaryHash, err := hex.DecodeString(release.BinarySHA256)
		if err != nil || len(binaryHash) != sha256.Size {
			t.Fatalf("%s: binary SHA-256 %q", platform, release.BinarySHA256)
		}
	}
	if _, ok := OpenCodePinnedRelease("plan9", "mips"); ok {
		t.Fatal("unsupported platform resolved a pinned release")
	}
	if _, ok := OpenCodePinnedRelease(runtime.GOOS, runtime.GOARCH); PinnedCLIPlatformSupported() != ok {
		t.Fatal("platform preflight disagrees with the release table")
	}
}

func TestPinnedCLIInstallerShellVerifiesBothHashes(t *testing.T) {
	release, ok := OpenCodePinnedRelease("linux", "arm64")
	if !ok {
		t.Fatal("missing linux/arm64 release")
	}
	script, err := pinnedCLIInstallerShell(release)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(script, release.URL) || !strings.Contains(script, "hashlib.sha512") || !strings.Contains(script, "hashlib.sha256") {
		t.Fatalf("installer does not verify the pinned release:\n%s", script)
	}
	if !strings.Contains(script, "/opt/loopforge/conversation-cli/bin/opencode") {
		t.Fatalf("installer target:\n%s", script)
	}
	broken := release
	broken.ArchiveSHA512 = "not-base64!"
	if _, err := pinnedCLIInstallerShell(broken); err == nil {
		t.Fatal("invalid archive hash was accepted")
	}
}
