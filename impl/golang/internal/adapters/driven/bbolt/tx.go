package bbolt

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/core"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
	bolt "go.etcd.io/bbolt"
	bolterrors "go.etcd.io/bbolt/errors"
)

type workspaceHandle struct {
	npDir       string
	dbPath      string
	lockTimeout time.Duration
	closed      atomic.Bool
}

func (h *workspaceHandle) Close() error {
	h.closed.Store(true)
	return nil
}

func (h *workspaceHandle) InReadTx(ctx context.Context, fn func(tx core.ReadTx) error) error {
	if h.closed.Load() {
		return &core.StoreError{Kind: core.StoreErrClosed, Message: "workspace handle is closed"}
	}
	db, err := openBoltDB(ctx, h.dbPath, true, h.lockTimeout)
	if err != nil {
		return err
	}
	defer func() {
		// Best-effort close of read-only transaction DB.
		_ = db.Close()
	}()

	err = db.View(func(tx *bolt.Tx) error {
		_, sm, metaErr := readAndVerifyMeta(tx, h.npDir)
		if metaErr != nil {
			return metaErr
		}
		if macErr := verifyIntegrityMAC(tx, sm.IntegritySalt); macErr != nil {
			return macErr
		}
		return fn(&boltTx{tx: tx, npDir: h.npDir})
	})
	if err != nil {
		return translateError("read transaction failed", err)
	}
	return nil
}

func (h *workspaceHandle) InWriteTx(ctx context.Context, fn func(tx core.WriteTx) error) error {
	if h.closed.Load() {
		return &core.StoreError{Kind: core.StoreErrClosed, Message: "workspace handle is closed"}
	}
	db, err := openBoltDB(ctx, h.dbPath, false, h.lockTimeout)
	if err != nil {
		return err
	}
	defer func() {
		// Best-effort close of write transaction DB.
		_ = db.Close()
	}()

	err = db.Update(func(tx *bolt.Tx) error {
		_, sm, metaErr := readAndVerifyMeta(tx, h.npDir)
		if metaErr != nil {
			return metaErr
		}
		if macErr := verifyIntegrityMAC(tx, sm.IntegritySalt); macErr != nil {
			return macErr
		}
		if fnErr := fn(&boltTx{tx: tx, npDir: h.npDir}); fnErr != nil {
			return fnErr
		}
		_, updatedSM, metaErr := readAndVerifyMeta(tx, h.npDir)
		if metaErr != nil {
			return metaErr
		}
		macBytes, macErr := computeIntegrityMAC(tx, updatedSM.IntegritySalt)
		if macErr != nil {
			return macErr
		}
		return tx.Bucket(bucketMeta).Put([]byte(metaKeyIntegrityMAC), macBytes)
	})
	if err != nil {
		return translateError("write transaction failed", err)
	}
	return nil
}

type boltTx struct {
	tx    *bolt.Tx
	npDir string
}

func (tx *boltTx) GetMeta() (core.WorkspaceMeta, error) {
	meta, _, err := readAndVerifyMeta(tx.tx, tx.npDir)
	return meta, err
}

func (tx *boltTx) SetMeta(meta core.WorkspaceMeta) error {
	_, curSM, err := readAndVerifyMeta(tx.tx, tx.npDir)
	if err != nil {
		return err
	}
	curSM.Prefix = meta.Prefix
	curSM.ReplicaID = meta.ReplicaID
	curSM.HLCPhysicalMS = meta.HLC.PhysicalMS
	curSM.HLCLogical = meta.HLC.LogicalCounter
	curSM.MutationSeq = meta.MutationSeq

	encoded, err := encodeStoredMeta(curSM)
	if err != nil {
		return err
	}
	return tx.tx.Bucket(bucketMeta).Put([]byte(metaKeyWorkspace), encoded)
}

func (tx *boltTx) ListOperations() ([]nitpicking.Operation, error) {
	b := tx.tx.Bucket(bucketOperations)
	if b == nil {
		return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "operations bucket missing"}
	}
	var ops []nitpicking.Operation
	cur := b.Cursor()
	for k, v := cur.First(); k != nil; k, v = cur.Next() {
		op, err := decodeOperation(v)
		if err != nil {
			return nil, err
		}
		ops = append(ops, op)
	}
	return ops, nil
}

