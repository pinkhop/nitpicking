package core

import (
	"slices"

	"github.com/pinkhop/nitpicking/internal/crdt"
)

// CommentView is the read-model representation of a comment.
type CommentView struct {
	CommentID             string
	Author                string
	Body                  string
	CreatedAtMS           int64
	PossiblyDivergedSlots []string
}

// TicketView is the unified read-model representation of a non-deleted ticket (NP-READINESS-001).
type TicketView struct {
	TicketID           string
	Title              string
	Description        string
	AcceptanceCriteria string
	Priority           crdt.Priority
	State              crdt.State
	Author             string
	Parent             *string
	Labels             map[string]string
	LabelKeysLower     map[string]string
	CreatedAtMS        int64

	Ready               bool
	ReasonsNotReady     []string
	DirectBlockerIDs    []string // Unresolved (open or deferred) direct blockers, sorted.
	InheritedBlockerIDs []string // Unresolved blockers from open ancestors, excluding direct, sorted.

	Claimed     bool
	ClaimAuthor *string
	ClaimedAtMS *int64

	BlockedBy  []string
	Blocks     []string
	RelatedTo  []string
	Comments   []CommentView
	ChildCount int
	Children   []string
}

// ReadModel holds all non-deleted tickets with computed readiness and claim metadata.
type ReadModel struct {
	Tickets         map[string]*TicketView
	OrderedIDs      []string
	DeletedTickets  map[string]bool
	KnownTicketIDs  map[string]bool
	ActiveBlockedBy [][2]string
	ActiveRelated   [][2]string
	Reduced         crdt.ReducedState
}

// BuildReadModel constructs a mutually consistent ReadModel from reduced CRDT state and local claims.
func BuildReadModel(reduced crdt.ReducedState, claims map[string]ClaimRecord) ReadModel {
	childrenMap := ComputeChildrenMap(reduced.Tickets)
	rm := ReadModel{
		Tickets:         make(map[string]*TicketView, len(reduced.Tickets)),
		OrderedIDs:      make([]string, 0, len(reduced.Tickets)),
		DeletedTickets:  reduced.DeletedTickets,
		KnownTicketIDs:  reduced.KnownTicketIDs,
		ActiveBlockedBy: reduced.ActiveBlockedBy,
		ActiveRelated:   reduced.ActiveRelated,
		Reduced:         reduced,
	}

	for tid, mt := range reduced.Tickets {
		kids := childrenMap[tid]
		comments := make([]CommentView, len(mt.Comments))
		for i, c := range mt.Comments {
			divs := slices.Clone(c.PossiblyDivergedSlots)
			if divs == nil {
				divs = []string{}
			}
			comments[i] = CommentView{
				CommentID:             c.CommentID,
				Author:                c.Author,
				Body:                  c.Body,
				CreatedAtMS:           int64(c.CreatedAtMS), // #nosec G115 -- validated <= MaxSafeUint
				PossiblyDivergedSlots: divs,
			}
		}

		tv := &TicketView{
			TicketID:           tid,
			Title:              mt.Title,
			Description:        mt.Description,
			AcceptanceCriteria: mt.AcceptanceCriteria,
			Priority:           mt.Priority,
			State:              mt.State,
			Author:             mt.Author,
			Parent:             mt.Parent,
			Labels:             mt.Labels,
			LabelKeysLower:     mt.LabelKeysLower,
			CreatedAtMS:        int64(mt.CreatedAtMS), // #nosec G115 -- validated <= MaxSafeUint
			BlockedBy:          slices.Clone(mt.BlockedBy),
			Blocks:             slices.Clone(mt.Blocks),
			RelatedTo:          slices.Clone(mt.RelatedTo),
			Comments:           comments,
			ChildCount:         len(kids),
			Children:           kids,
		}
		if tv.BlockedBy == nil {
			tv.BlockedBy = []string{}
		}
		if tv.Blocks == nil {
			tv.Blocks = []string{}
		}
		if tv.RelatedTo == nil {
			tv.RelatedTo = []string{}
		}
		if cl, ok := claims[tid]; ok {
			tv.Claimed = true
			tv.ClaimAuthor = new(cl.ClaimAuthor)
			tv.ClaimedAtMS = new(cl.ClaimedAtMS)
		}
		rm.Tickets[tid] = tv
		rm.OrderedIDs = append(rm.OrderedIDs, tid)
	}
	slices.Sort(rm.OrderedIDs)

	for _, tid := range rm.OrderedIDs {
		evaluateTicketReadiness(rm.Tickets[tid], rm.Tickets, childrenMap)
	}
	return rm
}

