package memory

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/pinkhop/nitpicking/internal/core"
	"github.com/pinkhop/nitpicking/internal/crdt"
)

const (
	currentSchemaVersion = 2
	saltByteLength       = 32
)

type workspaceData struct {
	info          core.WorkspaceInfo
	ops           []crdt.Operation
	claims        map[string]core.ClaimRecord
	schemaVersion int
	ftsDrifted    bool
}

func (w *workspaceData) clone() *workspaceData {
	cloned := *w
	cloned.ops = slices.Clone(w.ops)
	cloned.claims = maps.Clone(w.claims)
	return &cloned
}

// renew gives the workspace a new identity at the current schema version and drops its
// claims, as Reset and Upgrade both do.
func (w *workspaceData) renew(replicaID string, hlc crdt.HLC) {
	w.info.ReplicaID = replicaID
	w.info.HLC = hlc
	w.claims = make(map[string]core.ClaimRecord)
	w.schemaVersion = currentSchemaVersion
	w.ftsDrifted = false
}

// cloneOperations copies ops and everything their pointer and slice fields refer
// to. Sessions copy operations whenever they accept or return them, because the
// SQLite adapter encodes and decodes them and so never shares memory with a caller.
func cloneOperations(ops []crdt.Operation) []crdt.Operation {
	cloned := slices.Clone(ops)
	for i := range cloned {
		op := &cloned[i]
		op.CausalParent = cloneString(op.CausalParent)
		op.Payload.Parent = cloneString(op.Payload.Parent)
		op.Payload.FieldValue = cloneString(op.Payload.FieldValue)
		op.Payload.ObservedLeafOps = slices.Clone(op.Payload.ObservedLeafOps)
		op.Payload.ObservedSlotOps = slices.Clone(op.Payload.ObservedSlotOps)
	}
	return cloned
}

func cloneString(s *string) *string {
	if s == nil {
		return nil
	}
	return new(*s)
}

// requireUniqueOpIDs stands in for the primary key of SQLite's operations table.
func requireUniqueOpIDs(ops []crdt.Operation) error {
	seen := make(map[string]bool, len(ops))
	for _, op := range ops {
		if seen[op.OpID] {
			return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("operation %q is already stored", op.OpID)}
		}
		seen[op.OpID] = true
	}
	return nil
}

func validateSaltLength(salt []byte) error {
	if len(salt) != saltByteLength {
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("invalid workspace salt length %d (expected %d bytes)", len(salt), saltByteLength)}
	}
	return nil
}

// Store is an in-memory implementation of the four split workspace ports
// (ForManagingWorkspaces, ForInspectingWorkspaces, ForReadingWorkspaces,
// ForWritingWorkspaces) and core.ForAccessingBundleFiles for fast collaboration
// and unit tests.
type Store struct {
	mu         sync.Mutex
	workspaces map[string]*workspaceData // canonical .np path -> data
	corrupt    map[string]*core.StorageError
	ForceBusy  bool

	// The keys of files and dirs are cleaned paths. A path that an operating system
	// would reject, such as "f/" for a file f, therefore reaches the same entry as its
	// cleaned form.
	//
	// filesMu is separate from mu because commands access bundle files while a
	// workspace transaction is open. Lock mu first when both are needed.
	filesMu sync.Mutex
	files   map[string][]byte
	dirs    map[string]bool
}

// NewStore constructs an empty in-memory Store.
func NewStore() *Store {
	return &Store{
		workspaces: make(map[string]*workspaceData),
		corrupt:    make(map[string]*core.StorageError),
		files:      make(map[string][]byte),
		dirs:       map[string]bool{string(filepath.Separator): true},
	}
}

// SeedDir marks a directory and its parents as existing in the in-memory filesystem.
func (s *Store) SeedDir(dir string) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	for dir = filepath.Clean(dir); !s.dirs[dir]; dir = filepath.Dir(dir) {
		s.dirs[dir] = true
	}
}

// MarkCorrupt configures a workspace path to fail with the given StorageError.
func (s *Store) MarkCorrupt(wsPath string, se *core.StorageError) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.corrupt[filepath.Clean(wsPath)] = se
}

// SetFTSDrifted marks the FTS index of an existing workspace as drifted for doctor/fix tests.
func (s *Store) SetFTSDrifted(wsPath string, drifted bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ws, ok := s.workspaces[filepath.Clean(wsPath)]; ok {
		ws.ftsDrifted = drifted
	}
}

