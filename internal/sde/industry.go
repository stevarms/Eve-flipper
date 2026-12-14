package sde

import (
	"encoding/json"
	"fmt"
	"math"
	"sync"

	"eve-flipper/internal/logger"
)

// Blueprint represents a manufacturing blueprint from the SDE.
type Blueprint struct {
	BlueprintTypeID int32                    // The blueprint item type ID
	ProductTypeID   int32                    // What this blueprint produces
	ProductQuantity int32                    // How many items are produced per run
	Materials       []BlueprintMaterial      // Required materials for manufacturing
	Time            int32                    // Manufacturing time in seconds (base)
	Activities      map[string]*ActivityData // All activities (manufacturing, copying, invention, etc.)
	// MaxProductionLimit is the SDE's top-level `maxProductionLimit` — the
	// max runs any single BPC of this blueprint can hold when copied. The
	// copy-step analyzer uses it to size a copy job (copies_needed =
	// ceil(runs_needed / MaxProductionLimit)). The `activities.copying`
	// section carries only time; runs-per-copy lives here.
	MaxProductionLimit int32
}

// BlueprintMaterial represents a single material requirement.
type BlueprintMaterial struct {
	TypeID   int32 // Material type ID
	Quantity int32 // Base quantity required (before ME)
}

// ActivityData holds data for a specific blueprint activity.
type ActivityData struct {
	Time      int32               // Base time in seconds
	Materials []BlueprintMaterial // Materials for this activity
	Products  []BlueprintProduct  // Products of this activity
	Skills    []BlueprintSkill    // Required skills
}

// BlueprintProduct represents what an activity produces.
type BlueprintProduct struct {
	TypeID      int32
	Quantity    int32
	Probability float64 // For invention, etc.
}

// BlueprintSkill represents a required skill.
type BlueprintSkill struct {
	TypeID int32
	Level  int32
}

// ReprocessingMaterial represents ore -> mineral conversion.
type ReprocessingMaterial struct {
	TypeID int32 // Source type (ore)
	Yields []MaterialYield
}

// PlanetSchematic represents a PI factory schematic from the SDE.
type PlanetSchematic struct {
	ID         int32
	Name       string
	CycleTime  int32
	PinTypeIDs []int32
	Inputs     []PlanetSchematicMaterial
	Outputs    []PlanetSchematicMaterial
}

// PlanetSchematicMaterial is one input or output row in a PI schematic.
type PlanetSchematicMaterial struct {
	TypeID   int32
	Quantity int64
}

// MaterialYield represents a single material output from reprocessing.
type MaterialYield struct {
	TypeID   int32 // Output material type
	Quantity int32 // Base quantity (100% yield)
}

// IndustryData holds all industry-related SDE data.
type IndustryData struct {
	Blueprints         map[int32]*Blueprint            // blueprintTypeID -> Blueprint
	ProductToBlueprint map[int32]int32                 // productTypeID -> blueprintTypeID
	Reprocessing       map[int32]*ReprocessingMaterial // oreTypeID -> yields
	PlanetSchematics   map[int32]*PlanetSchematic      // schematicID -> PI schematic
	BaseCategories     map[int32]bool                  // categoryIDs that are "base" materials (minerals, PI, etc.)
	// InventionProducts is the set of blueprint typeIDs that appear as
	// products of some blueprint's `invention` activity — i.e. T2 BPCs. Used
	// by the Analyze tab to detect "this is a T2 blueprint" and default
	// ME/TE to 2/4 instead of the T1 BPO-researched 10/20.
	InventionProducts map[int32]bool
	// InventionOutputRunsByBPC maps a T2/T3 BPC typeID to the base runs of
	// one successful invention (before decryptor bonuses). Comes from the
	// source blueprint's invention activity product quantity. T2 modules
	// = 10, T2 ammo = 100, T2/T3 ships = 1. Lets the Analyze tab auto-size
	// the "runs" input to one full BPC's worth of manufacturing so the
	// invention amortization isn't crushed by a single-run default.
	InventionOutputRunsByBPC map[int32]int32

	inventionSourceOnce sync.Once
	inventionSource     map[int32]inventionSourceEntry
}

