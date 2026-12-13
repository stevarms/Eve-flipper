package api

import (
	"sync"
	"testing"

	"eve-flipper/internal/esi"
)

func TestResolveOrderTypeNames(t *testing.T) {
	sde := func(id int32) (string, bool) {
		if id == 34 {
			return "Tritanium", true
		}
		return "", false
	}
	esiCalls := map[int32]int{}
	esiName := func(id int32) string {
		esiCalls[id]++
		if id == 95741 {
			return "Brand New Ship"
		}
		return "" // ESI could not resolve it
	}
	orders := []esi.CharacterOrder{
		{OrderID: 1, TypeID: 34},
		{OrderID: 2, TypeID: 95741},
		// A corp order arrives pre-named by the corp provider's placeholder;
		// it must end up with the same name as the character's order.
		{OrderID: 3, TypeID: 95741, TypeName: "Type #95741"},
		{OrderID: 4, TypeID: 99999},
		{OrderID: 5, TypeID: 99999, TypeName: "Type #99999"},
	}
	resolveOrderTypeNames(orders, sde, esiName)

	want := []string{"Tritanium", "Brand New Ship", "Brand New Ship", "Type #99999", "Type #99999"}
	for i, o := range orders {
		if o.TypeName != want[i] {
			t.Errorf("order %d: name %q, want %q", o.OrderID, o.TypeName, want[i])
		}
	}
	if esiCalls[95741] != 1 || esiCalls[99999] != 1 || esiCalls[34] != 0 {
		t.Errorf("ESI should be asked once per unknown type and never for SDE types: %v", esiCalls)
	}
}

func TestResolveOrderStructureNames(t *testing.T) {
	const (
		jita       = int64(60003760)
		accessible = int64(1044752365771)
		denied     = int64(1035466617946)
		corpOnly   = int64(1022734985679)
	)
	orders := []esi.CharacterOrder{
		{OrderID: 1, LocationID: jita, LocationName: "Jita IV - Moon 4 - Caldari Navy Assembly Plant"},
		{OrderID: 2, LocationID: accessible, LocationName: "Structure 1044752365771"},
		{OrderID: 3, LocationID: denied, LocationName: "Location 1035466617946"},
		{OrderID: 4, LocationID: corpOnly, LocationName: "Structure 1022734985679"},
	}
	owners := map[int64]orderOwner{
		1: {kind: orderOwnerKindCharacter, id: 100, feeCharacterID: 100},
		2: {kind: orderOwnerKindCharacter, id: 200, feeCharacterID: 200},
		3: {kind: orderOwnerKindCharacter, id: 100, feeCharacterID: 100},
		4: {kind: orderOwnerKindCorporation, id: 98000001, feeCharacterID: 200},
	}
	tokens := map[int64]string{100: "tok-a", 200: "tok-b"}

	var mu sync.Mutex
	asked := map[int64]string{}
	lookup := func(id int64, tok string) string {
		mu.Lock()
		asked[id] = tok
		mu.Unlock()
		switch id {
		case accessible:
			return "Botane - IChooseYou Market and Industry"
		case corpOnly:
			return "Corp Keepstar"
		default:
			return "Structure 1035466617946" // what the client returns when denied
		}
	}
	resolveOrderStructureNames(orders, owners, tokens, lookup)

	if _, ok := asked[jita]; ok {
		t.Error("NPC station should not go through structure lookup")
	}
	if asked[accessible] != "tok-b" {
		t.Errorf("structure lookup should use the owning character's token, got %q", asked[accessible])
	}
	if asked[corpOnly] != "tok-b" {
		t.Errorf("corp order should use its issuer's token, got %q", asked[corpOnly])
	}
	want := map[int64]string{
		1: "Jita IV - Moon 4 - Caldari Navy Assembly Plant",
		2: "Botane - IChooseYou Market and Industry",
		3: "Structure 1035466617946",
		4: "Corp Keepstar",
	}
	for _, o := range orders {
		if o.LocationName != want[o.OrderID] {
			t.Errorf("order %d: location %q, want %q", o.OrderID, o.LocationName, want[o.OrderID])
		}
	}
}
