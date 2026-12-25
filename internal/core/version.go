package core

import (
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
)

const (
	defaultCLIVersion = "0.0.0-dev"

	// SpecVersion is the governing specification edition version (specs/cli/SPEC.md).
	SpecVersion = "1.2.0"
)

// CLIVersion is the Semantic Versioning 2.0.0 version of nit and nitpicking
// injected at build time via -ldflags -X (for example, from Git release tags).
// When empty or invalid SemVer 2.0.0, GetVersionInfo falls back to Go build
// info and then to "0.0.0-dev" so version output always satisfies
// NP-CMD-VERSION-001.
var CLIVersion string

var semverRegexp = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)

func normalizeSemVer(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	trimmed, _ = strings.CutPrefix(trimmed, "v")
	if !semverRegexp.MatchString(trimmed) {
		return "", false
	}
	return trimmed, true
}

func resolveCLIVersion(injected, buildInfoVersion string) string {
	if v, ok := normalizeSemVer(injected); ok {
		return v
	}
	if v, ok := normalizeSemVer(buildInfoVersion); ok {
		return v
	}
	return defaultCLIVersion
}

// BundleVersions lists supported bundle-format versions in ascending order.
var BundleVersions = []int{1}

// VersionInfo holds runtime version and build provenance metadata (NP-CMD-VERSION-001).
type VersionInfo struct {
	Version        string
	SpecVersion    string
	BundleVersions []int
	OS             string
	Arch           string
	Commit         string
	Dirty          *bool
}

// GetVersionInfo returns version and VCS provenance metadata without opening any workspace.
func GetVersionInfo() VersionInfo {
	var mainVersion string
	info := VersionInfo{
		SpecVersion:    SpecVersion,
		BundleVersions: slices.Clone(BundleVersions),
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		mainVersion = bi.Main.Version
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				info.Commit = s.Value
			case "vcs.modified":
				if s.Value == "true" {
					info.Dirty = new(true)
				} else if s.Value == "false" {
					info.Dirty = new(false)
				}
			}
		}
	}
	info.Version = resolveCLIVersion(CLIVersion, mainVersion)
	return info
}
