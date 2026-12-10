package render

import (
	"fmt"
	"io"
	"strings"
)

const bareOrientationText = `nitpicking — human-oriented local issue tracker (.np/ workspaces)

Commands:
  ready      List ready leaf tickets in default order
  ticket     Create, show, update, delete, and inspect tickets
  state      Close, defer, undefer, and batch-close tickets
  claim      List, acquire, release, and force-break local claims
  query      List, search, and tally workspace tickets
  rel        Manage blocking/related links and inspect hierarchy trees
  label      Set, remove, propagate, and list workspace labels
  comment    Add, view, and search immutable ticket comments
  workspace  Initialize, inspect, diagnose, fix, and reset workspaces
  bundle     Create, restore, merge, and combine CRDT v1 bundles
  author     Generate valid session author names
  version    Print CLI, core contract, bundle format, and platform versions

Shared Flags (primary arg positional where shown in --help; options use flags):
  --workspace <path>  Target .np/ directory or project root (env: NP_WORKSPACE)
  --prefix <prefix>   Project prefix, 1-10 ASCII letters (env: NP_PREFIX)
  --author <name>     Caller identity for mutations/claims (env: NP_AUTHOR)

Help:
  nitpicking --help
  nitpicking <group> --help
  nitpicking <group> <subcommand> --help
`

// VersionInfo describes the metadata emitted by nitpicking version.
type VersionInfo struct {
	Version             string
	CoreContractVersion string
	BundleVersion       int
	OS                  string
	Arch                string
	GoVersion           string
	VCSRevision         string
	VCSTime             string
	VCSModified         *bool
}

// RenderOrientation writes the bare nitpicking orientation text to w.
func RenderOrientation(w io.Writer) error {
	_, err := io.WriteString(w, bareOrientationText)
	return err
}

// RenderAuthor writes the bare generated session author string for shell substitution.
func RenderAuthor(w io.Writer, author string) error {
	_, err := io.WriteString(w, author+"\n")
	return err
}

// RenderVersion writes human-readable version and platform metadata to w.
func RenderVersion(w io.Writer, cfg Config, info VersionInfo) error {
	res := cfg.Resolve()
	pal := NewPalette(res.Color)

	var b strings.Builder
	b.WriteString(pal.Bold("nitpicking"))
	b.WriteByte(' ')
	b.WriteString(pal.Cyan(info.Version))
	b.WriteByte('\n')

	b.WriteString(PadLabel(pal, "core:", 13))
	b.WriteString(info.CoreContractVersion)
	b.WriteString("  ·  ")
	b.WriteString(pal.Dim("bundle-format:"))
	b.WriteByte(' ')
	b.WriteString(fmt.Sprintf("%d", info.BundleVersion))
	b.WriteString("  ·  ")
	b.WriteString(pal.Dim("platform:"))
	b.WriteByte(' ')
	b.WriteString(info.OS)
	b.WriteByte('/')
	b.WriteString(info.Arch)
	b.WriteByte('\n')

	if info.GoVersion != "" || info.VCSRevision != "" {
		b.WriteString(PadLabel(pal, "build:", 13))
		var parts []string
		if info.GoVersion != "" {
			parts = append(parts, info.GoVersion)
		}
		if info.VCSRevision != "" {
			rev := info.VCSRevision
			if len(rev) > 12 {
				rev = rev[:12]
			}
			if info.VCSModified != nil && *info.VCSModified {
				rev += "+dirty"
			}
			parts = append(parts, "vcs "+rev)
		}
		if info.VCSTime != "" {
			parts = append(parts, info.VCSTime)
		}
		b.WriteString(strings.Join(parts, "  ·  "))
		b.WriteByte('\n')
	}

	_, err := io.WriteString(w, b.String())
	return err
}