func (tx *boltTx) ListTicketOperations(ticketID string) ([]nitpicking.Operation, error) {
	idxB := tx.tx.Bucket(bucketOpByTicket)
	opsB := tx.tx.Bucket(bucketOperations)
	if idxB == nil || opsB == nil {
		return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "operations buckets missing"}
	}
	prefix := make([]byte, 0, len(ticketID)+1)
	prefix = append(prefix, ticketID...)
	prefix = append(prefix, 0x00)

	var ops []nitpicking.Operation
	cur := idxB.Cursor()
	for k, _ := cur.Seek(prefix); k != nil && bytes.HasPrefix(k, prefix); k, _ = cur.Next() {
		stampKey := k[len(prefix):]
		raw := opsB.Get(stampKey)
		if raw == nil {
			return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "dangling op_by_ticket index entry"}
		}
		op, err := decodeOperation(raw)
		if err != nil {
			return nil, err
		}
		ops = append(ops, op)
	}
	return ops, nil
}

func (tx *boltTx) AppendOperations(ops []nitpicking.Operation) error {
	opsB := tx.tx.Bucket(bucketOperations)
	idxB := tx.tx.Bucket(bucketOpByTicket)
	opIDsB := tx.tx.Bucket(bucketOpIDs)
	if opsB == nil || idxB == nil || opIDsB == nil {
		return &core.StoreError{Kind: core.StoreErrCorrupted, Message: "operations buckets missing"}
	}

	for _, op := range ops {
		if opIDsB.Get([]byte(op.OpID)) != nil {
			return &core.StoreError{Kind: core.StoreErrCorrupted, Message: "duplicate op_id"}
		}
		stampKey, err := encodeOperationStampKey(op.HLC, op.ReplicaID, op.OpID)
		if err != nil {
			return err
		}
		raw, err := encodeOperation(op)
		if err != nil {
			return err
		}
		if err := opsB.Put(stampKey, raw); err != nil {
			return err
		}
		ticketKey := make([]byte, 0, len(op.TicketID)+1+len(stampKey))
		ticketKey = append(ticketKey, op.TicketID...)
		ticketKey = append(ticketKey, 0x00)
		ticketKey = append(ticketKey, stampKey...)
		if err := idxB.Put(ticketKey, []byte{}); err != nil {
			return err
		}
		if err := opIDsB.Put([]byte(op.OpID), stampKey); err != nil {
			return err
		}
	}
	return nil
}

func (tx *boltTx) HasTicketID(ticketID string) (bool, error) {
	ticketsB := tx.tx.Bucket(bucketTickets)
	tombB := tx.tx.Bucket(bucketTombstones)
	if ticketsB == nil || tombB == nil {
		return false, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "ticket buckets missing"}
	}
	idBytes := []byte(ticketID)
	return ticketsB.Get(idBytes) != nil || tombB.Get(idBytes) != nil, nil
}

func (tx *boltTx) GetTicket(ticketID string) (core.MaterializedTicket, bool, error) {
	ticketsB := tx.tx.Bucket(bucketTickets)
	if ticketsB == nil {
		return core.MaterializedTicket{}, false, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "tickets bucket missing"}
	}
	raw := ticketsB.Get([]byte(ticketID))
	if raw == nil {
		return core.MaterializedTicket{}, false, nil
	}
	mt, err := decodeTicket(raw)
	if err != nil {
		return core.MaterializedTicket{}, false, err
	}
	return mt, true, nil
}

func (tx *boltTx) ListTickets() ([]core.MaterializedTicket, error) {
	ticketsB := tx.tx.Bucket(bucketTickets)
	if ticketsB == nil {
		return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "tickets bucket missing"}
	}
	var mts []core.MaterializedTicket
	cur := ticketsB.Cursor()
	for k, v := cur.First(); k != nil; k, v = cur.Next() {
		mt, err := decodeTicket(v)
		if err != nil {
			return nil, err
		}
		mts = append(mts, mt)
	}
	return mts, nil
}

