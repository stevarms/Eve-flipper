package api

import (
	"log"
	"sort"

	"eve-flipper/internal/config"
	"eve-flipper/internal/esi"
)

// PositionStockLevel is one stockpile minimum against what is at its station.
type PositionStockLevel struct {
	StockpileID   int64  `json:"stockpile_id"`
	StockpileName string `json:"stockpile_name"`
	TypeID        int32  `json:"type_id"`
	TypeName      string `json:"type_name"`
	Minimum       int64  `json:"minimum"`
	Current       int64  `json:"current"`
	Short         int64  `json:"short"`
}

// positionStockLevels measures the user's stockpiles against hangars already
// read for the page, so showing them costs no extra ESI calls.
func (s *Server) positionStockLevels(userID string, indexes []positionAssetIndex) []PositionStockLevel {
	if s.db == nil || len(indexes) == 0 {
		return nil
	}
	list, err := s.db.ListStockpilesForUser(userID)
	if err != nil {
		log.Printf("[POSITIONS] stockpiles: %v", err)
		return nil
	}
	full := make([]config.Stockpile, 0, len(list))
	for _, head := range list {
		if sp, err := s.db.GetStockpileForUser(userID, head.ID); err == nil && sp != nil {
			full = append(full, *sp)
		}
	}
	return stockLevels(full, indexes)
}

// stockLevels counts the same way the Stockpiles page does (rollUpAtStation).
// A stockpile whose owner's hangars were not read is left out: reporting it all
// as missing would be a false alarm. Shortest first, relative to the minimum.
func stockLevels(stockpiles []config.Stockpile, indexes []positionAssetIndex) []PositionStockLevel {
	var out []PositionStockLevel
	for _, sp := range stockpiles {
		assets, ok := stockpileOwnerAssets(sp, indexes)
		if !ok {
			continue
		}
		have := rollUpAtStation(stockpileAssetsFromCharacter(assets), sp.StationID)
		for _, item := range sp.Items {
			if item.ThresholdQty <= 0 {
				continue
			}
			out = append(out, PositionStockLevel{
				StockpileID: sp.ID, StockpileName: sp.Name,
				TypeID: item.TypeID, TypeName: item.TypeName,
				Minimum: item.ThresholdQty, Current: have[item.TypeID],
				Short: max(0, item.ThresholdQty-have[item.TypeID]),
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return float64(out[i].Short)/float64(out[i].Minimum) > float64(out[j].Short)/float64(out[j].Minimum)
	})
	return out
}

func stockpileOwnerAssets(sp config.Stockpile, indexes []positionAssetIndex) ([]esi.CharacterAsset, bool) {
	for _, idx := range indexes {
		switch sp.Source {
		case config.StockpileSourceCharacter:
			if sp.SourceCharacterID > 0 && idx.characterID == sp.SourceCharacterID {
				return idx.assets, true
			}
		case config.StockpileSourceCorporation:
			if sp.SourceCorporationID > 0 && int64(idx.corporationID) == sp.SourceCorporationID {
				return idx.assets, true
			}
		}
	}
	return nil, false
}
