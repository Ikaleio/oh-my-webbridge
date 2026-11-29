package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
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
)

const (
	maxArchive = 64 << 20
	maxBinary  = 128 << 20
	maxSums    = 64 << 10
)

// AssetName is the release archive of this platform: a zip file with
// bin/omw.exe on Windows, a gzip tar file with bin/omw elsewhere.
func AssetName(version string) string {
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("omw-%s-windows-%s.zip", version, runtime.GOARCH)
	}
	return fmt.Sprintf("omw-%s-%s-%s.tar.gz", version, runtime.GOOS, runtime.GOARCH)
}

// Managed reports why exe must not replace itself: a package manager owns
// it, or its directory is not writable by this user.
func Managed(exe string) string {
	slashed := filepath.ToSlash(exe)
	for _, owner := range []string{"/Cellar/", "/nix/store/", "/scoop/apps/", "/snap/"} {
		if strings.Contains(slashed, owner) {
			return "installed by a package manager"
		}
	}
	probe, err := os.CreateTemp(filepath.Dir(exe), ".omw-write-")
	if err != nil {
		return "its directory is not writable"
	}
	probe.Close()
	os.Remove(probe.Name())
	return ""
}

// Install downloads the archive of release for this platform, verifies it
// against the release's SHA256SUMS and the digest GitHub reports, checks that
// the binary reports release.Version, and replaces exe with it.
func Install(ctx context.Context, release *Release, exe string) error {
	httpClient := client(5 * time.Minute)
	name := AssetName(release.Version)
	asset, ok := release.Assets[name]
	if !ok {
		return fmt.Errorf("release %s has no %s", release.Version, name)
	}
	sumsAsset, ok := release.Assets["SHA256SUMS"]
	if !ok {
		return fmt.Errorf("release %s has no SHA256SUMS", release.Version)
	}
	sums, err := download(ctx, httpClient, sumsAsset.URL, maxSums)
	if err != nil {
		return fmt.Errorf("download SHA256SUMS: %w", err)
	}
	want, err := checksum(sums, name)
	if err != nil {
		return err
	}
	if sumsAsset.Digest != "" && sumsAsset.Digest != "sha256:"+sha(sums) {
		return errors.New("SHA256SUMS differs from the digest GitHub reports")
	}
	archive, err := download(ctx, httpClient, asset.URL, maxArchive)
	if err != nil {
		return fmt.Errorf("download %s: %w", name, err)
	}
	got := sha(archive)
	if got != want || asset.Digest != "" && asset.Digest != "sha256:"+got {
		return fmt.Errorf("%s does not match its SHA-256 checksum", name)
	}
	binary, err := extract(name, archive)
	if err != nil {
		return err
	}
	return replace(ctx, exe, binary, release.Version)
}

func sha(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func download(ctx context.Context, httpClient *http.Client, url string, limit int64) ([]byte, error) {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://127.0.0.1:") {
		return nil, fmt.Errorf("refusing a download that is not HTTPS: %s", url)
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgentProduct)
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("larger than %d bytes", limit)
	}
	return data, nil
}

// checksum finds the SHA-256 of name in a SHA256SUMS file.
func checksum(sums []byte, name string) (string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(sums))
	for scanner.Scan() {
		hash, file, ok := strings.Cut(scanner.Text(), "  ")
		if ok && file == name && len(hash) == 64 {
			return hash, nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS does not list %s", name)
}

// extract returns bin/omw or bin/omw.exe from a release archive.
func extract(name string, archive []byte) ([]byte, error) {
	if strings.HasSuffix(name, ".zip") {
		r, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, f := range r.File {
			if f.Name != "bin/omw.exe" {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return readBinary(rc)
		}
		return nil, fmt.Errorf("%s has no bin/omw.exe", name)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	r := tar.NewReader(gz)
	for {
		header, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s has no bin/omw", name)
		}
		if err != nil {
			return nil, err
		}
		if header.Typeflag == tar.TypeReg && strings.TrimPrefix(header.Name, "./") == "bin/omw" {
			return readBinary(r)
		}
	}
}

func readBinary(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBinary+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBinary {
		return nil, errors.New("the binary is larger than 128 MiB")
	}
	return data, nil
}

// replace writes binary next to exe, checks that it runs and reports version,
// then moves it over exe. A system that refuses to replace a running
// executable, such as Windows, still lets it be renamed: when the direct
// replacement fails, the running one moves aside to exe.old first.
func replace(ctx context.Context, exe string, binary []byte, version string) error {
	staged, err := os.CreateTemp(filepath.Dir(exe), ".omw-update-*"+filepath.Ext(exe))
	if err != nil {
		return err
	}
	defer os.Remove(staged.Name())
	if _, err = staged.Write(binary); err != nil {
		staged.Close()
		return err
	}
	if err = staged.Close(); err != nil {
		return err
	}
	if err = os.Chmod(staged.Name(), 0755); err != nil {
		return err
	}
	probe, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(probe, staged.Name(), "version").Output()
	if err != nil {
		return fmt.Errorf("the downloaded binary does not run: %w", err)
	}
	if strings.TrimSpace(string(out)) != version {
		return fmt.Errorf("the downloaded binary reports %q, not %s", strings.TrimSpace(string(out)), version)
	}
	if err = os.Rename(staged.Name(), exe); err == nil {
		return nil
	}
	old := exe + ".old"
	// A previous update leaves exe.old behind; its daemon has exited by now
	// unless it is still shutting down.
	if err = os.Remove(old); err != nil && !errors.Is(err, os.ErrNotExist) {
		old = fmt.Sprintf("%s.%d.old", exe, time.Now().UnixNano())
	}
	if err = os.Rename(exe, old); err != nil {
		return err
	}
	if err = os.Rename(staged.Name(), exe); err != nil {
		return errors.Join(err, os.Rename(old, exe))
	}
	return nil
}