func (tx *boltTx) UpsertTicket(ticket core.MaterializedTicket) error {
	ticketsB := tx.tx.Bucket(bucketTickets)
	tombB := tx.tx.Bucket(bucketTombstones)
	if ticketsB == nil || tombB == nil {
		return &core.StoreError{Kind: core.StoreErrCorrupted, Message: "ticket buckets missing"}
	}
	raw, err := encodeTicket(ticket)
	if err != nil {
		return err
	}
	idBytes := []byte(ticket.ID)
	if err := ticketsB.Put(idBytes, raw); err != nil {
		return err
	}
	return tombB.Delete(idBytes)
}

func (tx *boltTx) MarkTicketDeleted(ticketID string) error {
	ticketsB := tx.tx.Bucket(bucketTickets)
	tombB := tx.tx.Bucket(bucketTombstones)
	if ticketsB == nil || tombB == nil {
		return &core.StoreError{Kind: core.StoreErrCorrupted, Message: "ticket buckets missing"}
	}
	idBytes := []byte(ticketID)
	if err := ticketsB.Delete(idBytes); err != nil {
		return err
	}
	return tombB.Put(idBytes, []byte{1})
}

func (tx *boltTx) ReplaceAllState(tickets []core.MaterializedTicket, deletedIDs []string, ops []nitpicking.Operation) error {
	for _, name := range [][]byte{bucketOperations, bucketOpByTicket, bucketOpIDs, bucketTickets, bucketTombstones} {
		if err := tx.tx.DeleteBucket(name); err != nil && !errors.Is(err, bolterrors.ErrBucketNotFound) {
			return err
		}
		if _, err := tx.tx.CreateBucket(name); err != nil {
			return err
		}
	}
	if err := tx.AppendOperations(ops); err != nil {
		return err
	}
	for _, mt := range tickets {
		if err := tx.UpsertTicket(mt); err != nil {
			return err
		}
	}
	sortedDeleted := slices.Clone(deletedIDs)
	slices.Sort(sortedDeleted)
	for _, id := range sortedDeleted {
		if err := tx.MarkTicketDeleted(id); err != nil {
			return err
		}
	}
	return nil
}

func (tx *boltTx) GetClaim(ticketID string) (core.ClaimRecord, bool, error) {
	claimsB := tx.tx.Bucket(bucketClaims)
	if claimsB == nil {
		return core.ClaimRecord{}, false, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "claims bucket missing"}
	}
	raw := claimsB.Get([]byte(ticketID))
	if raw == nil {
		return core.ClaimRecord{}, false, nil
	}
	rec, err := decodeClaim(raw)
	if err != nil {
		return core.ClaimRecord{}, false, err
	}
	return rec, true, nil
}

func (tx *boltTx) ListClaims() ([]core.ClaimRecord, error) {
	claimsB := tx.tx.Bucket(bucketClaims)
	if claimsB == nil {
		return nil, &core.StoreError{Kind: core.StoreErrCorrupted, Message: "claims bucket missing"}
	}
	var claims []core.ClaimRecord
	cur := claimsB.Cursor()
	for k, v := cur.First(); k != nil; k, v = cur.Next() {
		rec, err := decodeClaim(v)
		if err != nil {
			return nil, err
		}
		claims = append(claims, rec)
	}
	return claims, nil
}

func (tx *boltTx) PutClaim(claim core.ClaimRecord) error {
	claimsB := tx.tx.Bucket(bucketClaims)
	if claimsB == nil {
		return &core.StoreError{Kind: core.StoreErrCorrupted, Message: "claims bucket missing"}
	}
	raw, err := encodeClaim(claim)
	if err != nil {
		return err
	}
	return claimsB.Put([]byte(claim.TicketID), raw)
}

func (tx *boltTx) DeleteClaim(ticketID string) error {
	claimsB := tx.tx.Bucket(bucketClaims)
	if claimsB == nil {
		return &core.StoreError{Kind: core.StoreErrCorrupted, Message: "claims bucket missing"}
	}
	return claimsB.Delete([]byte(ticketID))
}

func (tx *boltTx) ClearAllClaims() error {
	if err := tx.tx.DeleteBucket(bucketClaims); err != nil && !errors.Is(err, bolterrors.ErrBucketNotFound) {
		return err
	}
	_, err := tx.tx.CreateBucket(bucketClaims)
	return err
}
