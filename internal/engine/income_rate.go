package engine

import (
	"math"
	"sort"
	"time"

	"eve-flipper/internal/esi"
)

// income_rate.go -- ISK per hour for a play session.
//
// The wallet journal only sees ISK that moved: bounties, ESS payouts, mission
// rewards, sales. Loot and salvage land in the cargo hold and never touch the
// wallet until they are sold, so a journal-only rate badly undercounts PvE that
// pays in drops. A session therefore records a baseline (wallet balance plus
// item counts) when it starts, and the rate is the change in both since then:
// wallet delta plus the market value of items gained, minus items used up
// (ammo, drones, a lost ship). Selling loot during the session nets out: the
// items leave, the ISK arrives.
//
// Without a baseline the rate falls back to the journal over a time window.

// IncomeBaseline is the state recorded when a session starts.
type IncomeBaseline struct {
	StartedAt time.Time
	WalletISK float64
	// Items maps type ID to quantity, summed over every character in scope.
	Items map[int32]int64
}

// IncomeRateInput carries everything ComputeIncomeRate needs; it does no I/O.
type IncomeRateInput struct {
	// Baseline is nil for a journal-only window ending at Now.
	Baseline *IncomeBaseline
	// WindowStart starts the journal window when Baseline is nil.
	WindowStart time.Time
	Now         time.Time
	// ElapsedEnd, when set, ends the timed part of the session earlier than
	// Now: the moment the characters logged off. Balances and items are still
	// read as of Now, so payouts and asset updates that land after logout count.
	ElapsedEnd time.Time

	CurrentWalletISK float64
	HasCurrentWallet bool
	CurrentItems     map[int32]int64
	HasCurrentItems  bool

	Journal         []esi.WalletJournalEntry
	OwnCharacterIDs []int64

	// Prices is ISK per unit by type ID. Types missing here count as unpriced.
	Prices    map[int32]float64
	TypeNames map[int32]string
	// ItemLimit caps the item list; 0 means 100.
	ItemLimit int
}

// IncomeRate is the result shown in the ISK/h tab.
type IncomeRate struct {
	// Mode is "session" when measured against a baseline, "journal" otherwise.
	Mode         string  `json:"mode"`
	StartedAt    string  `json:"started_at"`
	AsOf         string  `json:"as_of"`
	ElapsedHours float64 `json:"elapsed_hours"`

	// WalletDelta is the balance change (session) or journal sum (journal mode),
	// excluding transfers between the characters in scope.
	WalletDelta   float64 `json:"wallet_delta"`
	JournalIncome float64 `json:"journal_income"`
	JournalSpend  float64 `json:"journal_spend"`
	// Categories breaks the journal down by ref_type, largest first.
	Categories []IncomeCategory `json:"categories"`

	ItemsGained float64 `json:"items_gained"`
	ItemsLost   float64 `json:"items_lost"`
	ItemsNet    float64 `json:"items_net"`
	// Items lists changed item stacks, largest absolute value first.
	Items          []IncomeItemDelta `json:"items"`
	ItemsTruncated int               `json:"items_truncated,omitempty"`
	UnpricedTypes  int               `json:"unpriced_types"`

	NetISK     float64 `json:"net_isk"`
	ISKPerHour float64 `json:"isk_per_hour"`
}

// IncomeCategory is the journal total for one ref_type.
type IncomeCategory struct {
	RefType string  `json:"ref_type"`
	Amount  float64 `json:"amount"`
	Count   int     `json:"count"`
}

// IncomeItemDelta is the change in one item type since the baseline.
type IncomeItemDelta struct {
	TypeID    int32   `json:"type_id"`
	TypeName  string  `json:"type_name"`
	Delta     int64   `json:"delta"`
	UnitPrice float64 `json:"unit_price"`
	Value     float64 `json:"value"`
	Priced    bool    `json:"priced"`
}

// minIncomeElapsedHours keeps the per-hour figure from exploding in the first
// seconds of a session.
const minIncomeElapsedHours = 1.0 / 60

