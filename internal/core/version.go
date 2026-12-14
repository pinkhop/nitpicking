package core

import (
	"runtime"
	"runtime/debug"
)

const (
	// CLIVersion is the initial semantic version of nit and nitpicking (docs/DESIGN.md).
	CLIVersion = "0.5.0"

	// SpecVersion is the governing specification edition version (specs/cli/SPEC.md).
	SpecVersion = "1.0.0"
)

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
	info := VersionInfo{
		Version:        CLIVersion,
		SpecVersion:    SpecVersion,
		BundleVersions: append([]int(nil), BundleVersions...),
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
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
	return info
}