type inventionSourceEntry struct {
	blueprintID int32
	product     BlueprintProduct
}

// InventionSourceFor returns the blueprint whose invention activity produces
// bpcTypeID, and that product. The index is built once, on first use, so
// every analysis does a map lookup instead of a scan of every blueprint.
//
// Where several blueprints invent the same thing (T3 relics: intact,
// malfunctioning, wrecked), the one with the best invention chance wins and
// the lowest blueprint ID breaks a tie, so the choice no longer depends on
// map iteration order.
func (ind *IndustryData) InventionSourceFor(bpcTypeID int32) (*Blueprint, BlueprintProduct, bool) {
	if ind == nil {
		return nil, BlueprintProduct{}, false
	}
	ind.inventionSourceOnce.Do(func() {
		idx := make(map[int32]inventionSourceEntry)
		for id, bp := range ind.Blueprints {
			if bp == nil {
				continue
			}
			act := bp.Activities["invention"]
			if act == nil {
				continue
			}
			for _, product := range act.Products {
				if product.TypeID == 0 {
					continue
				}
				cur, seen := idx[product.TypeID]
				if !seen || product.Probability > cur.product.Probability ||
					(product.Probability == cur.product.Probability && id < cur.blueprintID) {
					idx[product.TypeID] = inventionSourceEntry{blueprintID: id, product: product}
				}
			}
		}
		ind.inventionSource = idx
	})
	e, ok := ind.inventionSource[bpcTypeID]
	if !ok {
		return nil, BlueprintProduct{}, false
	}
	return ind.Blueprints[e.blueprintID], e.product, true
}

// NewIndustryData creates a new IndustryData instance.
func NewIndustryData() *IndustryData {
	return &IndustryData{
		Blueprints:               make(map[int32]*Blueprint),
		ProductToBlueprint:       make(map[int32]int32),
		Reprocessing:             make(map[int32]*ReprocessingMaterial),
		PlanetSchematics:         make(map[int32]*PlanetSchematic),
		BaseCategories:           make(map[int32]bool),
		InventionProducts:        make(map[int32]bool),
		InventionOutputRunsByBPC: make(map[int32]int32),
	}
}

// MetaGroup constants — SDE metaGroupIDs. See data/sde/metaGroups.jsonl.
const (
	MetaGroupT1        int32 = 1
	MetaGroupT2        int32 = 2
	MetaGroupStoryline int32 = 3
	MetaGroupFaction   int32 = 4
	MetaGroupOfficer   int32 = 5
	MetaGroupDeadspace int32 = 6
	MetaGroupT3        int32 = 14
	MetaGroupAbyssal   int32 = 15
)

// InventionProductMetaGroup returns the metaGroupID of the eventual
// manufacturable item produced by a T2/T3 BPC. Given a BPC typeID
// (the invention output), it looks up that BPC's manufacturing product
// and returns Types[product].MetaGroupID. Returns 0 when unclassifiable.
// Used by the scanner to split T2 vs T3 invention outputs.
func (d *Data) InventionProductMetaGroup(bpcTypeID int32) int32 {
	if d == nil || d.Industry == nil {
		return 0
	}
	bp, ok := d.Industry.Blueprints[bpcTypeID]
	if !ok || bp == nil {
		return 0
	}
	mfg, ok := bp.Activities["manufacturing"]
	if !ok || mfg == nil || len(mfg.Products) == 0 {
		return 0
	}
	prodID := mfg.Products[0].TypeID
	if pt, ok := d.Types[prodID]; ok && pt != nil {
		return pt.MetaGroupID
	}
	return 0
}

