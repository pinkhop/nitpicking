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

type workspaceData struct {
	info   core.WorkspaceInfo
	ops    []crdt.Operation
	claims map[string]core.ClaimRecord
	salt   []byte
}

func (w *workspaceData) clone() *workspaceData {
	return &workspaceData{
		info:   w.info,
		ops:    slices.Clone(w.ops),
		claims: maps.Clone(w.claims),
		salt:   slices.Clone(w.salt),
	}
}

// Store is an in-memory implementation of core.ForStoringWorkspace and
// core.ForAccessingBundleFiles for fast collaboration and unit tests.
type Store struct {
	mu         sync.Mutex
	workspaces map[string]*workspaceData // canonical .np path -> data
	corrupt    map[string]*core.StorageError
	ftsDrifted map[string]bool
	ForceBusy  bool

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
		ftsDrifted: make(map[string]bool),
		files:      make(map[string][]byte),
		dirs:       map[string]bool{"/": true},
	}
}

// SeedDir marks a directory path as existing in the in-memory filesystem.
func (s *Store) SeedDir(dir string) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	s.dirs[filepath.Clean(dir)] = true
}

// MarkCorrupt configures a workspace path to fail with the given StorageError.
func (s *Store) MarkCorrupt(wsPath string, se *core.StorageError) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.corrupt[filepath.Clean(wsPath)] = se
}

// SetFTSDrifted marks a workspace's FTS index as drifted for doctor/fix tests.
func (s *Store) SetFTSDrifted(wsPath string, drifted bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ftsDrifted[filepath.Clean(wsPath)] = drifted
}

