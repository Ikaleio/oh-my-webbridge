package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// FiltersFile holds the latest validated filters.bin payload in config Dir.
	FiltersFile = "filters.bin"
	// FiltersStateFile holds metadata and checksum for FiltersFile.
	FiltersStateFile = "filters.json"
	// MaxFiltersSize bounds cached filter binaries (the bundled list compiles to ~38 MiB).
	MaxFiltersSize = 64 << 20
)

// FilterState describes the cached filters.bin state in filters.json.
type FilterState struct {
	SHA256  string    `json:"sha256,omitempty"`
	Version string    `json:"version,omitempty"`
	Source  string    `json:"source,omitempty"`
	Checked time.Time `json:"checked,omitempty"`
	Updated time.Time `json:"updated,omitempty"`
	Error   string    `json:"error,omitempty"`
}

// ReadFilterState reads filters.json from dir; a missing file is an empty state.
func ReadFilterState(dir string) (FilterState, error) {
	var state FilterState
	f, err := os.Open(filepath.Join(dir, FiltersStateFile))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	defer f.Close()
	err = json.NewDecoder(io.LimitReader(f, 64<<10)).Decode(&state)
	return state, err
}

// WriteFilterState replaces filters.json in dir atomically.
func WriteFilterState(dir string, state FilterState) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".filters-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, FiltersStateFile))
}

// ReadCachedFilters loads filters.bin from dir and verifies its SHA-256 against filters.json.
func ReadCachedFilters(dir string) ([]byte, FilterState, bool, error) {
	state, err := ReadFilterState(dir)
	if err != nil {
		return nil, state, false, err
	}
	binPath := filepath.Join(dir, FiltersFile)
	data, err := os.ReadFile(binPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, state, false, nil
	}
	if err != nil {
		return nil, state, false, err
	}
	if len(data) == 0 || len(data) > MaxFiltersSize {
		return nil, state, false, fmt.Errorf("cached %s size %d out of range", FiltersFile, len(data))
	}
	actual := sha256Hex(data)
	if state.SHA256 == "" || actual != state.SHA256 {
		return nil, state, false, fmt.Errorf("cached %s checksum mismatch: got %s, want %s", FiltersFile, actual, state.SHA256)
	}
	return data, state, true, nil
}

// SaveCachedFilters validates bounds, computes SHA-256, and atomically writes
// filters.bin and filters.json into dir.
func SaveCachedFilters(dir string, data []byte, version, source string, now time.Time) (FilterState, error) {
	if len(data) == 0 || len(data) > MaxFiltersSize {
		return FilterState{}, fmt.Errorf("filters payload size %d must be 1..%d bytes", len(data), MaxFiltersSize)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return FilterState{}, err
	}
	sum := sha256Hex(data)
	f, err := os.CreateTemp(dir, ".filters-bin-*")
	if err != nil {
		return FilterState{}, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return FilterState{}, err
	}
	if err = f.Close(); err != nil {
		return FilterState{}, err
	}
	if err = os.Chmod(f.Name(), 0600); err != nil {
		return FilterState{}, err
	}
	if err = os.Rename(f.Name(), filepath.Join(dir, FiltersFile)); err != nil {
		return FilterState{}, err
	}
	ts := now.UTC()
	state := FilterState{
		SHA256:  sum,
		Version: version,
		Source:  source,
		Checked: ts,
		Updated: ts,
	}
	if err = WriteFilterState(dir, state); err != nil {
		return FilterState{}, err
	}
	return state, nil
}

