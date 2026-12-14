package api

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"eve-flipper/internal/auth"
	"eve-flipper/internal/esi"
	"eve-flipper/internal/sde"
)

// advisor_skills.go — what each character's skills allow: market order
// slots, industry slots, PI colonies. The skills tool reports it, and the
// industry-jobs and PI tools compare it with what is actually running to
// find idle capacity.

// Skills that set capacity, by their exact SDE name. IDs are looked up from
// the loaded SDE (category 16, Skill) rather than hardcoded. Margin Trading
// is not here: it is no longer in the SDE.
const (
	skillTrade                       = "Trade"
	skillRetail                      = "Retail"
	skillWholesale                   = "Wholesale"
	skillTycoon                      = "Tycoon"
	skillAccounting                  = "Accounting"
	skillBrokerRelations             = "Broker Relations"
	skillAdvancedBrokerRelations     = "Advanced Broker Relations"
	skillMassProduction              = "Mass Production"
	skillAdvancedMassProduction      = "Advanced Mass Production"
	skillLaboratoryOperation         = "Laboratory Operation"
	skillAdvancedLaboratoryOperation = "Advanced Laboratory Operation"
	skillMassReactions               = "Mass Reactions"
	skillAdvancedMassReactions       = "Advanced Mass Reactions"
	skillInterplanetaryConsolidation = "Interplanetary Consolidation"
	skillCommandCenterUpgrades       = "Command Center Upgrades"

	sdeCategorySkill = 16
	skillCacheTTL    = time.Hour
)

var capacitySkillNames = []string{
	skillTrade, skillRetail, skillWholesale, skillTycoon,
	skillAccounting, skillBrokerRelations, skillAdvancedBrokerRelations,
	skillMassProduction, skillAdvancedMassProduction,
	skillLaboratoryOperation, skillAdvancedLaboratoryOperation,
	skillMassReactions, skillAdvancedMassReactions,
	skillInterplanetaryConsolidation, skillCommandCenterUpgrades,
}

// resolveSkillIDs maps each capacity skill name to its type ID. Missing
// names are returned so callers (and the test) can see what did not resolve.
func resolveSkillIDs(data *sde.Data) (map[string]int32, []string) {
	ids := make(map[string]int32, len(capacitySkillNames))
	if data != nil {
		want := make(map[string]string, len(capacitySkillNames))
		for _, n := range capacitySkillNames {
			want[strings.ToLower(n)] = n
		}
		for id, t := range data.Types {
			if t == nil || t.CategoryID != sdeCategorySkill {
				continue
			}
			if n, ok := want[strings.ToLower(t.Name)]; ok {
				ids[n] = id
			}
		}
	}
	var missing []string
	for _, n := range capacitySkillNames {
		if ids[n] == 0 {
			missing = append(missing, n)
		}
	}
	return ids, missing
}

// skillLevels is a character's trained level per capacity skill name.
type skillLevels map[string]int

func levelsFromSheet(sheet *esi.SkillSheet, ids map[string]int32) skillLevels {
	byID := map[int32]int{}
	if sheet != nil {
		for _, sk := range sheet.Skills {
			// Active, not trained: an Alpha clone's active level is capped
			// below what was trained, and slots follow the active level.
			byID[sk.SkillID] = sk.ActiveLevel
		}
	}
	out := skillLevels{}
	for name, id := range ids {
		out[name] = byID[id]
	}
	return out
}

// characterCapacity is what a character's skills allow.
type characterCapacity struct {
	OrderSlots         int
	ManufacturingSlots int
	ScienceSlots       int
	ReactionSlots      int
	MaxColonies        int
}

func capacityFromLevels(l skillLevels) characterCapacity {
	return characterCapacity{
		OrderSlots:         5 + l[skillTrade]*4 + l[skillRetail]*8 + l[skillWholesale]*16 + l[skillTycoon]*32,
		ManufacturingSlots: 1 + l[skillMassProduction] + l[skillAdvancedMassProduction],
		ScienceSlots:       1 + l[skillLaboratoryOperation] + l[skillAdvancedLaboratoryOperation],
		ReactionSlots:      1 + l[skillMassReactions] + l[skillAdvancedMassReactions],
		MaxColonies:        1 + l[skillInterplanetaryConsolidation],
	}
}

// characterSkillData is one character's cached skill sheet and queue.
type characterSkillData struct {
	CharacterID   int64
	CharacterName string
	Sheet         *esi.SkillSheet
	Queue         []esi.SkillQueueEntry
	QueueErr      string
	fetched       time.Time
}

var advisorSkillCache sync.Map // characterID -> characterSkillData

