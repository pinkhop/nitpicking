package core

import (
	"regexp"
	"runtime"
	"slices"
	"testing"
)

var testSemVerRegexp = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)

func TestResolveCLIVersion_ValidInjectedAndFallbacks(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name             string
		injected         string
		buildInfoVersion string
		want             string
	}{
		{
			name:             "injected semver",
			injected:         "0.5.2",
			buildInfoVersion: "(devel)",
			want:             "0.5.2",
		},
		{
			name:             "injected with leading v",
			injected:         "v0.5.2",
			buildInfoVersion: "(devel)",
			want:             "0.5.2",
		},
		{
			name:             "injected prerelease overrides build info",
			injected:         "v0.5.2-rc.1",
			buildInfoVersion: "v0.5.1",
			want:             "0.5.2-rc.1",
		},
		{
			name:             "injected snapshot overrides build info",
			injected:         "0.5.2-next",
			buildInfoVersion: "v0.5.1",
			want:             "0.5.2-next",
		},
		{
			name:             "whitespace-padded injected with build metadata",
			injected:         "  v1.2.3+build.1  ",
			buildInfoVersion: "",
			want:             "1.2.3+build.1",
		},
		{
			name:             "empty injected falls back to clean tag in build info",
			injected:         "",
			buildInfoVersion: "v0.5.2",
			want:             "0.5.2",
		},
		{
			name:             "empty injected falls back to vcs pseudo-version",
			injected:         "",
			buildInfoVersion: "v0.5.2-0.20261222043349-7fa57e4c4dd2",
			want:             "0.5.2-0.20261222043349-7fa57e4c4dd2",
		},
		{
			name:             "empty injected falls back to dirty vcs pseudo-version",
			injected:         "",
			buildInfoVersion: "v0.5.2-0.20261222043349-7fa57e4c4dd2+dirty",
			want:             "0.5.2-0.20261222043349-7fa57e4c4dd2+dirty",
		},
		{
			name:             "empty injected with devel build info falls back to default",
			injected:         "",
			buildInfoVersion: "(devel)",
			want:             "0.0.0-dev",
		},
		{
			name:             "empty injected with empty build info falls back to default",
			injected:         "",
			buildInfoVersion: "",
			want:             "0.0.0-dev",
		},
		{
			name:             "invalid injected falls back to valid build info",
			injected:         "not-semver",
			buildInfoVersion: "v0.5.2",
			want:             "0.5.2",
		},
		{
			name:             "invalid injected and invalid build info falls back to default",
			injected:         "v",
			buildInfoVersion: "(devel)",
			want:             "0.0.0-dev",
		},
		{
			name:             "leading-zero numeric prerelease rejected as invalid semver",
			injected:         "0.5.2-01",
			buildInfoVersion: "",
			want:             "0.0.0-dev",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Given tc.injected and tc.buildInfoVersion.

			// When
			got := resolveCLIVersion(tc.injected, tc.buildInfoVersion)

			// Then
			if got != tc.want {
				t.Errorf("resolveCLIVersion(%q, %q) = %q, want %q", tc.injected, tc.buildInfoVersion, got, tc.want)
			}
		})
	}
}

func TestGetVersionInfo_Metadata_ValidSemVer(t *testing.T) {
	t.Parallel()

	// Given default test binary build state (no injected version).

	// When
	info := GetVersionInfo()

	// Then
	if !testSemVerRegexp.MatchString(info.Version) {
		t.Errorf("Version %q is not valid SemVer 2.0.0", info.Version)
	}
	if info.SpecVersion != SpecVersion {
		t.Errorf("SpecVersion = %q, want %q", info.SpecVersion, SpecVersion)
	}
	if !slices.Equal(info.BundleVersions, []int{1}) {
		t.Errorf("BundleVersions = %v, want [1]", info.BundleVersions)
	}
	if info.OS != runtime.GOOS {
		t.Errorf("OS = %q, want %q", info.OS, runtime.GOOS)
	}
	if info.Arch != runtime.GOARCH {
		t.Errorf("Arch = %q, want %q", info.Arch, runtime.GOARCH)
	}
}

func TestGetVersionInfo_BundleVersions_ReturnsDefensiveCopy(t *testing.T) {
	t.Parallel()

	// Given default version info.

	// When
	info := GetVersionInfo()
	info.BundleVersions[0] = 99

	// Then
	if BundleVersions[0] != 1 {
		t.Errorf("BundleVersions[0] mutated to %d, want 1", BundleVersions[0])
	}
}
