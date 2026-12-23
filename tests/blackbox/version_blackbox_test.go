//go:build blackbox

package blackbox_test

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

const semVerPattern = `(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?`

var (
	semverExactRegexp       = regexp.MustCompile(`^` + semVerPattern + `$`)
	nitpickingVersionRegexp = regexp.MustCompile(`nitpicking\s+` + semVerPattern)
)

func buildBinaryWithVersion(t *testing.T, pkg, outPath, version string) {
	t.Helper()

	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	ldflags := "-s -w -X github.com/pinkhop/nitpicking/internal/core.CLIVersion=" + version
	cmd := exec.CommandContext( // #nosec G204 -- test compiles local CLI binaries with controlled ldflags
		t.Context(),
		"go",
		"build",
		"-buildmode=exe",
		"-buildvcs=true",
		"-mod=readonly",
		"-tags=netgo,osusergo",
		"-trimpath",
		"-ldflags="+ldflags,
		"-o", outPath,
		pkg,
	)
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")

	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("go build %s with version %q failed: %v\nstdout: %s\nstderr: %s", pkg, version, err, outBuf.String(), errBuf.String())
	}
}

func TestBlackbox_Version_DefaultBuiltBinariesReportSemVer(t *testing.T) {
	t.Run("nit", func(t *testing.T) {
		// Given
		nitBin := binPath(t, "nit")
		dir := t.TempDir()

		// When
		code, out, errOut := runCLI(t, nitBin, dir, "", "version")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("nit version failed: code=%d out=%q err=%q", code, out, errOut)
		}
		var payload struct {
			Version        string `json:"version"`
			SpecVersion    string `json:"spec_version"`
			BundleVersions []int  `json:"bundle_versions"`
			OS             string `json:"os"`
			Arch           string `json:"arch"`
		}
		if err := json.Unmarshal([]byte(out), &payload); err != nil {
			t.Fatalf("unmarshal nit version JSON: %v (raw: %q)", err, out)
		}
		if !semverExactRegexp.MatchString(payload.Version) {
			t.Errorf("version %q is not valid SemVer 2.0.0", payload.Version)
		}
		if payload.SpecVersion != "1.1.0" {
			t.Errorf("spec_version = %q, want 1.1.0", payload.SpecVersion)
		}
		if len(payload.BundleVersions) != 1 || payload.BundleVersions[0] != 1 {
			t.Errorf("bundle_versions = %v, want [1]", payload.BundleVersions)
		}
		if payload.OS != runtime.GOOS {
			t.Errorf("os = %q, want %q", payload.OS, runtime.GOOS)
		}
		if payload.Arch != runtime.GOARCH {
			t.Errorf("arch = %q, want %q", payload.Arch, runtime.GOARCH)
		}
	})

	t.Run("nitpicking", func(t *testing.T) {
		// Given
		nitpickingBin := binPath(t, "nitpicking")
		dir := t.TempDir()

		// When
		code, out, errOut := runCLI(t, nitpickingBin, dir, "", "version")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("nitpicking version failed: code=%d out=%q err=%q", code, out, errOut)
		}
		firstLine, _, _ := strings.Cut(out, "\n")
		if !nitpickingVersionRegexp.MatchString(firstLine) {
			t.Errorf("first line %q does not match nitpicking <semver>", firstLine)
		}
		if !strings.Contains(out, "1.1.0") {
			t.Errorf("output %q missing spec version 1.1.0", out)
		}
	})
}

func TestBlackbox_Version_InjectedLdflagsReportedByBothCLIs(t *testing.T) {
	t.Run("nit", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		bin := filepath.Join(dir, "nit")
		buildBinaryWithVersion(t, "./cmd/nit", bin, "0.5.2")

		// When
		code, out, errOut := runCLI(t, bin, dir, "", "version")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("injected nit version failed: code=%d out=%q err=%q", code, out, errOut)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(out), &payload); err != nil {
			t.Fatalf("unmarshal injected nit version JSON: %v (raw: %q)", err, out)
		}
		if payload["version"] != "0.5.2" {
			t.Errorf("version = %v, want 0.5.2", payload["version"])
		}
		if payload["spec_version"] != "1.1.0" {
			t.Errorf("spec_version = %v, want 1.1.0", payload["spec_version"])
		}
		bundleVersions, ok := payload["bundle_versions"].([]any)
		if !ok || len(bundleVersions) != 1 || bundleVersions[0] != float64(1) {
			t.Errorf("bundle_versions = %v, want [1]", payload["bundle_versions"])
		}
		if payload["os"] != runtime.GOOS {
			t.Errorf("os = %v, want %q", payload["os"], runtime.GOOS)
		}
		if payload["arch"] != runtime.GOARCH {
			t.Errorf("arch = %v, want %q", payload["arch"], runtime.GOARCH)
		}
		commit, _ := payload["commit"].(string)
		if commit == "" {
			t.Errorf("expected non-empty commit provenance, got %v", payload["commit"])
		}
		if _, isBool := payload["dirty"].(bool); !isBool {
			t.Errorf("expected boolean dirty field in JSON output, got %T (%v)", payload["dirty"], payload["dirty"])
		}
	})

	t.Run("nitpicking", func(t *testing.T) {
		// Given
		dir := t.TempDir()
		bin := filepath.Join(dir, "nitpicking")
		buildBinaryWithVersion(t, "./cmd/nitpicking", bin, "0.5.2")

		// When
		code, out, errOut := runCLI(t, bin, dir, "", "version")

		// Then
		if code != 0 || errOut != "" {
			t.Fatalf("injected nitpicking version failed: code=%d out=%q err=%q", code, out, errOut)
		}
		firstLine, _, _ := strings.Cut(out, "\n")
		if !regexp.MustCompile(`^nitpicking\s+0\.5\.2(?:\s|$)`).MatchString(firstLine) {
			t.Errorf("first line %q does not report injected version 0.5.2", firstLine)
		}
		if !strings.Contains(out, "1.1.0") {
			t.Errorf("output %q missing spec version 1.1.0", out)
		}
		platform := runtime.GOOS + "/" + runtime.GOARCH
		if !strings.Contains(out, platform) {
			t.Errorf("output %q missing platform %q", out, platform)
		}
	})
}
