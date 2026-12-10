package bbolt

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core/validation"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	bolt "go.etcd.io/bbolt"
	bolterrors "go.etcd.io/bbolt/errors"
)

const (
	searchLockTimeout = 5 * time.Second

	termMaskTicketText byte = 0x01
	termMaskComment    byte = 0x02
)

func searchDBPath(workspacePath string) string {
	return filepath.Join(resolveNPDir(workspacePath), dbFileName)
}

// GetGeneration returns the search index synchronization generation for workspacePath.
func (a *Adapter) GetGeneration(ctx context.Context, workspacePath string) (int64, error) {
	db, err := openBoltDB(ctx, searchDBPath(workspacePath), true, searchLockTimeout)
	if err != nil {
		return 0, err
	}
	defer func() {
		// Best-effort close of read-only search metadata DB.
		_ = db.Close()
	}()

	var gen int64 = -1
	err = db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketSearchMeta)
		if b == nil {
			return nil
		}
		raw := b.Get([]byte(searchMetaKeyGeneration))
		if raw == nil {
			return nil
		}
		var decoded int64
		if decErr := cborUnmarshal(raw, &decoded); decErr != nil {
			return nil
		}
		gen = decoded
		return nil
	})
	if err != nil {
		return 0, translateError("read search generation", err)
	}
	return gen, nil
}

// RebuildIndex replaces the inverted-token search index for workspacePath atomically.
func (a *Adapter) RebuildIndex(ctx context.Context, workspacePath string, generation int64, docs []core.SearchDocument) error {
	db, err := openBoltDB(ctx, searchDBPath(workspacePath), false, searchLockTimeout)
	if err != nil {
		return err
	}
	defer func() {
		// Best-effort close of search rebuild DB.
		_ = db.Close()
	}()

	err = db.Update(func(tx *bolt.Tx) error {
		for _, name := range [][]byte{bucketSearchDocs, bucketSearchTerms} {
			if delErr := tx.DeleteBucket(name); delErr != nil && !errors.Is(delErr, bolterrors.ErrBucketNotFound) {
				return delErr
			}
			if _, createErr := tx.CreateBucket(name); createErr != nil {
				return createErr
			}
		}
		docsB := tx.Bucket(bucketSearchDocs)
		termsB := tx.Bucket(bucketSearchTerms)
		for _, doc := range docs {
			if putErr := indexSearchDoc(docsB, termsB, doc); putErr != nil {
				return putErr
			}
		}
		return setSearchGeneration(tx, generation)
	})
	if err != nil {
		return translateError("rebuild search index", err)
	}
	return nil
}

// UpsertDocument updates one ticket's search document and inverted tokens, advancing generation.
func (a *Adapter) UpsertDocument(ctx context.Context, workspacePath string, generation int64, doc core.SearchDocument) error {
	db, err := openBoltDB(ctx, searchDBPath(workspacePath), false, searchLockTimeout)
	if err != nil {
		return err
	}
	defer func() {
		// Best-effort close of search upsert DB.
		_ = db.Close()
	}()

	err = db.Update(func(tx *bolt.Tx) error {
		docsB, err := tx.CreateBucketIfNotExists(bucketSearchDocs)
		if err != nil {
			return err
		}
		termsB, err := tx.CreateBucketIfNotExists(bucketSearchTerms)
		if err != nil {
			return err
		}
		if err := removeSearchDoc(docsB, termsB, doc.TicketID); err != nil {
			return err
		}
		if err := indexSearchDoc(docsB, termsB, doc); err != nil {
			return err
		}
		return setSearchGeneration(tx, generation)
	})
	if err != nil {
		return translateError("upsert search document", err)
	}
	return nil
}

// DeleteDocument removes a deleted ticket from search buckets and advances generation.
func (a *Adapter) DeleteDocument(ctx context.Context, workspacePath string, generation int64, ticketID string) error {
	db, err := openBoltDB(ctx, searchDBPath(workspacePath), false, searchLockTimeout)
	if err != nil {
		return err
	}
	defer func() {
		// Best-effort close of search delete DB.
		_ = db.Close()
	}()

	err = db.Update(func(tx *bolt.Tx) error {
		docsB := tx.Bucket(bucketSearchDocs)
		termsB := tx.Bucket(bucketSearchTerms)
		if docsB != nil && termsB != nil {
			if err := removeSearchDoc(docsB, termsB, ticketID); err != nil {
				return err
			}
		}
		return setSearchGeneration(tx, generation)
	})
	if err != nil {
		return translateError("delete search document", err)
	}
	return nil
}

