package engine

import (
	"sort"
	"strings"
)

// networth.go -- the one definition of "what I'm worth".
//
// Net worth = wallets + assets at market + items on sell orders + ISK held in
// buy-order escrow, summed over every holder (each character, and each player
// corporation unless the user excluded it). Every screen that shows a net worth
// figure should take it from here so they stop disagreeing.
//
// Assets are valued at CCP's average price (the "estimated value" the game
// itself shows), falling back to the adjusted price. Blueprint copies are not
// valued: their type price is the original's and would inflate the total.
// Buy orders count only their escrow; the rest of the order is still in the
// wallet, so counting price*volume would count it twice.

// NetWorthAssetLine is one asset stack as ESI reports it.
type NetWorthAssetLine struct {
	TypeID          int32
	Quantity        int64
	IsSingleton     bool
	IsBlueprintCopy bool
}

// NetWorthOrderLine is one open market order.
type NetWorthOrderLine struct {
	TypeID       int32
	Price        float64
	VolumeRemain int64
	IsBuyOrder   bool
	Escrow       float64
}

// NetWorthHolderInput is everything fetched for one character or corporation.
type NetWorthHolderInput struct {
	Kind      string // "character" or "corporation"
	ID        int64
	Name      string
	Included  bool
	WalletISK float64
	Assets    []NetWorthAssetLine
	Orders    []NetWorthOrderLine
	// Error, when set, means some of this holder's data could not be fetched;
	// the figures cover what was fetched.
	Error string
}

// NetWorthHolder is one holder's valued position.
type NetWorthHolder struct {
	Kind          string  `json:"kind"`
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	Included      bool    `json:"included"`
	WalletISK     float64 `json:"wallet_isk"`
	AssetsISK     float64 `json:"assets_isk"`
	SellOrdersISK float64 `json:"sell_orders_isk"`
	BuyEscrowISK  float64 `json:"buy_escrow_isk"`
	TotalISK      float64 `json:"total_isk"`
	PricedTypes   int     `json:"priced_types"`
	UnpricedTypes int     `json:"unpriced_types"`
	Error         string  `json:"error,omitempty"`
}

// NetWorthBreakdown is where the included ISK sits.
type NetWorthBreakdown struct {
	WalletsISK    float64 `json:"wallets_isk"`
	AssetsISK     float64 `json:"assets_isk"`
	SellOrdersISK float64 `json:"sell_orders_isk"`
	BuyEscrowISK  float64 `json:"buy_escrow_isk"`
}

// NetWorthAsset is one of the largest asset positions, across included holders.
type NetWorthAsset struct {
	TypeID   int32   `json:"type_id"`
	TypeName string  `json:"type_name"`
	Quantity int64   `json:"quantity"`
	ValueISK float64 `json:"value_isk"`
}

// NetWorth is the full answer.
type NetWorth struct {
	TotalISK      float64           `json:"total_isk"`
	Breakdown     NetWorthBreakdown `json:"breakdown"`
	Holders       []NetWorthHolder  `json:"holders"`
	TopAssets     []NetWorthAsset   `json:"top_assets"`
	PricedTypes   int               `json:"priced_types"`
	UnpricedTypes int               `json:"unpriced_types"`
}

// NetWorthPrices returns the price used for a type: average, else adjusted.
func netWorthPrice(typeID int32, average, adjusted map[int32]float64) float64 {
	if p := average[typeID]; p > 0 {
		return p
	}
	return adjusted[typeID]
}

func assetUnits(a NetWorthAssetLine) int64 {
	if a.IsBlueprintCopy || a.Quantity == -2 {
		return 0
	}
	if a.Quantity > 0 {
		return a.Quantity
	}
	if a.IsSingleton || a.Quantity == -1 {
		return 1
	}
	return 0
}

// ComputeNetWorth values every holder and sums the included ones.
// typeNames is optional and only labels TopAssets.
func ComputeNetWorth(inputs []NetWorthHolderInput, average, adjusted map[int32]float64, typeNames map[int32]string, topN int) NetWorth {
	out := NetWorth{Holders: make([]NetWorthHolder, 0, len(inputs))}
	type agg struct {
		qty   int64
		value float64
	}
	top := map[int32]*agg{}
	pricedAll := map[int32]bool{}
	unpricedAll := map[int32]bool{}

	for _, in := range inputs {
		h := NetWorthHolder{
			Kind:      in.Kind,
			ID:        in.ID,
			Name:      in.Name,
			Included:  in.Included,
			WalletISK: in.WalletISK,
			Error:     in.Error,
		}
		priced := map[int32]bool{}
		unpriced := map[int32]bool{}
		for _, a := range in.Assets {
			units := assetUnits(a)
			if units == 0 || a.TypeID <= 0 {
				continue
			}
			price := netWorthPrice(a.TypeID, average, adjusted)
			if price <= 0 {
				unpriced[a.TypeID] = true
				continue
			}
			priced[a.TypeID] = true
			value := price * float64(units)
			h.AssetsISK += value
			if in.Included {
				t := top[a.TypeID]
				if t == nil {
					t = &agg{}
					top[a.TypeID] = t
				}
				t.qty += units
				t.value += value
			}
		}
		for _, o := range in.Orders {
			if o.IsBuyOrder {
				h.BuyEscrowISK += o.Escrow
			} else {
				h.SellOrdersISK += o.Price * float64(o.VolumeRemain)
			}
		}
		h.PricedTypes = len(priced)
		h.UnpricedTypes = len(unpriced)
		h.TotalISK = h.WalletISK + h.AssetsISK + h.SellOrdersISK + h.BuyEscrowISK
		out.Holders = append(out.Holders, h)

		if !in.Included {
			continue
		}
		out.Breakdown.WalletsISK += h.WalletISK
		out.Breakdown.AssetsISK += h.AssetsISK
		out.Breakdown.SellOrdersISK += h.SellOrdersISK
		out.Breakdown.BuyEscrowISK += h.BuyEscrowISK
		out.TotalISK += h.TotalISK
		for id := range priced {
			pricedAll[id] = true
		}
		for id := range unpriced {
			unpricedAll[id] = true
		}
	}
	out.PricedTypes = len(pricedAll)
	out.UnpricedTypes = len(unpricedAll)

	// Characters first, then corporations; largest first within each.
	sort.SliceStable(out.Holders, func(i, j int) bool {
		a, b := out.Holders[i], out.Holders[j]
		if a.Kind != b.Kind {
			return a.Kind == "character"
		}
		if a.TotalISK != b.TotalISK {
			return a.TotalISK > b.TotalISK
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})

	out.TopAssets = make([]NetWorthAsset, 0, len(top))
	for id, t := range top {
		name := typeNames[id]
		if name == "" {
			name = "Type #" + strconvItoa(int(id))
		}
		out.TopAssets = append(out.TopAssets, NetWorthAsset{TypeID: id, TypeName: name, Quantity: t.qty, ValueISK: t.value})
	}
	sort.Slice(out.TopAssets, func(i, j int) bool {
		if out.TopAssets[i].ValueISK != out.TopAssets[j].ValueISK {
			return out.TopAssets[i].ValueISK > out.TopAssets[j].ValueISK
		}
		return out.TopAssets[i].TypeID < out.TopAssets[j].TypeID
	})
	if topN > 0 && len(out.TopAssets) > topN {
		out.TopAssets = out.TopAssets[:topN]
	}
	return out
}