func (s *Store) resolveExplicitTarget(explicit, cwd string) string {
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

// DiscoverWorkspace implements core.ForStoringWorkspace.
func (s *Store) DiscoverWorkspace(_ context.Context, opts core.DiscoveryOptions) (core.WorkspaceLocation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ForceBusy {
		return core.WorkspaceLocation{}, &core.StorageError{Kind: core.StorageLockTimeout, Message: "workspace is busy"}
	}

	if opts.ExplicitWorkspace != "" {
		npPath := s.resolveExplicitTarget(opts.ExplicitWorkspace, opts.CWD)
		if se := s.corrupt[npPath]; se != nil {
			return core.WorkspaceLocation{}, se
		}
		ws, ok := s.workspaces[npPath]
		if !ok {
			return core.WorkspaceLocation{}, core.NewError(core.CategoryNotFound, "workspace_not_found", "Workspace not found",
				fmt.Sprintf("no .np workspace found at %s", npPath))
		}
		if opts.ExplicitPrefix != "" && ws.info.Prefix != opts.ExplicitPrefix {
			err := core.NewError(core.CategoryPrefixMismatch, "workspace_prefix_mismatch", "Prefix mismatch",
				fmt.Sprintf("workspace prefix %q does not match expected prefix %q", ws.info.Prefix, opts.ExplicitPrefix))
			err.Context = &core.ErrorContext{ExpectedPrefix: opts.ExplicitPrefix, ActualPrefix: ws.info.Prefix}
			return core.WorkspaceLocation{}, err
		}
		return core.WorkspaceLocation{Path: npPath, Prefix: ws.info.Prefix}, nil
	}

	targetPrefix := opts.ExplicitPrefix
	if targetPrefix == "" {
		targetPrefix = opts.InferredPrefix
	}

	dir := filepath.Clean(opts.CWD)
	for {
		npPath := filepath.Join(dir, ".np")
		if se := s.corrupt[npPath]; se != nil {
			return core.WorkspaceLocation{}, se
		}
		if ws, ok := s.workspaces[npPath]; ok {
			if targetPrefix == "" || ws.info.Prefix == targetPrefix {
				return core.WorkspaceLocation{Path: npPath, Prefix: ws.info.Prefix}, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return core.WorkspaceLocation{}, core.NewError(core.CategoryNotFound, "workspace_not_found", "Workspace not found",
		"no matching .np workspace found")
}

// DiscoverForDoctor implements core.ForStoringWorkspace.
func (s *Store) DiscoverForDoctor(_ context.Context, opts core.DiscoveryOptions) (string, *core.StorageError, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ForceBusy {
		return "", &core.StorageError{Kind: core.StorageLockTimeout, Message: "workspace is busy"}, nil
	}

	if opts.ExplicitWorkspace != "" {
		npPath := s.resolveExplicitTarget(opts.ExplicitWorkspace, opts.CWD)
		if se := s.corrupt[npPath]; se != nil {
			return npPath, se, nil
		}
		ws, ok := s.workspaces[npPath]
		if !ok {
			return npPath, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("no workspace at %s", npPath)}, nil
		}
		if opts.ExplicitPrefix != "" && ws.info.Prefix != opts.ExplicitPrefix {
			err := core.NewError(core.CategoryPrefixMismatch, "workspace_prefix_mismatch", "Prefix mismatch",
				fmt.Sprintf("workspace prefix %q does not match expected prefix %q", ws.info.Prefix, opts.ExplicitPrefix))
			err.Context = &core.ErrorContext{ExpectedPrefix: opts.ExplicitPrefix, ActualPrefix: ws.info.Prefix}
			return "", nil, err
		}
		return npPath, nil, nil
	}

	dir := filepath.Clean(opts.CWD)
	for {
		npPath := filepath.Join(dir, ".np")
		if se := s.corrupt[npPath]; se != nil {
			return npPath, se, nil
		}
		if ws, ok := s.workspaces[npPath]; ok {
			if opts.ExplicitPrefix == "" || ws.info.Prefix == opts.ExplicitPrefix {
				return npPath, nil, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return opts.CWD, &core.StorageError{Kind: core.StorageIOError, Message: "no matching .np workspace found"}, nil
}

// InitWorkspace implements core.ForStoringWorkspace.
func (s *Store) InitWorkspace(_ context.Context, rootDir, prefix, replicaID string, salt []byte) (core.WorkspaceInfo, error) {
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
		return core.WorkspaceInfo{}, core.NewError(core.CategoryAlreadyExists, "workspace_already_exists", "Workspace already exists",
			fmt.Sprintf("workspace already initialized at %s", npPath))
	}
	info := core.WorkspaceInfo{
		Path:      npPath,
		Prefix:    prefix,
		ReplicaID: replicaID,
	}
	s.workspaces[npPath] = &workspaceData{
		info:   info,
		claims: make(map[string]core.ClaimRecord),
		salt:   slices.Clone(salt),
	}
	return info, nil
}

// Read implements core.ForStoringWorkspace.
func (s *Store) Read(_ context.Context, wsPath string, fn func(core.WorkspaceReader) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ForceBusy {
		return &core.StorageError{Kind: core.StorageLockTimeout, Message: "workspace is busy"}
	}
	if se := s.corrupt[wsPath]; se != nil {
		return se
	}
	ws, ok := s.workspaces[wsPath]
	if !ok {
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("workspace %s not found", wsPath)}
	}
	return fn(&memTx{ws: ws.clone()})
}

// Write implements core.ForStoringWorkspace.
func (s *Store) Write(_ context.Context, wsPath string, fn func(core.WorkspaceWriter) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ForceBusy {
		return &core.StorageError{Kind: core.StorageLockTimeout, Message: "workspace is busy"}
	}
	if se := s.corrupt[wsPath]; se != nil {
		return se
	}
	ws, ok := s.workspaces[wsPath]
	if !ok {
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("workspace %s not found", wsPath)}
	}
	snap := ws.clone()
	tx := &memTx{ws: snap}
	if err := fn(tx); err != nil {
		return err // Rollback by discarding snap.
	}
	s.workspaces[wsPath] = snap
	return nil
}

// ResetWorkspace implements core.ForStoringWorkspace.
func (s *Store) ResetWorkspace(_ context.Context, wsPath, newReplicaID string, newSalt []byte) (core.WorkspaceInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ForceBusy {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageLockTimeout, Message: "workspace is busy"}
	}
	if se := s.corrupt[wsPath]; se != nil {
		return core.WorkspaceInfo{}, se
	}
	ws, ok := s.workspaces[wsPath]
	if !ok {
		return core.WorkspaceInfo{}, &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("workspace %s not found", wsPath)}
	}
	ws.ops = nil
	ws.claims = make(map[string]core.ClaimRecord)
	ws.info.ReplicaID = newReplicaID
	ws.info.HLC = crdt.HLC{}
	ws.salt = slices.Clone(newSalt)
	s.ftsDrifted[wsPath] = false
	return ws.info, nil
}

// InspectIntegrity implements core.ForStoringWorkspace.
func (s *Store) InspectIntegrity(_ context.Context, wsPath string) (core.IntegrityReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ForceBusy {
		return core.IntegrityReport{OpenError: &core.StorageError{Kind: core.StorageLockTimeout, Message: "workspace is busy"}}, nil
	}
	if se := s.corrupt[wsPath]; se != nil {
		return core.IntegrityReport{OpenError: se}, nil
	}
	if _, ok := s.workspaces[wsPath]; !ok {
		return core.IntegrityReport{OpenError: &core.StorageError{Kind: core.StorageIOError, Message: "missing workspace"}}, nil
	}
	return core.IntegrityReport{FTSDrifted: s.ftsDrifted[wsPath]}, nil
}

// RebuildSearchIndex implements core.ForStoringWorkspace.
func (s *Store) RebuildSearchIndex(_ context.Context, wsPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ForceBusy {
		return &core.StorageError{Kind: core.StorageLockTimeout, Message: "workspace is busy"}
	}
	if se := s.corrupt[wsPath]; se != nil {
		return se
	}
	if _, ok := s.workspaces[wsPath]; !ok {
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("workspace %s not found", wsPath)}
	}
	s.ftsDrifted[wsPath] = false
	return nil
}