// ComputeIncomeRate measures income since the baseline, or over the journal
// window when there is none.
func ComputeIncomeRate(in IncomeRateInput) IncomeRate {
	now := in.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	start := in.WindowStart
	out := IncomeRate{Mode: "journal", Categories: []IncomeCategory{}, Items: []IncomeItemDelta{}}
	if in.Baseline != nil {
		out.Mode = "session"
		start = in.Baseline.StartedAt
	}
	out.StartedAt = start.UTC().Format(time.RFC3339)
	out.AsOf = now.UTC().Format(time.RFC3339)
	elapsedEnd := now
	if !in.ElapsedEnd.IsZero() && in.ElapsedEnd.Before(now) {
		elapsedEnd = in.ElapsedEnd
	}
	out.ElapsedHours = math.Max(elapsedEnd.Sub(start).Hours(), 0)

	own := make(map[int64]bool, len(in.OwnCharacterIDs))
	for _, id := range in.OwnCharacterIDs {
		own[id] = true
	}
	byRef := map[string]*IncomeCategory{}
	seen := map[int64]bool{}
	for _, e := range in.Journal {
		if seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		t, err := time.Parse(time.RFC3339, e.Date)
		if err != nil || t.Before(start) || t.After(now) {
			continue
		}
		// A transfer between two characters in scope is neither income nor spend.
		if own[e.FirstPartyID] && own[e.SecondPartyID] {
			continue
		}
		c := byRef[e.RefType]
		if c == nil {
			c = &IncomeCategory{RefType: e.RefType}
			byRef[e.RefType] = c
		}
		c.Amount += e.Amount
		c.Count++
		if e.Amount >= 0 {
			out.JournalIncome += e.Amount
		} else {
			out.JournalSpend += e.Amount
		}
	}
	for _, c := range byRef {
		out.Categories = append(out.Categories, *c)
	}
	sort.Slice(out.Categories, func(i, j int) bool {
		ai, aj := math.Abs(out.Categories[i].Amount), math.Abs(out.Categories[j].Amount)
		if ai != aj {
			return ai > aj
		}
		return out.Categories[i].RefType < out.Categories[j].RefType
	})

	if in.Baseline != nil && in.HasCurrentWallet {
		out.WalletDelta = in.CurrentWalletISK - in.Baseline.WalletISK
	} else {
		out.WalletDelta = out.JournalIncome + out.JournalSpend
	}

	if in.Baseline != nil && in.HasCurrentItems {
		types := map[int32]bool{}
		for id := range in.Baseline.Items {
			types[id] = true
		}
		for id := range in.CurrentItems {
			types[id] = true
		}
		for id := range types {
			delta := in.CurrentItems[id] - in.Baseline.Items[id]
			if delta == 0 {
				continue
			}
			price, priced := in.Prices[id]
			priced = priced && price > 0
			d := IncomeItemDelta{TypeID: id, TypeName: in.TypeNames[id], Delta: delta, Priced: priced}
			if priced {
				d.UnitPrice = price
				d.Value = float64(delta) * price
				if d.Value > 0 {
					out.ItemsGained += d.Value
				} else {
					out.ItemsLost += d.Value
				}
			} else {
				out.UnpricedTypes++
			}
			out.Items = append(out.Items, d)
		}
		sort.Slice(out.Items, func(i, j int) bool {
			vi, vj := math.Abs(out.Items[i].Value), math.Abs(out.Items[j].Value)
			if vi != vj {
				return vi > vj
			}
			return out.Items[i].TypeID < out.Items[j].TypeID
		})
		limit := in.ItemLimit
		if limit <= 0 {
			limit = 100
		}
		if len(out.Items) > limit {
			out.ItemsTruncated = len(out.Items) - limit
			out.Items = out.Items[:limit]
		}
		out.ItemsNet = out.ItemsGained + out.ItemsLost
	}

	out.NetISK = out.WalletDelta + out.ItemsNet
	if out.ElapsedHours > 0 {
		out.ISKPerHour = out.NetISK / math.Max(out.ElapsedHours, minIncomeElapsedHours)
	}
	return out
}