// FetchLatestFilters checks filtersURL (if non-empty) or releaseURL for a newer
// filters.bin and returns its verified bytes when its SHA-256 differs from currentSHA.
func FetchLatestFilters(
	ctx context.Context,
	httpClient *http.Client,
	releaseURL, filtersURL, currentVersion, currentSHA string,
) (data []byte, version, source, digest string, updated bool, err error) {
	if httpClient == nil {
		httpClient = client(time.Minute)
	}
	if filtersURL != "" {
		raw, headerDigest, err := downloadBytes(ctx, httpClient, filtersURL, MaxFiltersSize)
		if err != nil {
			return nil, "", "", "", false, err
		}
		actual := sha256Hex(raw)
		if headerDigest != "" && actual != headerDigest {
			return nil, "", "", "", false, fmt.Errorf("filters checksum mismatch from %s: got %s, want %s", filtersURL, actual, headerDigest)
		}
		if actual == currentSHA {
			return nil, currentVersion, filtersURL, actual, false, nil
		}
		return raw, currentVersion, filtersURL, actual, true, nil
	}
	releases, err := Fetch(ctx, httpClient, releaseURL, currentVersion)
	if err != nil {
		return nil, "", "", "", false, err
	}
	if len(releases) == 0 {
		return nil, currentVersion, releaseURL, currentSHA, false, nil
	}
	latest := releases[0]
	for i := 1; i < len(releases); i++ {
		if Compare(releases[i].Version, latest.Version) > 0 {
			latest = releases[i]
		}
	}
	for _, assetName := range []string{FiltersFile, fmt.Sprintf("omw-%s-%s", latest.Version, FiltersFile)} {
		if asset, ok := latest.Assets[assetName]; ok {
			raw, _, err := downloadBytes(ctx, httpClient, asset.URL, MaxFiltersSize)
			if err != nil {
				return nil, "", "", "", false, err
			}
			actual := sha256Hex(raw)
			if want := parseDigest(asset.Digest); want != "" && actual != want {
				return nil, "", "", "", false, fmt.Errorf("%s digest mismatch: got %s, want %s", assetName, actual, want)
			}
			if actual == currentSHA {
				return nil, latest.Version, assetName, actual, false, nil
			}
			return raw, latest.Version, assetName, actual, true, nil
		}
	}
	zipName := fmt.Sprintf("omw-%s-chrome-mv3.zip", latest.Version)
	asset, ok := latest.Assets[zipName]
	if !ok {
		return nil, latest.Version, "", currentSHA, false, fmt.Errorf("release %s has no %s or %s asset", latest.Version, FiltersFile, zipName)
	}
	archiveBytes, _, err := downloadBytes(ctx, httpClient, asset.URL, 96<<20)
	if err != nil {
		return nil, "", "", "", false, err
	}
	if want := parseDigest(asset.Digest); want != "" && sha256Hex(archiveBytes) != want {
		return nil, "", "", "", false, fmt.Errorf("%s digest mismatch", zipName)
	}
	raw, reportSHA, err := extractFiltersFromZip(archiveBytes)
	if err != nil {
		return nil, "", "", "", false, err
	}
	actual := sha256Hex(raw)
	if reportSHA != "" && actual != reportSHA {
		return nil, "", "", "", false, fmt.Errorf("filters.bin inside %s does not match filter-report.json (%s != %s)", zipName, actual, reportSHA)
	}
	if actual == currentSHA {
		return nil, latest.Version, zipName, actual, false, nil
	}
	return raw, latest.Version, zipName, actual, true, nil
}

func extractFiltersFromZip(archiveBytes []byte) ([]byte, string, error) {
	zr, err := zip.NewReader(bytes.NewReader(archiveBytes), int64(len(archiveBytes)))
	if err != nil {
		return nil, "", fmt.Errorf("open extension zip: %w", err)
	}
	var raw []byte
	var reportSHA string
	for _, f := range zr.File {
		switch f.Name {
		case "filters.bin":
			raw, err = readZipEntry(f, MaxFiltersSize)
			if err != nil {
				return nil, "", err
			}
		case "filter-report.json":
			reportData, err := readZipEntry(f, 1<<20)
			if err != nil {
				return nil, "", err
			}
			var report struct {
				SHA256 string `json:"sha256"`
			}
			if err := json.Unmarshal(reportData, &report); err != nil {
				return nil, "", fmt.Errorf("parse filter-report.json: %w", err)
			}
			reportSHA = strings.ToLower(strings.TrimSpace(report.SHA256))
		}
	}
	if len(raw) == 0 {
		return nil, "", errors.New("filters.bin missing from extension archive")
	}
	return raw, reportSHA, nil
}

func readZipEntry(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("zip entry %s exceeds %d bytes", f.Name, limit)
	}
	return data, nil
}

func downloadBytes(ctx context.Context, httpClient *http.Client, url string, limit int64) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgentProduct)
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, "", fmt.Errorf("download %s: HTTP %d", url, res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > limit {
		return nil, "", fmt.Errorf("download %s exceeds %d bytes", url, limit)
	}
	if len(data) == 0 {
		return nil, "", fmt.Errorf("download %s returned empty body", url)
	}
	digest := strings.ToLower(strings.TrimSpace(res.Header.Get("X-Checksum-Sha256")))
	return data, digest, nil
}

func parseDigest(digest string) string {
	digest = strings.ToLower(strings.TrimSpace(digest))
	if strings.HasPrefix(digest, "sha256:") {
		return strings.TrimPrefix(digest, "sha256:")
	}
	return ""
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