// skillsForSessions fetches (or reuses, for an hour) every session's skills
// and queue. A character whose token or skill read fails becomes a warning;
// the rest still return. A failed queue read keeps the skills.
func (s *Server) skillsForSessions(userID string, sessions []*auth.Session) ([]characterSkillData, []string) {
	out := make([]characterSkillData, len(sessions))
	errs := make([]string, len(sessions))
	ok := make([]bool, len(sessions))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, sess := range sessions {
		if v, hit := advisorSkillCache.Load(sess.CharacterID); hit {
			if c := v.(characterSkillData); time.Since(c.fetched) < skillCacheTTL {
				out[i], ok[i] = c, true
				continue
			}
		}
		wg.Add(1)
		go func(i int, sess *auth.Session) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
			if err != nil {
				errs[i] = characterWarning(sess.CharacterName, err)
				return
			}
			sheet, err := s.esi.GetSkills(sess.CharacterID, token)
			if err != nil {
				errs[i] = characterWarning(sess.CharacterName, err)
				return
			}
			d := characterSkillData{CharacterID: sess.CharacterID, CharacterName: sess.CharacterName, Sheet: sheet, fetched: time.Now()}
			if q, qerr := s.esi.GetSkillQueue(sess.CharacterID, token); qerr != nil {
				d.QueueErr = qerr.Error()
			} else {
				d.Queue = q
			}
			advisorSkillCache.Store(sess.CharacterID, d)
			out[i], ok[i] = d, true
		}(i, sess)
	}
	wg.Wait()
	var got []characterSkillData
	var warnings []string
	for i := range sessions {
		if ok[i] {
			got = append(got, out[i])
		} else if errs[i] != "" {
			warnings = append(warnings, errs[i])
		}
	}
	return got, warnings
}

// characterWarning phrases a per-character failure with what to do about it.
// An ESI 403 on a character endpoint means the token lacks the scope; an
// auth failure means the login has lapsed. Either way the fix is to sign
// that character in again.
func characterWarning(name string, err error) string {
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(msg, "ESI 403") || strings.Contains(low, "scope"):
		return fmt.Sprintf("%s: missing ESI scope for this data (re-authenticate the character)", name)
	case strings.Contains(low, "token") || strings.Contains(low, "refresh") || strings.Contains(msg, "ESI 401") || strings.Contains(low, "expired"):
		return fmt.Sprintf("%s: login expired (re-authenticate the character): %s", name, msg)
	default:
		return fmt.Sprintf("%s: %s", name, msg)
	}
}

// capacityByCharacter returns each character's capacity, for the jobs and PI
// tools. Characters whose skills could not be read are simply absent.
func (s *Server) capacityByCharacter(userID string, sessions []*auth.Session) (map[int64]characterCapacity, []string) {
	data, warnings := s.skillsForSessions(userID, sessions)
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	ids, _ := resolveSkillIDs(sdeData)
	out := make(map[int64]characterCapacity, len(data))
	for _, d := range data {
		out[d.CharacterID] = capacityFromLevels(levelsFromSheet(d.Sheet, ids))
	}
	return out, warnings
}

// --- get_skills_summary ----------------------------------------------------

type skillsMarket struct {
	OrderSlots              int `json:"order_slots"`
	Accounting              int `json:"accounting"`
	BrokerRelations         int `json:"broker_relations"`
	AdvancedBrokerRelations int `json:"advanced_broker_relations"`
}

type skillsIndustry struct {
	ManufacturingSlots int `json:"manufacturing_slots"`
	ScienceSlots       int `json:"science_slots"`
	ReactionSlots      int `json:"reaction_slots"`
}

type skillsPI struct {
	MaxColonies           int `json:"max_colonies"`
	CommandCenterUpgrades int `json:"command_center_upgrades"`
}

type skillsQueue struct {
	Training      string  `json:"training,omitempty"`
	Ends          string  `json:"ends,omitempty"`
	QueueDaysLeft float64 `json:"queue_days_left"`
	Empty         bool    `json:"empty"`
	Paused        bool    `json:"paused,omitempty"`
	Note          string  `json:"note,omitempty"`
}

type skillsCharacter struct {
	Character string         `json:"character"`
	TotalSP   int64          `json:"total_sp"`
	Market    skillsMarket   `json:"market"`
	Industry  skillsIndustry `json:"industry"`
	PI        skillsPI       `json:"pi"`
	Queue     skillsQueue    `json:"queue"`
}

func romanLevel(n int) string {
	return [...]string{"0", "I", "II", "III", "IV", "V"}[max(0, min(n, 5))]
}