// BlueprintName returns a human-readable name for a blueprint typeID.
// Prefers the Types entry (populated for market-published blueprints); falls
// back to "<mfg product name> Blueprint" for blueprints without a market
// group entry (invented T2 BPCs, some T1 BPs). Final fallback is "Type N".
//
// Used wherever a blueprint typeID needs to display (activity plans, plan
// patch tasks, scanner rows) so users see "Vagabond Blueprint" instead of
// "Type 41370".
func (d *Data) BlueprintName(bpTypeID int32) string {
	if d != nil {
		if t, ok := d.Types[bpTypeID]; ok && t != nil {
			name := t.Name
			if name != "" {
				return name
			}
		}
		if d.Industry != nil {
			if bp, ok := d.Industry.Blueprints[bpTypeID]; ok && bp != nil {
				if mfg, ok := bp.Activities["manufacturing"]; ok && mfg != nil && len(mfg.Products) > 0 {
					prodID := mfg.Products[0].TypeID
					if pt, ok := d.Types[prodID]; ok && pt != nil && pt.Name != "" {
						return pt.Name + " Blueprint"
					}
				}
			}
		}
	}
	return fmt.Sprintf("Type %d", bpTypeID)
}

// LoadIndustry loads industry-related data from the SDE.
func (d *Data) LoadIndustry(extractDir string) (*IndustryData, error) {
	ind := NewIndustryData()

	if err := ind.loadBlueprints(extractDir); err != nil {
		return nil, fmt.Errorf("load blueprints: %w", err)
	}

	if err := ind.loadReprocessing(extractDir); err != nil {
		return nil, fmt.Errorf("load reprocessing: %w", err)
	}

	if err := ind.loadPlanetSchematics(extractDir); err != nil {
		return nil, fmt.Errorf("load planet schematics: %w", err)
	}

	return ind, nil
}

// loadBlueprints loads blueprint data from SDE
// Tries multiple file names as SDE format varies
func (ind *IndustryData) loadBlueprints(dir string) error {
	// Try different possible file names
	fileNames := []string{"industryBlueprints", "blueprints", "industryActivityMaterials"}

	for _, name := range fileNames {
		count := 0
		found, err := readOptionalJSONL(dir, name, func(raw json.RawMessage) error {
			count++
			return ind.parseBlueprintLine(raw)
		})
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		if count > 0 {
			logger.Info("SDE", fmt.Sprintf("Loaded %d blueprints from %s.jsonl", count, name))
			return nil
		}
	}

	logger.Warn("SDE", "No blueprint files found")
	return nil
}