func setSearchGeneration(tx *bolt.Tx, generation int64) error {
	b, err := tx.CreateBucketIfNotExists(bucketSearchMeta)
	if err != nil {
		return err
	}
	encoded, err := cborMarshal(generation)
	if err != nil {
		return err
	}
	return b.Put([]byte(searchMetaKeyGeneration), encoded)
}

func docTokenMasks(doc core.SearchDocument) map[string]byte {
	masks := make(map[string]byte)
	for _, field := range []string{doc.Title, doc.Description, doc.AcceptanceCriteria} {
		for _, tok := range extractWordTokensASCIIFold(field) {
			masks[tok] |= termMaskTicketText
		}
	}
	for _, c := range doc.Comments {
		for _, tok := range extractWordTokensASCIIFold(c.Body) {
			masks[tok] |= termMaskComment
		}
	}
	return masks
}

func encodeSearchTermKey(token, ticketID string) []byte {
	key := make([]byte, 0, len(token)+1+len(ticketID))
	key = append(key, token...)
	key = append(key, 0x00)
	key = append(key, ticketID...)
	return key
}

func indexSearchDoc(docsB, termsB *bolt.Bucket, doc core.SearchDocument) error {
	raw, err := encodeSearchDoc(doc)
	if err != nil {
		return err
	}
	if err := docsB.Put([]byte(doc.TicketID), raw); err != nil {
		return err
	}
	for tok, mask := range docTokenMasks(doc) {
		if err := termsB.Put(encodeSearchTermKey(tok, doc.TicketID), []byte{mask}); err != nil {
			return err
		}
	}
	return nil
}

func removeSearchDoc(docsB, termsB *bolt.Bucket, ticketID string) error {
	idBytes := []byte(ticketID)
	raw := docsB.Get(idBytes)
	if raw == nil {
		return nil
	}
	if oldDoc, err := decodeSearchDoc(raw); err == nil {
		for tok := range docTokenMasks(oldDoc) {
			if delErr := termsB.Delete(encodeSearchTermKey(tok, ticketID)); delErr != nil {
				return delErr
			}
		}
	}
	return docsB.Delete(idBytes)
}

func collectCandidateIDs(tx *bolt.Tx, tokens []string, requiredMask byte) ([]string, error) {
	docsB := tx.Bucket(bucketSearchDocs)
	if docsB == nil {
		return nil, nil
	}
	if len(tokens) == 0 {
		var all []string
		cur := docsB.Cursor()
		for k, _ := cur.First(); k != nil; k, _ = cur.Next() {
			all = append(all, string(k))
		}
		return all, nil
	}

	termsB := tx.Bucket(bucketSearchTerms)
	if termsB == nil {
		return nil, nil
	}

	var candidates map[string]struct{}
	for i, tok := range tokens {
		prefix := make([]byte, 0, len(tok)+1)
		prefix = append(prefix, tok...)
		prefix = append(prefix, 0x00)

		matchedForToken := make(map[string]struct{})
		cur := termsB.Cursor()
		for k, v := cur.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, v = cur.Next() {
			if len(v) == 0 || (v[0]&requiredMask) == 0 {
				continue
			}
			ticketID := string(k[len(prefix):])
			if i == 0 {
				matchedForToken[ticketID] = struct{}{}
			} else if _, ok := candidates[ticketID]; ok {
				matchedForToken[ticketID] = struct{}{}
			}
		}
		candidates = matchedForToken
		if len(candidates) == 0 {
			return nil, nil
		}
	}
	return slices.Sorted(maps.Keys(candidates)), nil
}