// shapeSkillQueue summarises a queue: what trains now, when the whole queue
// runs out, and whether it is empty (wasted Omega time) or paused.
func shapeSkillQueue(queue []esi.SkillQueueEntry, queueErr string, skillName func(int32) string, now time.Time) skillsQueue {
	if queueErr != "" {
		return skillsQueue{Note: "queue unreadable: " + queueErr}
	}
	if len(queue) == 0 {
		return skillsQueue{Empty: true, Note: "SKILL QUEUE EMPTY: no skill is training"}
	}
	sorted := append([]esi.SkillQueueEntry(nil), queue...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].QueuePosition < sorted[j].QueuePosition })

	var current *esi.SkillQueueEntry
	var last time.Time
	anyDated := false
	for i := range sorted {
		e := &sorted[i]
		if e.FinishDate == "" {
			continue
		}
		fin, err := time.Parse(time.RFC3339, e.FinishDate)
		if err != nil || !fin.After(now) {
			continue // already finished, ESI has not dropped it yet
		}
		anyDated = true
		if current == nil {
			current = e
		}
		if fin.After(last) {
			last = fin
		}
	}
	if !anyDated {
		// Entries without dates are a paused queue; entries all in the past
		// mean training ended.
		paused := false
		for _, e := range sorted {
			if e.FinishDate == "" {
				paused = true
			}
		}
		if paused {
			return skillsQueue{Paused: true, Training: fmt.Sprintf("%s %s", skillName(sorted[0].SkillID), romanLevel(sorted[0].FinishedLevel)),
				Note: "queue paused: nothing is training"}
		}
		return skillsQueue{Empty: true, Note: "SKILL QUEUE EMPTY: everything queued has finished"}
	}
	return skillsQueue{
		Training:      fmt.Sprintf("%s %s", skillName(current.SkillID), romanLevel(current.FinishedLevel)),
		Ends:          last.UTC().Format(time.RFC3339),
		QueueDaysLeft: round1(last.Sub(now).Hours() / 24),
	}
}

func shapeSkillsCharacter(d characterSkillData, ids map[string]int32, skillName func(int32) string, now time.Time) skillsCharacter {
	l := levelsFromSheet(d.Sheet, ids)
	c := capacityFromLevels(l)
	var sp int64
	if d.Sheet != nil {
		sp = d.Sheet.TotalSP
	}
	return skillsCharacter{
		Character: d.CharacterName,
		TotalSP:   sp,
		Market: skillsMarket{
			OrderSlots:              c.OrderSlots,
			Accounting:              l[skillAccounting],
			BrokerRelations:         l[skillBrokerRelations],
			AdvancedBrokerRelations: l[skillAdvancedBrokerRelations],
		},
		Industry: skillsIndustry{ManufacturingSlots: c.ManufacturingSlots, ScienceSlots: c.ScienceSlots, ReactionSlots: c.ReactionSlots},
		PI:       skillsPI{MaxColonies: c.MaxColonies, CommandCenterUpgrades: l[skillCommandCenterUpgrades]},
		Queue:    shapeSkillQueue(d.Queue, d.QueueErr, skillName, now),
	}
}

func (s *Server) advisorSkillsSummary(scope advisorScope, character string) (any, string, error) {
	sessions, err := s.authSessionsForScope(nil, scope.userID, scope.characterID, scope.allScope, true)
	if err != nil {
		return nil, "", err
	}
	if want := strings.TrimSpace(character); want != "" {
		var picked []*auth.Session
		for _, sess := range sessions {
			if strings.EqualFold(sess.CharacterName, want) {
				picked = append(picked, sess)
			}
		}
		if len(picked) == 0 {
			return nil, "", fmt.Errorf("no signed-in character named %q", want)
		}
		sessions = picked
	}
	data, warnings := s.skillsForSessions(scope.userID, sessions)
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	ids, missing := resolveSkillIDs(sdeData)
	if len(missing) > 0 {
		warnings = append(warnings, "skills not found in the SDE (counted as 0): "+strings.Join(missing, ", "))
	}
	name := func(id int32) string { return s.typeNameOrPlaceholder(sdeData, id) }
	now := time.Now()
	chars := make([]skillsCharacter, 0, len(data))
	empty := 0
	for _, d := range data {
		c := shapeSkillsCharacter(d, ids, name, now)
		if c.Queue.Empty || c.Queue.Paused {
			empty++
		}
		chars = append(chars, c)
	}
	sort.Slice(chars, func(i, j int) bool { return chars[i].Character < chars[j].Character })
	summary := fmt.Sprintf("%d characters", len(chars))
	if empty > 0 {
		summary += fmt.Sprintf(", %d with nothing training", empty)
	}
	return map[string]any{"characters": chars, "warnings": nonNilStrings(warnings)}, summary, nil
}

// typeNameOrPlaceholder names a type from the SDE, then ESI, then
// "Type #<id>" — never blank.
func (s *Server) typeNameOrPlaceholder(data *sde.Data, typeID int32) string {
	if data != nil {
		if t, ok := data.Types[typeID]; ok && t != nil && strings.TrimSpace(t.Name) != "" {
			return t.Name
		}
	}
	if s.esi != nil {
		if n := strings.TrimSpace(s.esi.TypeName(typeID)); n != "" {
			return n
		}
	}
	return fmt.Sprintf("Type #%d", typeID)
}

func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