// ReadFile implements core.ForAccessingBundleFiles.
func (s *Store) ReadFile(path string) ([]byte, error) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	b, ok := s.files[filepath.Clean(path)]
	if !ok {
		return nil, core.NewError(core.CategoryNotFound, "file_not_found", "File not found",
			fmt.Sprintf("bundle file %s does not exist", path))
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
func (s *Store) WriteFileAtomic(path string, data []byte) error {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	p := filepath.Clean(path)
	if !s.dirs[filepath.Dir(p)] {
		return &core.StorageError{Kind: core.StorageIOError, Message: fmt.Sprintf("parent directory of %s does not exist", p)}
	}
	s.files[p] = slices.Clone(data)
	return nil
}

type memTx struct {
	ws *workspaceData
}

func (m *memTx) Metadata() core.WorkspaceInfo {
	return m.ws.info
}

func (m *memTx) AllOperations() ([]crdt.Operation, error) {
	return slices.Clone(m.ws.ops), nil
}

func (m *memTx) ListClaims() ([]core.ClaimRecord, error) {
	out := make([]core.ClaimRecord, 0, len(m.ws.claims))
	for _, cl := range m.ws.claims {
		out = append(out, cl)
	}
	slices.SortFunc(out, func(a, b core.ClaimRecord) int {
		return strings.Compare(a.TicketID, b.TicketID)
	})
	return out, nil
}

func (m *memTx) SearchTickets(query string, includeComments bool) ([]string, error) {
	phrases := queryTokenPhrases(query)
	if len(phrases) == 0 {
		return nil, nil
	}
	reduced := crdt.Reduce(m.ws.ops)
	var out []string
	for tid, mt := range reduced.Tickets {
		matched := matchesAllPhrases(phrases, mt.Title, mt.Description, mt.AcceptanceCriteria, mt.Author)
		if !matched && includeComments {
			for _, c := range mt.Comments {
				if matchesAllPhrases(phrases, c.Body, c.Author) {
					matched = true
					break
				}
			}
		}
		if matched {
			out = append(out, tid)
		}
	}
	slices.Sort(out)
	return out, nil
}

func (m *memTx) SearchComments(query string) ([]string, error) {
	phrases := queryTokenPhrases(query)
	if len(phrases) == 0 {
		return nil, nil
	}
	reduced := crdt.Reduce(m.ws.ops)
	var out []string
	for _, mt := range reduced.Tickets {
		for _, c := range mt.Comments {
			if matchesAllPhrases(phrases, c.Body, c.Author) {
				out = append(out, c.CommentID)
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

// queryTokenPhrases splits raw on Unicode whitespace and tokenizes each term into
// lowercased alphanumeric runs, mirroring SQLite FTS5 unicode61 with each whitespace
// field quoted as a phrase and combined under implicit AND semantics.
func queryTokenPhrases(raw string) [][]string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return nil
	}
	phrases := make([][]string, 0, len(fields))
	for _, f := range fields {
		toks := tokenizeUnicode(f)
		if len(toks) == 0 {
			// Empty-token punctuation terms are ignored by FTS5 alongside real terms;
			// if every term is empty, phrases stays empty and matches nothing.
			continue
		}
		phrases = append(phrases, toks)
	}
	return phrases
}

func tokenizeUnicode(s string) []string {
	var tokens []string
	var cur strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func matchesAllPhrases(phrases [][]string, fields ...string) bool {
	tokenized := make([][]string, len(fields))
	for i, f := range fields {
		tokenized[i] = tokenizeUnicode(f)
	}
	for _, phrase := range phrases {
		found := false
		for _, fieldTokens := range tokenized {
			if containsTokenPhrase(fieldTokens, phrase) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func containsTokenPhrase(tokens, phrase []string) bool {
	if len(phrase) == 0 || len(phrase) > len(tokens) {
		return false
	}
	for i := range len(tokens) - len(phrase) + 1 {
		if slices.Equal(tokens[i:i+len(phrase)], phrase) {
			return true
		}
	}
	return false
}

func (m *memTx) AppendOperations(ops []crdt.Operation, newHLC crdt.HLC) error {
	if len(ops) == 0 {
		return nil
	}
	m.ws.ops = append(m.ws.ops, ops...)
	m.ws.info.HLC = newHLC
	return nil
}

func (m *memTx) ReplaceAllOperations(ops []crdt.Operation, newReplicaID string, newHLC crdt.HLC) error {
	m.ws.ops = slices.Clone(ops)
	m.ws.info.ReplicaID = newReplicaID
	m.ws.info.HLC = newHLC
	return nil
}

func (m *memTx) PutClaim(claim core.ClaimRecord) error {
	m.ws.claims[claim.TicketID] = claim
	return nil
}

func (m *memTx) DeleteClaim(ticketID string) error {
	delete(m.ws.claims, ticketID)
	return nil
}

func (m *memTx) ClearAllClaims() error {
	clear(m.ws.claims)
	return nil
}