// SetSchemaVersion overrides a workspace's schema version for upgrade and compatibility tests.
func (s *Store) SetSchemaVersion(wsPath string, version int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ws, ok := s.workspaces[filepath.Clean(wsPath)]; ok {
		ws.schemaVersion = version
	}
}

func resolveExplicitTarget(explicit, cwd string) string {
	p := explicit
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	p = filepath.Clean(p)
	if filepath.Base(p) == ".np" {
		return p
	}
	return filepath.Join(p, ".np")
}

// InitWorkspace implements core.ForManagingWorkspaces.
func (s *Store) InitWorkspace(ctx context.Context, rootDir, prefix, replicaID string, salt []byte) (_ core.WorkspaceInfo, err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	if err := core.CanceledError(ctx); err != nil {
		return core.WorkspaceInfo{}, err
	}
	if err := validateSaltLength(salt); err != nil {
		return core.WorkspaceInfo{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cleanRoot := filepath.Clean(rootDir)
	s.filesMu.Lock()
	rootExists := s.dirs[cleanRoot]
	s.filesMu.Unlock()
	if !rootExists {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("target directory %s does not exist", cleanRoot)}
	}
	npPath := filepath.Join(cleanRoot, ".np")
	if _, exists := s.workspaces[npPath]; exists {
		return core.WorkspaceInfo{}, core.NewWorkspaceAlreadyExistsError(npPath)
	}
	// SQLite reports an existing workspace without waiting for its lock, so
	// ForceBusy applies only after that check.
	if s.ForceBusy {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageLockTimeout, Message: "workspace is busy"}
	}
	info := core.WorkspaceInfo{
		Path:      npPath,
		Prefix:    prefix,
		ReplicaID: replicaID,
	}
	s.workspaces[npPath] = &workspaceData{
		info:          info,
		claims:        make(map[string]core.ClaimRecord),
		schemaVersion: currentSchemaVersion,
	}
	return info, nil
}

// ReadFile implements core.ForAccessingBundleFiles.
func (s *Store) ReadFile(path string) ([]byte, error) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	p := filepath.Clean(path)
	if s.dirs[p] {
		return nil, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("read bundle %q: is a directory", path)}
	}
	b, ok := s.files[p]
	if !ok {
		return nil, core.NewBundleFileNotFoundError(path)
	}
	return slices.Clone(b), nil
}

// Stat implements core.ForAccessingBundleFiles.
func (s *Store) Stat(path string) (core.FileStat, error) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	p := filepath.Clean(path)
	if s.dirs[p] {
		return core.FileStat{Exists: true, IsDir: true}, nil
	}
	if _, ok := s.files[p]; ok {
		return core.FileStat{Exists: true, IsDir: false}, nil
	}
	return core.FileStat{}, nil
}

// WriteFileAtomic implements core.ForAccessingBundleFiles.
func (s *Store) WriteFileAtomic(ctx context.Context, path string, data []byte) (err error) {
	defer core.ReplaceErrorIfCanceled(ctx, &err)
	if err := core.CanceledError(ctx); err != nil {
		return err
	}
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	p := filepath.Clean(path)
	if !s.dirs[filepath.Dir(p)] {
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("write bundle %q: its parent is not an existing directory", path)}
	}
	if s.dirs[p] {
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("write bundle %q: is a directory", path)}
	}
	s.files[p] = slices.Clone(data)
	return nil
}

// words lowercases text and separates its alphanumeric runs by single spaces, with one more
// at each end. A phrase therefore matches whole words only, as with SQLite's FTS5 unicode61.
func words(text string) string {
	runs := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	return " " + strings.Join(runs, " ") + " "
}

// queryPhrases returns one phrase for each whitespace-separated term of a search query. Like
// FTS5, it ignores terms without letters or numbers.
func queryPhrases(query string) []string {
	var phrases []string
	for _, term := range strings.Fields(query) {
		if phrase := words(term); strings.TrimSpace(phrase) != "" {
			phrases = append(phrases, phrase)
		}
	}
	return phrases
}

// matchesAllPhrases reports whether each phrase occurs in one of fields. No phrases match nothing.
func matchesAllPhrases(phrases []string, fields ...string) bool {
	for _, phrase := range phrases {
		if !slices.ContainsFunc(fields, func(field string) bool { return strings.Contains(words(field), phrase) }) {
			return false
		}
	}
	return len(phrases) > 0
}
