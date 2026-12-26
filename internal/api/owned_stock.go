package api

import (
	"log"

	"eve-flipper/internal/auth"
	"eve-flipper/internal/db"
	"eve-flipper/internal/engine"
	"eve-flipper/internal/sde"
)

// owned_stock.go — how many units of everything the pilot could use right now.
//
// Not the same as what the hangars hold. Four things sit there and are not
// free: assembled ships and whatever is aboard one, blueprints, units kept back
// by a holding rule, and materials an unstarted batch is already counting on.

// ownedStock is usable units per type, plus units of each type that are already
// on their way to market (listed, or being built by a running batch).
type ownedStock struct {
	Units    map[int32]engine.BuildStock
	Outgoing map[int32]int64
	Warnings []string
}

const sdeBlueprintCategoryID = int32(9)

// loadOwnedStock reads every character's and own corporation's hangars. nearFn
// says whether a system counts as near; a stack whose system is unknown is
// treated as near rather than dropped.
func (s *Server) loadOwnedStock(
	userID string,
	sessions []*auth.Session,
	sdeData *sde.Data,
	nearFn func(systemID int32) bool,
) ownedStock {
	out := ownedStock{Units: map[int32]engine.BuildStock{}, Outgoing: map[int32]int64{}, Warnings: []string{}}

	indexes, complete := s.loadOwnedAssetIndexes(userID, sessions)
	if !complete {
		out.Warnings = append(out.Warnings, "Some characters' assets could not be read, so you may own more than this counts.")
	}
	skipCorps := map[int32]bool{}
	for _, id := range s.netWorthExcluded(userID) {
		skipCorps[int32(id)] = true
	}
	for i := range indexes {
		if indexes[i].corporationID != 0 && skipCorps[indexes[i].corporationID] {
			continue
		}
		addUsableStock(out.Units, &indexes[i], sdeData, func(stationID int64) bool {
			sys, ok := s.marketSystemID(sdeData, stationID)
			return !ok || nearFn == nil || nearFn(sys)
		})
	}

	if s.db != nil {
		for typeID, rule := range s.db.GetHoldingRules(userID) {
			takeStock(out.Units, typeID, rule.ReservedQty)
		}
		claimed, making := s.batchCommitments(userID, sdeData)
		for typeID, qty := range claimed {
			takeStock(out.Units, typeID, qty)
		}
		for typeID, qty := range making {
			out.Outgoing[typeID] += qty
		}
	}

	for _, sess := range sessions {
		token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if err != nil {
			continue
		}
		orders, err := s.esi.GetCharacterOrders(sess.CharacterID, token)
		if err != nil {
			log.Printf("[STOCK] orders: %s: %v", sess.CharacterName, err)
			continue
		}
		for _, o := range orders {
			if !o.IsBuyOrder && o.VolumeRemain > 0 {
				out.Outgoing[o.TypeID] += int64(o.VolumeRemain)
			}
		}
	}
	return out
}

// addUsableStock adds one owner's loose stock to the totals.
func addUsableStock(
	units map[int32]engine.BuildStock,
	idx *positionAssetIndex,
	sdeData *sde.Data,
	near func(stationID int64) bool,
) {
	for _, a := range idx.assets {
		if a.TypeID <= 0 || a.IsBlueprintCopy {
			continue
		}
		qty := a.Quantity
		if qty <= 0 && a.IsSingleton {
			qty = 1
		}
		if qty <= 0 {
			continue
		}
		if sdeData != nil {
			if t := sdeData.Types[a.TypeID]; t != nil && t.CategoryID == sdeBlueprintCategoryID {
				continue
			}
		}
		stationID, _, _, inShip := idx.resolvePlace(a, sdeData)
		if inShip || (a.IsSingleton && isShipType(a.TypeID, sdeData)) {
			continue
		}
		have := units[a.TypeID]
		if near(stationID) {
			have.Near += qty
		} else {
			have.Far += qty
		}
		units[a.TypeID] = have
	}
}

// takeStock removes units that are spoken for, far ones first so the count of
// what is on the doorstep stays usable.
func takeStock(units map[int32]engine.BuildStock, typeID int32, qty int64) {
	have, ok := units[typeID]
	if !ok || qty <= 0 {
		return
	}
	far := min(have.Far, qty)
	have.Far -= far
	have.Near = max(have.Near-(qty-far), 0)
	units[typeID] = have
}

// batchCommitments sums what open batches still need from the hangar, and what
// their unfinished jobs will produce.
func (s *Server) batchCommitments(userID string, sdeData *sde.Data) (claimed, making map[int32]int64) {
	claimed, making = map[int32]int64{}, map[int32]int64{}
	if sdeData == nil {
		return claimed, making
	}
	projects, err := s.db.ListIndustryProjectsForUser(userID, "", 200)
	if err != nil {
		log.Printf("[STOCK] batches: %v", err)
		return claimed, making
	}
	notStarted := []string{db.IndustryJobStatusPlanned, db.IndustryJobStatusQueued}
	running := []string{db.IndustryJobStatusActive, db.IndustryJobStatusPaused}
	for _, p := range projects {
		if p.Status != db.IndustryProjectStatusPlanned && p.Status != db.IndustryProjectStatusActive {
			continue
		}
		snap, err := s.db.GetIndustryProjectSnapshotForUser(userID, p.ID)
		if err != nil {
			log.Printf("[STOCK] batch %d: %v", p.ID, err)
			continue
		}
		todo := computeRecalcRemainingRequirements(snap, sdeData, notStarted)
		for typeID, qty := range todo.requiredByType {
			// A component the batch builds itself is not taken from stock.
			if n := qty - todo.producedByType[typeID]; n > 0 {
				claimed[typeID] += n
			}
		}
		for typeID, qty := range todo.producedByType {
			if n := qty - todo.requiredByType[typeID]; n > 0 {
				making[typeID] += n
			}
		}
		for typeID, qty := range computeRecalcRemainingRequirements(snap, sdeData, running).producedByType {
			making[typeID] += qty
		}
	}
	return claimed, making
}
