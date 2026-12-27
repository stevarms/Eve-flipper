package api

import (
	"testing"

	"eve-flipper/internal/config"
	"eve-flipper/internal/esi"
)

func TestStockLevels(t *testing.T) {
	const jita = int64(60003760)
	mine := newPositionAssetIndex("Main", []esi.CharacterAsset{
		{ItemID: 1, TypeID: 34, LocationID: jita, Quantity: 600},
		{ItemID: 2, TypeID: 3465, LocationID: jita, Quantity: 1},
		{ItemID: 3, TypeID: 34, LocationID: 2, Quantity: 100},          // in a can there
		{ItemID: 4, TypeID: 35, LocationID: 60008494, Quantity: 5_000}, // somewhere else
	})
	mine.characterID = 7
	items := []config.StockpileItem{{TypeID: 34, ThresholdQty: 1_000}, {TypeID: 35, ThresholdQty: 50}, {TypeID: 36}}
	levels := stockLevels([]config.Stockpile{
		{ID: 1, Name: "Home", Source: config.StockpileSourceCharacter, SourceCharacterID: 7, StationID: jita, Items: items},
		// This corp's hangars were not read, so it proves nothing.
		{ID: 2, Name: "Corp", Source: config.StockpileSourceCorporation, SourceCorporationID: 98, StationID: jita, Items: items},
	}, []positionAssetIndex{mine})

	if len(levels) != 2 {
		t.Fatalf("levels = %+v, want the two items with a minimum", levels)
	}
	if levels[0].TypeID != 35 || levels[0].Short != 50 {
		t.Errorf("first = %+v, want the item with none at the station", levels[0])
	}
	if levels[1].Current != 700 || levels[1].Short != 300 {
		t.Errorf("second = %+v, want 700 held and 300 short", levels[1])
	}
}