// SearchTickets executes filtered ticket search honoring CORE-QUERY-005 recall and scope rules.
func (a *Adapter) SearchTickets(ctx context.Context, q core.SearchTicketsQuery) ([]string, error) {
	db, err := openBoltDB(ctx, searchDBPath(q.WorkspacePath), true, searchLockTimeout)
	if err != nil {
		return nil, err
	}
	defer func() {
		// Best-effort close of read-only search query DB.
		_ = db.Close()
	}()

	tokens := extractWordTokensASCIIFold(q.Query)
	requiredMask := termMaskTicketText
	if q.IncludeComments {
		requiredMask |= termMaskComment
	}

	var titleHits, bodyHits, commentHits []string
	err = db.View(func(tx *bolt.Tx) error {
		docsB := tx.Bucket(bucketSearchDocs)
		if docsB == nil {
			return nil
		}
		candidateIDs, candErr := collectCandidateIDs(tx, tokens, requiredMask)
		if candErr != nil {
			return candErr
		}
		for _, id := range candidateIDs {
			raw := docsB.Get([]byte(id))
			if raw == nil {
				continue
			}
			doc, decErr := decodeSearchDoc(raw)
			if decErr != nil {
				return decErr
			}
			if len(q.States) > 0 && !slices.Contains(q.States, doc.State) {
				continue
			}
			if !matchesLabelFiltersBBolt(doc.Labels, q.Labels) {
				continue
			}
			switch {
			case validation.ContainsWholeWordASCIIFold(doc.Title, q.Query):
				titleHits = append(titleHits, id)
			case validation.ContainsWholeWordASCIIFold(doc.Description, q.Query) ||
				validation.ContainsWholeWordASCIIFold(doc.AcceptanceCriteria, q.Query):
				bodyHits = append(bodyHits, id)
			case q.IncludeComments:
				for _, c := range doc.Comments {
					if validation.ContainsWholeWordASCIIFold(c.Body, q.Query) {
						commentHits = append(commentHits, id)
						break
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, translateError("search tickets", err)
	}

	slices.Sort(titleHits)
	slices.Sort(bodyHits)
	slices.Sort(commentHits)
	ordered := make([]string, 0, len(titleHits)+len(bodyHits)+len(commentHits))
	ordered = append(ordered, titleHits...)
	ordered = append(ordered, bodyHits...)
	ordered = append(ordered, commentHits...)
	return ordered, nil
}

// SearchComments executes scoped comment search honoring CORE-QUERY-006.
func (a *Adapter) SearchComments(ctx context.Context, q core.SearchCommentsQuery) ([]nitpicking.CommentSearchResult, error) {
	db, err := openBoltDB(ctx, searchDBPath(q.WorkspacePath), true, searchLockTimeout)
	if err != nil {
		return nil, err
	}
	defer func() {
		// Best-effort close of read-only comment search DB.
		_ = db.Close()
	}()

	tokens := extractWordTokensASCIIFold(q.Query)
	var results []nitpicking.CommentSearchResult

	err = db.View(func(tx *bolt.Tx) error {
		docsB := tx.Bucket(bucketSearchDocs)
		if docsB == nil {
			return nil
		}
		candidateIDs, candErr := collectCandidateIDs(tx, tokens, termMaskComment)
		if candErr != nil {
			return candErr
		}
		for _, id := range candidateIDs {
			if q.AllowedTicketIDs != nil {
				if _, allowed := q.AllowedTicketIDs[id]; !allowed {
					continue
				}
			}
			raw := docsB.Get([]byte(id))
			if raw == nil {
				continue
			}
			doc, decErr := decodeSearchDoc(raw)
			if decErr != nil {
				return decErr
			}
			if !matchesLabelFiltersBBolt(doc.Labels, q.Labels) {
				continue
			}
			for _, c := range doc.Comments {
				if q.AuthorKey != "" && validation.AuthorComparisonKey(c.Author) != q.AuthorKey {
					continue
				}
				if validation.ContainsWholeWordASCIIFold(c.Body, q.Query) {
					results = append(results, nitpicking.CommentSearchResult{
						TicketID: doc.TicketID,
						Comment:  c,
					})
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, translateError("search comments", err)
	}

	slices.SortFunc(results, func(a, b nitpicking.CommentSearchResult) int {
		return cmp.Or(
			cmp.Compare(a.Comment.CreatedAt.UnixMilli(), b.Comment.CreatedAt.UnixMilli()),
			strings.Compare(a.TicketID, b.TicketID),
			strings.Compare(a.Comment.ID, b.Comment.ID),
		)
	})
	return results, nil
}

func matchesLabelFiltersBBolt(labels []core.MaterializedLabel, filters []nitpicking.LabelFilter) bool {
	for _, f := range filters {
		fold := validation.LabelKeyFold(f.Key)
		found := false
		for _, lbl := range labels {
			if lbl.KeyFold != fold {
				continue
			}
			if f.Wildcard || lbl.ValueNorm == validation.LabelValueComparisonKey(f.Value) {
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