// parseBlueprintLine parses a single blueprint JSON line
func (ind *IndustryData) parseBlueprintLine(raw json.RawMessage) error {
	// SDE structure:
	// {
	//   "_key": blueprintTypeID,
	//   "activities": {
	//     "manufacturing": {
	//       "time": 3600,
	//       "materials": [{"typeID": 34, "quantity": 1000}, ...],
	//       "products": [{"typeID": 645, "quantity": 1}]
	//     },
	//     "copying": {...},
	//     ...
	//   }
	// }
	var bp struct {
		Key                int32 `json:"_key"`
		MaxProductionLimit int32 `json:"maxProductionLimit"`
		Activities         struct {
			Manufacturing *struct {
				Time      int32 `json:"time"`
				Materials []struct {
					TypeID   int32 `json:"typeID"`
					Quantity int32 `json:"quantity"`
				} `json:"materials"`
				Products []struct {
					TypeID   int32 `json:"typeID"`
					Quantity int32 `json:"quantity"`
				} `json:"products"`
				Skills []struct {
					TypeID int32 `json:"typeID"`
					Level  int32 `json:"level"`
				} `json:"skills"`
			} `json:"manufacturing"`
			Invention *struct {
				Time      int32 `json:"time"`
				Materials []struct {
					TypeID   int32 `json:"typeID"`
					Quantity int32 `json:"quantity"`
				} `json:"materials"`
				Products []struct {
					TypeID      int32   `json:"typeID"`
					Quantity    int32   `json:"quantity"`
					Probability float64 `json:"probability"`
				} `json:"products"`
			} `json:"invention"`
			Reaction *struct {
				Time      int32 `json:"time"`
				Materials []struct {
					TypeID   int32 `json:"typeID"`
					Quantity int32 `json:"quantity"`
				} `json:"materials"`
				Products []struct {
					TypeID   int32 `json:"typeID"`
					Quantity int32 `json:"quantity"`
				} `json:"products"`
			} `json:"reaction"`
			// Copying + research (ME + TE) activities. Feed the analyzer's
			// copy-step / research-step emit path — see IndustryAnalyzer.
			// Copying products carry `quantity` = max runs per output BPC
			// (EVE's SDE convention). Copy materials are almost always empty
			// but the field is preserved for completeness.
			Copying *struct {
				Time      int32 `json:"time"`
				Materials []struct {
					TypeID   int32 `json:"typeID"`
					Quantity int32 `json:"quantity"`
				} `json:"materials"`
				Products []struct {
					TypeID   int32 `json:"typeID"`
					Quantity int32 `json:"quantity"`
				} `json:"products"`
			} `json:"copying"`
			ResearchMaterial *struct {
				Time int32 `json:"time"`
			} `json:"research_material"`
			ResearchTime *struct {
				Time int32 `json:"time"`
			} `json:"research_time"`
		} `json:"activities"`
	}

	if err := json.Unmarshal(raw, &bp); err != nil {
		return err
	}

	blueprint := &Blueprint{
		BlueprintTypeID:    bp.Key,
		MaxProductionLimit: bp.MaxProductionLimit,
		Activities:         make(map[string]*ActivityData),
	}

	// Process manufacturing activity (main focus)
	if mfg := bp.Activities.Manufacturing; mfg != nil {
		blueprint.Time = mfg.Time

		for _, m := range mfg.Materials {
			blueprint.Materials = append(blueprint.Materials, BlueprintMaterial{
				TypeID:   m.TypeID,
				Quantity: m.Quantity,
			})
		}

		if len(mfg.Products) > 0 {
			blueprint.ProductTypeID = mfg.Products[0].TypeID
			blueprint.ProductQuantity = mfg.Products[0].Quantity
			if blueprint.ProductQuantity == 0 {
				blueprint.ProductQuantity = 1
			}
		}

		// Store full activity data
		actData := &ActivityData{
			Time: mfg.Time,
		}
		for _, m := range mfg.Materials {
			actData.Materials = append(actData.Materials, BlueprintMaterial{
				TypeID: m.TypeID, Quantity: m.Quantity,
			})
		}
		for _, p := range mfg.Products {
			actData.Products = append(actData.Products, BlueprintProduct{
				TypeID: p.TypeID, Quantity: p.Quantity,
			})
		}
		for _, s := range mfg.Skills {
			actData.Skills = append(actData.Skills, BlueprintSkill{
				TypeID: s.TypeID, Level: s.Level,
			})
		}
		blueprint.Activities["manufacturing"] = actData
	}

	// Process reaction activity (for moon goo, etc.)
	if rxn := bp.Activities.Reaction; rxn != nil {
		actData := &ActivityData{
			Time: rxn.Time,
		}
		for _, m := range rxn.Materials {
			actData.Materials = append(actData.Materials, BlueprintMaterial{
				TypeID: m.TypeID, Quantity: m.Quantity,
			})
		}
		for _, p := range rxn.Products {
			actData.Products = append(actData.Products, BlueprintProduct{
				TypeID: p.TypeID, Quantity: p.Quantity,
			})
		}
		blueprint.Activities["reaction"] = actData

		// If no manufacturing product, use reaction product
		if blueprint.ProductTypeID == 0 && len(rxn.Products) > 0 {
			blueprint.ProductTypeID = rxn.Products[0].TypeID
			blueprint.ProductQuantity = rxn.Products[0].Quantity
		}
	}

	// Process invention activity. Invention products are usually blueprint copies,
	// so they are kept in Activities but are not mapped as normal build products.
	if inv := bp.Activities.Invention; inv != nil {
		actData := &ActivityData{
			Time: inv.Time,
		}
		for _, m := range inv.Materials {
			actData.Materials = append(actData.Materials, BlueprintMaterial{
				TypeID: m.TypeID, Quantity: m.Quantity,
			})
		}
		for _, p := range inv.Products {
			actData.Products = append(actData.Products, BlueprintProduct{
				TypeID: p.TypeID, Quantity: p.Quantity, Probability: p.Probability,
			})
		}
		blueprint.Activities["invention"] = actData
	}

	// Copy activity. Produces BPCs of the same typeID as the input BPO;
	// the SDE `products[].quantity` here is the max-runs-per-BPC that a
	// single copy job will stamp onto each output copy.
	if cpy := bp.Activities.Copying; cpy != nil {
		actData := &ActivityData{Time: cpy.Time}
		for _, m := range cpy.Materials {
			actData.Materials = append(actData.Materials, BlueprintMaterial{
				TypeID: m.TypeID, Quantity: m.Quantity,
			})
		}
		for _, p := range cpy.Products {
			actData.Products = append(actData.Products, BlueprintProduct{
				TypeID: p.TypeID, Quantity: p.Quantity,
			})
		}
		blueprint.Activities["copying"] = actData
	}

	// ME / TE research activities. SDE ships only a base time per BP; the
	// per-level multiplier (EVE canonical) is computed by the analyzer.
	if rm := bp.Activities.ResearchMaterial; rm != nil {
		blueprint.Activities["research_material"] = &ActivityData{Time: rm.Time}
	}
	if rt := bp.Activities.ResearchTime; rt != nil {
		blueprint.Activities["research_time"] = &ActivityData{Time: rt.Time}
	}

	// Store any blueprint that has at least one activity. Historically the
	// gate here was `ProductTypeID != 0`, which silently dropped
	// invention-only relic BPs (Hull Sections, Ancient Relics — the sources
	// for T3 destroyer / strategic cruiser / subsystem invention). Those
	// have no manufacturing activity so ProductTypeID stays 0. Callers that
	// look up ProductTypeID handle the zero value gracefully; ProductToBlueprint
	// remains gated on manufacturing so lookups by mfg-product typeID are
	// unaffected.
	if len(blueprint.Activities) > 0 {
		ind.Blueprints[bp.Key] = blueprint
		if mfg := blueprint.Activities["manufacturing"]; mfg != nil {
			for _, product := range mfg.Products {
				if product.TypeID != 0 {
					ind.ProductToBlueprint[product.TypeID] = bp.Key
				}
			}
		}
		if rxn := blueprint.Activities["reaction"]; rxn != nil {
			for _, product := range rxn.Products {
				if product.TypeID != 0 {
					ind.ProductToBlueprint[product.TypeID] = bp.Key
				}
			}
		}
		// The products of an `invention` activity are T2 blueprint copies.
		// Recording their typeIDs lets the Analyze tab default ME/TE to 2/4
		// when the user picks a T2 BPC (or a T2 module whose BP was invented).
		if inv := blueprint.Activities["invention"]; inv != nil {
			for _, product := range inv.Products {
				if product.TypeID != 0 {
					ind.InventionProducts[product.TypeID] = true
					if product.Quantity > 0 {
						ind.InventionOutputRunsByBPC[product.TypeID] = product.Quantity
					}
				}
			}
		}
	}

	return nil
}