func evaluateTicketReadiness(tv *TicketView, all map[string]*TicketView, childrenMap map[string][]string) {
	switch tv.State {
	case crdt.StateDeferred:
		tv.Ready = false
		tv.ReasonsNotReady = []string{"deferred"}
		return
	case crdt.StateClosed:
		tv.Ready = false
		tv.ReasonsNotReady = []string{"closed"}
		return
	case crdt.StateOpen:
	}

	var reasons []string

	// 1. claimed
	if tv.Claimed {
		reasons = append(reasons, "claimed")
	}

	// 2. blocked (direct unresolved open or deferred blockers)
	directSet := make(map[string]bool)
	for _, bID := range tv.BlockedBy {
		if b, ok := all[bID]; ok && (b.State == crdt.StateOpen || b.State == crdt.StateDeferred) {
			directSet[bID] = true
			tv.DirectBlockerIDs = append(tv.DirectBlockerIDs, bID)
		}
	}
	slices.Sort(tv.DirectBlockerIDs)
	if len(tv.DirectBlockerIDs) > 0 {
		reasons = append(reasons, "blocked")
	}

	// 3-7. Upward ancestor walk (stops at nearest non-open, missing, or cyclic ancestor).
	seen := map[string]bool{tv.TicketID: true}
	var ancestorBlocked, ancestorClosed, ancestorDeferred, ancestorMissing, ancestorCycle bool
	inheritedSet := make(map[string]bool)

	cur := tv
	for cur.Parent != nil {
		pid := *cur.Parent
		if seen[pid] {
			ancestorCycle = true
			break
		}
		p, ok := all[pid]
		if !ok {
			ancestorMissing = true
			break
		}
		if p.State == crdt.StateClosed {
			ancestorClosed = true
			break
		}
		if p.State == crdt.StateDeferred {
			ancestorDeferred = true
			break
		}
		seen[pid] = true
		for _, bID := range p.BlockedBy {
			if b, bOK := all[bID]; bOK && (b.State == crdt.StateOpen || b.State == crdt.StateDeferred) {
				ancestorBlocked = true
				if !directSet[bID] && !inheritedSet[bID] {
					inheritedSet[bID] = true
					tv.InheritedBlockerIDs = append(tv.InheritedBlockerIDs, bID)
				}
			}
		}
		cur = p
	}
	slices.Sort(tv.InheritedBlockerIDs)

	if ancestorBlocked {
		reasons = append(reasons, "ancestor_blocked")
	}
	if ancestorClosed {
		reasons = append(reasons, "ancestor_closed")
	}
	if ancestorDeferred {
		reasons = append(reasons, "ancestor_deferred")
	}
	if ancestorMissing {
		reasons = append(reasons, "ancestor_missing")
	}
	if ancestorCycle {
		reasons = append(reasons, "ancestor_cycle")
	}

	// 8-10. Descendants (NP-HIERARCHY-001..002).
	desc := CollectDescendants(tv.TicketID, childrenMap)
	if len(desc) > 0 {
		var hasOpen, hasDeferred bool
		allClosed := true
		for _, dID := range desc {
			d := all[dID]
			switch d.State {
			case crdt.StateOpen:
				hasOpen = true
				allClosed = false
			case crdt.StateDeferred:
				hasDeferred = true
				allClosed = false
			case crdt.StateClosed:
			}
		}
		if hasOpen {
			reasons = append(reasons, "descendants_open")
		}
		if hasDeferred {
			reasons = append(reasons, "descendants_deferred")
		}
		if allClosed {
			reasons = append(reasons, "descendants_closed")
		}
	}

	if len(reasons) == 0 {
		tv.Ready = true
		tv.ReasonsNotReady = []string{}
	} else {
		tv.Ready = false
		tv.ReasonsNotReady = reasons
	}
}