// loadReprocessing loads reprocessing/refining data from typeMaterials.jsonl
func (ind *IndustryData) loadReprocessing(dir string) error {
	return readJSONL(dir, "typeMaterials", func(raw json.RawMessage) error {
		// SDE structure:
		// {
		//   "_key": typeID (ore),
		//   "materials": [{"typeID": 34, "quantity": 1000}, ...]
		// }
		var tm struct {
			Key       int32 `json:"_key"`
			Materials []struct {
				TypeID   int32 `json:"typeID"`
				Quantity int32 `json:"quantity"`
			} `json:"materials"`
		}

		if err := json.Unmarshal(raw, &tm); err != nil {
			return err
		}

		if len(tm.Materials) == 0 {
			return nil
		}

		rm := &ReprocessingMaterial{
			TypeID: tm.Key,
		}
		for _, m := range tm.Materials {
			rm.Yields = append(rm.Yields, MaterialYield{
				TypeID:   m.TypeID,
				Quantity: m.Quantity,
			})
		}
		ind.Reprocessing[tm.Key] = rm

		return nil
	})
}

func (ind *IndustryData) loadPlanetSchematics(dir string) error {
	count := 0
	err := readJSONL(dir, "planetSchematics", func(raw json.RawMessage) error {
		var row struct {
			Key       int32             `json:"_key"`
			CycleTime int32             `json:"cycleTime"`
			Name      map[string]string `json:"name"`
			Pins      []int32           `json:"pins"`
			Types     []struct {
				Key      int32 `json:"_key"`
				IsInput  bool  `json:"isInput"`
				Quantity int64 `json:"quantity"`
			} `json:"types"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return err
		}
		if row.Key <= 0 || row.CycleTime <= 0 {
			return nil
		}
		schematic := &PlanetSchematic{
			ID:         row.Key,
			Name:       row.Name["en"],
			CycleTime:  row.CycleTime,
			PinTypeIDs: append([]int32(nil), row.Pins...),
		}
		for _, material := range row.Types {
			if material.Key <= 0 || material.Quantity <= 0 {
				continue
			}
			entry := PlanetSchematicMaterial{
				TypeID:   material.Key,
				Quantity: material.Quantity,
			}
			if material.IsInput {
				schematic.Inputs = append(schematic.Inputs, entry)
			} else {
				schematic.Outputs = append(schematic.Outputs, entry)
			}
		}
		if len(schematic.Inputs) == 0 && len(schematic.Outputs) == 0 {
			return nil
		}
		ind.PlanetSchematics[row.Key] = schematic
		count++
		return nil
	})
	if err != nil {
		return err
	}
	if count > 0 {
		logger.Info("SDE", fmt.Sprintf("Loaded %d PI schematics", count))
	}
	return nil
}

// GetBlueprintForProduct returns the blueprint that produces the given type.
func (ind *IndustryData) GetBlueprintForProduct(typeID int32) (*Blueprint, bool) {
	bpID, ok := ind.ProductToBlueprint[typeID]
	if !ok {
		return nil, false
	}
	bp, ok := ind.Blueprints[bpID]
	return bp, ok
}

// CalculateMaterialsWithME calculates required materials with Material Efficiency applied.
// ME ranges from 0-10 (each level reduces materials by 1%).
func (bp *Blueprint) CalculateMaterialsWithME(runs int32, me int32) []BlueprintMaterial {
	return bp.CalculateMaterialsWithMEAndStructure(runs, me, 0)
}

// CalculateMaterialsWithMEAndStructure calculates required materials with both ME and
// structure bonus applied in a single step (before ceiling) to avoid rounding errors.
// EVE formula: max(runs, ceil(base * runs * (1 - ME/100) * (1 - structureBonus/100)))
func (bp *Blueprint) CalculateMaterialsWithMEAndStructure(runs int32, me int32, structureBonus float64) []BlueprintMaterial {
	if me < 0 {
		me = 0
	}
	if me > 10 {
		me = 10
	}
	if structureBonus < 0 {
		structureBonus = 0
	}

	meMultiplier := 1.0 - float64(me)/100.0
	structureMultiplier := 1.0 - structureBonus/100.0

	result := make([]BlueprintMaterial, len(bp.Materials))

	for i, mat := range bp.Materials {
		// Combined formula: max(runs, ceil(base * runs * (1 - ME/100) * (1 - structureBonus/100)))
		baseQty := float64(mat.Quantity) * float64(runs) * meMultiplier * structureMultiplier
		finalQty := int32(math.Ceil(baseQty))
		if finalQty < runs {
			finalQty = runs
		}
		result[i] = BlueprintMaterial{
			TypeID:   mat.TypeID,
			Quantity: finalQty,
		}
	}

	return result
}

// CalculateTimeWithTE calculates manufacturing time with Time Efficiency applied.
// TE ranges from 0-20 (each level reduces time by 1%).
func (bp *Blueprint) CalculateTimeWithTE(runs int32, te int32) int32 {
	if te < 0 {
		te = 0
	}
	if te > 20 {
		te = 20
	}

	teMultiplier := 1.0 - float64(te)/100.0
	return int32(float64(bp.Time) * float64(runs) * teMultiplier)
}

// IsBaseMaterial returns true if the type is a "base" material that cannot be further broken down
// (minerals, PI materials, moon materials, etc.)
func (ind *IndustryData) IsBaseMaterial(typeID int32) bool {
	// Check if there's no blueprint to make this item
	_, hasBlueprint := ind.ProductToBlueprint[typeID]
	return !hasBlueprint
}
