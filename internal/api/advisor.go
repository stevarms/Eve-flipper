package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"eve-flipper/internal/engine"
)

// advisor.go — POST /api/auth/advisor/chat.
//
// The Station AI assistant answers from a snapshot the page hands it. The
// advisor instead lets the model ask for what it needs: it is given a small
// set of tools that wrap the app's own builders (capital review, open orders,
// the stored Today plan and Accumulate sweep, item price history, the trade
// record, industry batches) and runs the usual OpenAI-style tool loop.
//
// The division of labour is the point: Go does every figure, the model ranks,
// explains and warns. Tool results are trimmed and rounded before they go to
// the model so a long hangar list does not crowd out the reasoning.
//
// Streams NDJSON: {"type":"tool", ...} as each tool runs, then one
// {"type":"answer", ...} or {"type":"error", ...}.

const (
	advisorMaxRounds      = 8
	advisorMaxToolRows    = 15
	advisorMaxHistory     = 12
	advisorDefaultTokens  = 1800
	advisorRequestTimeout = 6 * time.Minute
)

type advisorChatRequest struct {
	Provider    string                    `json:"provider"`
	BaseURL     string                    `json:"base_url"`
	APIKey      string                    `json:"api_key"`
	Model       string                    `json:"model"`
	Temperature float64                   `json:"temperature"`
	MaxTokens   int                       `json:"max_tokens"`
	UserMessage string                    `json:"user_message"`
	History     []stationAIHistoryMessage `json:"history"`
	CharacterID int64                     `json:"character_id"`
	AllScope    bool                      `json:"all_scope"`
}

// advisorToolEvent is what the UI shows while the model works.
type advisorToolEvent struct {
	Type    string `json:"type"` // "tool"
	Name    string `json:"name"`
	Args    string `json:"args,omitempty"`
	Summary string `json:"summary"`
}

type advisorAnswerEvent struct {
	Type      string   `json:"type"` // "answer"
	Content   string   `json:"content"`
	Model     string   `json:"model,omitempty"`
	ToolsUsed []string `json:"tools_used"`
}

// advisorScope is the character scope every tool call runs under.
type advisorScope struct {
	userID      string
	characterID int64
	allScope    bool
}

func (s *Server) handleAuthAdvisorChat(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	var req advisorChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	req.UserMessage = strings.TrimSpace(req.UserMessage)
	if req.UserMessage == "" {
		writeError(w, http.StatusBadRequest, "user_message is required")
		return
	}
	if strings.TrimSpace(req.Model) == "" {
		writeError(w, http.StatusBadRequest, "model is required")
		return
	}
	if req.MaxTokens <= 0 || req.MaxTokens > 8000 {
		req.MaxTokens = advisorDefaultTokens
	}
	if req.Temperature < 0 || req.Temperature > 1.5 {
		req.Temperature = 0.3
	}
	req.APIKey = s.storedAIKeyOr(r, req.Provider, req.APIKey)
	target, problem := s.stationAIResolveProviderTarget(req.Provider, req.BaseURL, req.APIKey)
	if problem != "" {
		writeError(w, http.StatusBadRequest, problem)
		return
	}

	em, ok := beginNdjson(w, r)
	if !ok {
		return
	}
	defer em.Done()
	ctx, cancel := context.WithTimeout(r.Context(), advisorRequestTimeout)
	defer cancel()

	scope := advisorScope{userID: userID, characterID: req.CharacterID, allScope: req.AllScope}
	answer, err := s.runAdvisor(ctx, req, target, scope, func(ev advisorToolEvent) { em.Emit(ev) })
	if err != nil {
		em.Error(err.Error())
		return
	}
	em.Emit(answer)
}

// advisorProviderMessage is one message in the OpenAI chat shape, including
// the tool-call fields the plain chat path never needed.
type advisorProviderMessage struct {
	Role       string            `json:"role"`
	Content    string            `json:"content"`
	ToolCalls  []advisorToolCall `json:"tool_calls,omitempty"`
	ToolCallID string            `json:"tool_call_id,omitempty"`
	Name       string            `json:"name,omitempty"`
}

type advisorToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func (s *Server) runAdvisor(
	ctx context.Context,
	req advisorChatRequest,
	target stationAIProviderTarget,
	scope advisorScope,
	onTool func(advisorToolEvent),
) (advisorAnswerEvent, error) {
	messages := []advisorProviderMessage{{Role: "system", Content: advisorSystemPrompt(time.Now().UTC())}}
	history := normalizeStationAIHistory(req.History)
	if len(history) > advisorMaxHistory {
		history = history[len(history)-advisorMaxHistory:]
	}
	for _, h := range history {
		messages = append(messages, advisorProviderMessage{Role: h.Role, Content: h.Content})
	}
	messages = append(messages, advisorProviderMessage{Role: "user", Content: req.UserMessage})

	tools := advisorToolDefinitions()
	used := []string{}
	var model string

	for round := 0; round < advisorMaxRounds; round++ {
		// On the last round, take the tools away so the model has to answer
		// with what it has rather than asking for one more lookup.
		offer := tools
		if round == advisorMaxRounds-1 {
			offer = nil
		}
		reply, replyModel, err := s.advisorProviderCall(ctx, req, target, messages, offer)
		if err != nil {
			return advisorAnswerEvent{}, err
		}
		if replyModel != "" {
			model = replyModel
		}
		if len(reply.ToolCalls) == 0 {
			content := strings.TrimSpace(reply.Content)
			if content == "" {
				return advisorAnswerEvent{}, errors.New("the model returned an empty answer")
			}
			return advisorAnswerEvent{Type: "answer", Content: content, Model: model, ToolsUsed: used}, nil
		}

		messages = append(messages, advisorProviderMessage{Role: "assistant", Content: reply.Content, ToolCalls: reply.ToolCalls})
		for _, call := range reply.ToolCalls {
			name := call.Function.Name
			result, summary := s.advisorRunTool(ctx, scope, name, call.Function.Arguments)
			used = append(used, name)
			onTool(advisorToolEvent{Type: "tool", Name: name, Args: advisorCompactArgs(call.Function.Arguments), Summary: summary})
			messages = append(messages, advisorProviderMessage{
				Role: "tool", ToolCallID: call.ID, Name: name, Content: result,
			})
		}
	}
	return advisorAnswerEvent{}, errors.New("the model kept asking for data without answering")
}

func (s *Server) advisorProviderCall(
	ctx context.Context,
	req advisorChatRequest,
	target stationAIProviderTarget,
	messages []advisorProviderMessage,
	tools []map[string]any,
) (advisorProviderMessage, string, error) {
	payload := map[string]any{
		"model":       req.Model,
		"temperature": req.Temperature,
		"max_tokens":  req.MaxTokens,
		"messages":    messages,
	}
	if len(tools) > 0 {
		payload["tools"] = tools
		payload["tool_choice"] = "auto"
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return advisorProviderMessage{}, "", fmt.Errorf("failed to encode ai request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, target.ChatURL, bytes.NewReader(body))
	if err != nil {
		return advisorProviderMessage{}, "", fmt.Errorf("failed to create ai request: %w", err)
	}
	stationAIApplyProviderHeaders(httpReq, target, "EVE Flipper Advisor")

	resp, err := stationAIHTTPClient(target, target.ChatTimeout).Do(httpReq)
	if err != nil {
		return advisorProviderMessage{}, "", fmt.Errorf("ai provider request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := readBodyWithLimit(resp.Body, stationAIProviderResponseMaxBodyBytes)
	if err != nil {
		return advisorProviderMessage{}, "", fmt.Errorf("failed to read ai provider response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errBody struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		msg := fmt.Sprintf("ai provider error (HTTP %d)", resp.StatusCode)
		if json.Unmarshal(raw, &errBody) == nil && strings.TrimSpace(errBody.Error.Message) != "" {
			msg = strings.TrimSpace(errBody.Error.Message)
		}
		return advisorProviderMessage{}, "", errors.New(msg)
	}

	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content   json.RawMessage   `json:"content"`
				ToolCalls []advisorToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return advisorProviderMessage{}, "", fmt.Errorf("invalid ai provider response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return advisorProviderMessage{}, "", errors.New("empty ai response")
	}
	msg := parsed.Choices[0].Message
	out := advisorProviderMessage{
		Role:      "assistant",
		Content:   extractAIContent(msg.Content),
		ToolCalls: msg.ToolCalls,
	}
	for i := range out.ToolCalls {
		if out.ToolCalls[i].Type == "" {
			out.ToolCalls[i].Type = "function"
		}
		if out.ToolCalls[i].ID == "" {
			out.ToolCalls[i].ID = fmt.Sprintf("call_%d", i)
		}
	}
	return out, parsed.Model, nil
}

func advisorSystemPrompt(now time.Time) string {
	return strings.Join([]string{
		"You are the ISK advisor inside EVE Flipper, a market and industry tool for EVE Online. Today is " + now.Format("2006-01-02") + ".",
		"Your job: help the pilot make more ISK per hour of play and per ISK of capital, and keep capital from getting stuck.",
		"",
		"Rules:",
		"- Every number you state must come from a tool result in this conversation. Never invent prices, volumes or profits. If you lack data, call a tool or say what is missing.",
		"- Call tools before answering any question about the pilot's money, holdings, orders, trades or industry. Start with get_capital_review when the question is about where ISK is or what to do with it.",
		"- Judge ideas by return per day on the capital they lock up and how fast that capital comes back, not by margin %. A 40% gain that takes four months loses to 2% a day turned over weekly.",
		"- Units the pilot has kept back (kept_by_pilot, verdict \"kept\") are not for sale. Never advise selling them or count them as idle capital. Value, carry and verdict on each holding already cover only the rest.",
		"- When you recommend acting on a holding, say where it is (the \"where\" field: station, container, ship cargo, corp hangar, character) and whether some is already on sell orders, so the pilot knows the errand.",
		"- Be blunt about holdings that are costing more to keep than they are likely to recover. Say sell when the data says sell.",
		"- Never advise holding or buying for a higher price without its record: how often it got there within 90 days and how long that took. If there is no record, say so instead of assuming. Warn before anything that ties ISK up for more than 30 days, and give the break-even day.",
		"- Flag risks: thin books, low daily volume, high scam score (SDS), extreme-price flags, declining trends, positions too large for the market to absorb.",
		"- Some data is only as fresh as the pilot's last run of a tab. If a tool says a scan is missing or stale, tell them which tab to run (Station Trade, Accumulate, Checklist, Industry suggestions, Hauling).",
		"- For \"what should I build\", use get_build_suggestions. Its owned materials are already charged at market value, so do not call them free profit.",
		"- Look beyond market stock: get_net_worth (corp wallets too), get_industry_jobs and get_pi_colonies (running and stalled income), get_skills_summary (slot and colony capacity), get_lp_balances, get_plex_market. Compare capacity with what is running to find idle slots and colonies.",
		"- get_eve_news lists items named in patch notes and dev blogs. What a change does to prices is a guess: say so, and never present it as a buy recommendation.",
		"- You cannot place orders or move ISK. Give concrete next steps the pilot can do in game: item, quantity, price, where.",
		"- Be concise. Lead with the answer, then a short list of specifics. Format ISK as e.g. 1.2B, 340M, 15k.",
	}, "\n")
}

// --- tools -----------------------------------------------------------------

func advisorTool(name, description string, props map[string]any, required []string) map[string]any {
	params := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		params["required"] = required
	}
	return map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        name,
			"description": description,
			"parameters":  params,
		},
	}
}

func advisorToolDefinitions() []map[string]any {
	none := map[string]any{}
	limit := map[string]any{"limit": map[string]any{"type": "integer", "description": "Max rows, default 15."}}
	return []map[string]any{
		advisorTool("get_capital_review",
			"Where the pilot's ISK is right now: wallet, buy-order escrow, and every held item with value, days held, days to sell at market volume, daily carry cost against the pilot's return rate, price-history position, trend, recovery record, and a hold/sell verdict with reasons. Rows sorted by carry cost, biggest first.",
			map[string]any{"hurdle_pct_day": map[string]any{"type": "number", "description": "Optional return rate in %/day to judge holdings against. Omit to use the pilot's measured rate."}}, nil),
		advisorTool("get_open_orders",
			"The pilot's open market orders: buy or sell, price, remaining volume, queue position, how far undercut, estimated days to fill, and days to expiry.",
			none, nil),
		advisorTool("get_today_plan",
			"The pilot's last generated Checklist (daily work order): realized return per day, where to put idle ISK ranked by return, today's actions, and stock waiting on target prices. Read from the last run; may be stale.",
			none, nil),
		advisorTool("get_item_market_profile",
			"One item's year of Jita price history: current price percentile (0 = cheapest all year), median, low, high, daily volume, trend %/day and whether it is a significant decline, how often and how fast past dips recovered, and how often a price like today's rose by a given % within 90 days. Give target_price to judge a specific hold or a buy meant to be sold higher.",
			map[string]any{
				"item_name":    map[string]any{"type": "string", "description": "Exact EVE item name, e.g. 'Praxis'."},
				"target_price": map[string]any{"type": "number", "description": "Optional sell price in ISK to check against history."},
			}, []string{"item_name"}),
		advisorTool("get_buy_the_dip_candidates",
			"Items near the bottom of their own price year that have a record of recovering, from the pilot's last Accumulate sweep: discount, target exit, upside, recovery days, daily volume, suggested quantity and capital. Read from the last run; may be missing or stale.",
			limit, nil),
		advisorTool("get_station_trading_candidates",
			"Best rows from the pilot's last Station Trade scan: buy/sell price, margin, daily volume, realizable daily profit, capital required, confidence, scam score and risk flags. Read from the last run; may be missing or stale.",
			limit, nil),
		advisorTool("get_trade_record",
			"What the pilot's own trading and manufacturing has actually earned per item, from the wallet journal: best and worst items by realized profit, and recent daily P&L.",
			none, nil),
		advisorTool("get_industry_batches",
			"The pilot's industry batches (projects) with progress: steps done, jobs done, materials still to buy, blueprints missing.",
			none, nil),
		advisorTool("get_build_suggestions",
			"Batches worth building next from blueprints the pilot owns: runs, profit, profit per day the ISK is tied up, cash needed, share of materials already owned, days to build and sell, and whether each material is cheaper nearby or hauled from the hub. Read from the last run of Industry > Find blueprints > Suggested for you; may be missing or stale.",
			limit, nil),
		advisorTool("get_hauling_routes",
			"Trips between trade hubs ranked by ISK per hour of flying: what to buy, how many, the most to pay, what to sell for and how, profit paid on arrival versus listed, the load for the way back, and systems with recent kills. Read from the last run of Find trades > Hauling; may be missing or stale.",
			limit, nil),
		advisorTool("get_eve_news",
			"Items touched by EVE's recent patch notes, dev blogs and news: what was said, which way it points, and how the Jita price moved since. A watchlist of guesses, not buy advice. Give article to read one post's text instead.",
			map[string]any{
				"article": map[string]any{"type": "string", "description": "Optional title of an article to read."},
				"limit":   map[string]any{"type": "integer", "description": "Max rows, default 15."},
			}, nil),
		advisorTool("get_net_worth",
			"Net worth across every character and their player corporations, including corp wallet divisions the capital review leaves out: total, breakdown (wallets, assets, sell orders, buy escrow), each holder's figures, largest assets, and the last 30 daily totals. Uses a snapshot under an hour old, else recomputes.",
			none, nil),
		advisorTool("get_industry_jobs",
			"Industry jobs actually running in EVE for every character (and corp jobs they installed): status (active, ready to deliver, paused), product, runs, facility, time left, and per character the manufacturing/science/reaction slots used versus the maximum their skills allow. Finds idle slots and jobs waiting to be delivered.",
			map[string]any{"include_completed": map[string]any{"type": "boolean", "description": "Also list delivered and cancelled jobs. Default false."}}, nil),
		advisorTool("get_pi_colonies",
			"Planetary Interaction colonies on every character: stalled colonies (expired extractor programs, idle factories), programs expiring within 24h, ISK per day, ISK per day lost to stalled extractors, and colonies used versus the maximum each character's skills allow. alpha_accounts_manual_timer is the pilot's hand-reset timer for alpha accounts that are not logged in here: days since their extractors were restarted, and whether that is overdue.",
			none, nil),
		advisorTool("get_lp_balances",
			"Loyalty points held by every character, summed per corporation with who holds them, plus player-corporation LP the user typed in the LP Store tab (ESI cannot read corp LP; those entries carry the date they were entered). Not valued in ISK; the LP Store tab does that.",
			none, nil),
		advisorTool("get_skills_summary",
			"What each character's skills allow: market order slots and trading fee skills, manufacturing/science/reaction slots, PI colony maximum, total SP, and the training queue (what trains, when the queue runs out, and loudly whether it is empty: wasted Omega time).",
			map[string]any{"character": map[string]any{"type": "string", "description": "Optional character name; default all characters."}}, nil),
		advisorTool("get_plex_market",
			"PLEX market: buy/sell price and spread, 24h volume, position in the last 30 and 90 days, 24h/7d/30d change, moving averages, RSI, a buy/sell/hold signal with reasons, and ISK per Omega month per account. The account PLEX vault is not readable through ESI; only PLEX in hangars shows up, as an asset.",
			none, nil),
	}
}

// advisorRunTool executes one tool and returns the JSON for the model plus a
// one-line summary for the UI. Errors become tool output rather than a failed
// chat: the model can say what it could not see.
func (s *Server) advisorRunTool(ctx context.Context, scope advisorScope, name, rawArgs string) (string, string) {
	var args map[string]any
	if strings.TrimSpace(rawArgs) != "" {
		_ = json.Unmarshal([]byte(rawArgs), &args)
	}
	result, summary, err := s.advisorDispatch(ctx, scope, name, args)
	if err != nil {
		return advisorJSON(map[string]any{"error": err.Error()}), "failed: " + err.Error()
	}
	return advisorJSON(result), summary
}

func (s *Server) advisorDispatch(ctx context.Context, scope advisorScope, name string, args map[string]any) (any, string, error) {
	switch name {
	case "get_capital_review":
		return s.advisorCapitalReview(ctx, scope, advisorNumArg(args, "hurdle_pct_day"))
	case "get_open_orders":
		return s.advisorOpenOrders(ctx, scope)
	case "get_today_plan":
		return s.advisorTodayPlan(scope)
	case "get_item_market_profile":
		return s.advisorItemProfile(advisorStrArg(args, "item_name"), advisorNumArg(args, "target_price"))
	case "get_buy_the_dip_candidates":
		return s.advisorDipCandidates(scope, advisorLimitArg(args))
	case "get_station_trading_candidates":
		return s.advisorStationCandidates(advisorLimitArg(args))
	case "get_trade_record":
		return s.advisorTradeRecord(scope)
	case "get_industry_batches":
		return s.advisorIndustryBatches(scope)
	case "get_build_suggestions":
		return s.advisorBuilds(scope, advisorLimitArg(args))
	case "get_hauling_routes":
		return s.advisorRoutes(scope, advisorLimitArg(args))
	case "get_eve_news":
		return s.advisorNews(ctx, scope, advisorStrArg(args, "article"), advisorLimitArg(args))
	case "get_net_worth":
		return s.advisorNetWorth(scope)
	case "get_industry_jobs":
		return s.advisorIndustryJobs(scope, advisorBoolArg(args, "include_completed"))
	case "get_pi_colonies":
		return s.advisorPIColonies(scope)
	case "get_lp_balances":
		return s.advisorLPBalances(scope)
	case "get_skills_summary":
		return s.advisorSkillsSummary(scope, advisorStrArg(args, "character"))
	case "get_plex_market":
		return s.advisorPLEXMarket(scope)
	default:
		return nil, "", fmt.Errorf("unknown tool %q", name)
	}
}

func (s *Server) advisorCapitalReview(ctx context.Context, scope advisorScope, hurdle float64) (any, string, error) {
	if hurdle < 0 || hurdle > 20 {
		hurdle = 0
	}
	review, err := s.buildCapitalReview(ctx, scope.userID, scope.characterID, scope.allScope, nil, hurdle)
	if err != nil {
		return nil, "", err
	}
	sum := review.Summary
	type row struct {
		Item           string   `json:"item"`
		Qty            int64    `json:"qty"`
		KeptQty        int64    `json:"kept_by_pilot,omitempty"`
		KeptNote       string   `json:"kept_note,omitempty"`
		InUseQty       int64    `json:"in_use_own_ships_or_fitted,omitempty"`
		Untracked      int64    `json:"units_without_purchase_record,omitempty"`
		ListedQty      int64    `json:"on_sell_orders,omitempty"`
		Where          []string `json:"where,omitempty"`
		ValueNow       string   `json:"value_now"`
		CostBasis      string   `json:"cost_basis"`
		Unrealized     string   `json:"unrealized"`
		DaysHeld       int      `json:"days_held"`
		DaysToExit     float64  `json:"days_to_exit"`
		CarryPerDay    string   `json:"carry_per_day"`
		CarrySoFar     string   `json:"carry_so_far"`
		YearPercentile float64  `json:"year_percentile,omitempty"`
		TrendPctDay    float64  `json:"trend_pct_day,omitempty"`
		Declining      bool     `json:"declining,omitempty"`
		Reverts        bool     `json:"has_recovery_record,omitempty"`
		RecoveryDays   float64  `json:"median_recovery_days,omitempty"`
		Target         string   `json:"target_price,omitempty"`
		ChancePct      *float64 `json:"chance_to_reach_expected_price_in_90d_pct,omitempty"`
		WaitDays       float64  `json:"expected_wait_days,omitempty"`
		BreakEvenDays  float64  `json:"wait_stops_paying_after_days,omitempty"`
		LongHold       bool     `json:"ties_up_isk_over_30_days,omitempty"`
		Verdict        string   `json:"verdict"`
		Reason         string   `json:"reason"`
	}
	rows := make([]row, 0, advisorMaxToolRows)
	for i, r := range review.Rows {
		if i >= advisorMaxToolRows {
			break
		}
		out := row{
			Item: r.TypeName, Qty: r.Qty,
			KeptQty: r.KeptQty, KeptNote: r.KeptNote, InUseQty: r.InUseQty, Untracked: r.UntrackedQty, ListedQty: r.ListedQty,
			Where:    advisorWhere(r.Locations),
			ValueNow: isk(r.ValueNowISK), CostBasis: isk(r.CostBasis), Unrealized: isk(r.UnrealizedISK),
			DaysHeld: r.DaysHeld, DaysToExit: round1(r.DaysToExit),
			CarryPerDay: isk(r.CarryISKPerDay), CarrySoFar: isk(r.CarrySoFarISK),
			YearPercentile: round1(r.PricePercentile), TrendPctDay: round2(r.TrendPctDay),
			Declining: r.Declining, Reverts: r.Reverts, RecoveryDays: round1(r.RecoveryMedianDay),
			Verdict: r.Verdict, Reason: r.Reason,
		}
		if r.TargetPrice > 0 {
			out.Target = isk(r.TargetPrice)
		}
		out.WaitDays, out.BreakEvenDays, out.LongHold = round1(r.WaitDays), round1(r.BreakEvenDays), r.LongHold
		if r.ClimbBasis == engine.RecoveryBasisHistory {
			chance := round1(r.ClimbChancePct)
			out.ChancePct = &chance
		}
		rows = append(rows, out)
	}
	result := map[string]any{
		"wallet":                 isk(sum.WalletISK),
		"buy_order_escrow":       isk(sum.BuyOrderISK),
		"holdings_value":         isk(sum.HoldingsISK),
		"kept_by_pilot_value":    isk(sum.KeptISK),
		"in_use_value":           isk(sum.InUseISK),
		"in_use_note":            "Assembled ships and what is fitted to or carried in them. Part of the total; never recommend selling them.",
		"sell_orders_listed":     isk(sum.SellOrderISK),
		"total":                  isk(sum.TotalISK),
		"return_rate_pct_day":    round2(sum.HurdlePctDay),
		"return_rate_basis":      sum.HurdleBasis,
		"holdings_carry_per_day": isk(sum.CarryISKPerDay),
		"freeable_by_selling":    isk(sum.FreeableISK),
		"freeable_carry_per_day": isk(sum.FreeableCarryISKPerDay),
		"hard_to_sell_value":     isk(sum.IlliquidISK),
		"long_holds_value":       isk(sum.LongHoldISK),
		"verdict_counts":         sum.VerdictCounts,
		"holdings_total_count":   len(review.Rows),
		"holdings":               rows,
		"warnings":               review.Warnings,
	}
	return result, fmt.Sprintf("%s total, %d holdings, %s/day carry", isk(sum.TotalISK), len(review.Rows), isk(sum.CarryISKPerDay)), nil
}

func (s *Server) advisorOpenOrders(ctx context.Context, scope advisorScope) (any, string, error) {
	opt := orderDeskBuildOptions{SalesTaxPercent: 8.0, BrokerFeePercent: 1.0, TargetETADays: 3.0, MinMarginPercent: 3.0}
	if cfg := s.loadConfigForUser(scope.userID); cfg != nil {
		if cfg.SalesTaxPercent > 0 {
			opt.SalesTaxPercent = cfg.SalesTaxPercent
		}
		if cfg.BrokerFeePercent > 0 {
			opt.BrokerFeePercent = cfg.BrokerFeePercent
		}
	}
	desk, err := s.buildOrderDesk(ctx, scope.userID, scope.characterID, scope.allScope, nil, opt)
	if err != nil {
		return nil, "", err
	}
	orders := append([]engine.OrderDeskOrder(nil), desk.Orders...)
	sort.SliceStable(orders, func(i, j int) bool { return orders[i].Notional > orders[j].Notional })
	type row struct {
		Item         string  `json:"item"`
		Side         string  `json:"side"`
		Location     string  `json:"location"`
		Price        string  `json:"price"`
		Remaining    int32   `json:"remaining"`
		Notional     string  `json:"notional"`
		QueuePos     int     `json:"queue_position"`
		UndercutPct  float64 `json:"undercut_pct,omitempty"`
		ETADays      float64 `json:"eta_days"`
		DaysToExpire int     `json:"days_to_expire"`
	}
	rows := make([]row, 0, advisorMaxToolRows)
	for i, o := range orders {
		if i >= advisorMaxToolRows*2 {
			break
		}
		side := "sell"
		if o.IsBuyOrder {
			side = "buy"
		}
		rows = append(rows, row{
			Item: o.TypeName, Side: side, Location: o.LocationName, Price: isk(o.Price),
			Remaining: o.VolumeRemain, Notional: isk(o.Notional), QueuePos: o.Position,
			UndercutPct: round1(o.UndercutPct), ETADays: round1(o.ETADays), DaysToExpire: o.DaysToExpire,
		})
	}
	return map[string]any{"order_count": len(orders), "orders": rows}, fmt.Sprintf("%d open orders", len(orders)), nil
}

func (s *Server) advisorTodayPlan(scope advisorScope) (any, string, error) {
	if s.db == nil {
		return nil, "", errors.New("database unavailable")
	}
	payload, generatedAt, ok := s.db.GetTodayPlan(scope.userID)
	if !ok {
		return map[string]any{"missing": true, "note": "No Checklist has been generated. The pilot can build one on the Checklist tab."}, "no plan yet", nil
	}
	var plan engine.TodayPlan
	if err := json.Unmarshal([]byte(payload), &plan); err != nil {
		return nil, "", errors.New("stored plan unreadable")
	}
	age := ""
	if built, err := time.Parse(time.RFC3339, generatedAt); err == nil {
		age = fmt.Sprintf("%.0f hours", time.Since(built).Hours())
	}
	type opt struct {
		Label     string  `json:"label"`
		Detail    string  `json:"detail"`
		Capital   string  `json:"capital"`
		PerDay    string  `json:"expected_per_day"`
		ReturnPct float64 `json:"return_pct_day"`
	}
	opts := []opt{}
	for _, o := range plan.Options {
		opts = append(opts, opt{o.Label, o.Detail, isk(o.CapitalISK), isk(o.ExpectedISKPerDay), round2(o.ReturnPctPerDay)})
	}
	actions := []string{}
	for i, a := range plan.Actions {
		if i >= advisorMaxToolRows {
			break
		}
		actions = append(actions, a.Headline+" — "+a.Why)
	}
	return map[string]any{
		"age":                  age,
		"realized_avg_30d_day": isk(plan.Performance.Avg30dISKPerDay),
		"realized_avg_7d_day":  isk(plan.Performance.Avg7dISKPerDay),
		"return_pct_day":       round2(plan.Performance.ReturnPctPerDay),
		"return_measured":      plan.Performance.Measured,
		"capital_verdict":      plan.Capital.Verdict,
		"where_to_put_isk":     opts,
		"actions":              actions,
		"waiting_on_target":    len(plan.Waiting),
	}, "Checklist from " + age + " ago", nil
}

func (s *Server) advisorItemProfile(name string, target float64) (any, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, "", errors.New("item_name is required")
	}
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData == nil {
		return nil, "", errors.New("static data still loading")
	}
	typeID, ok := sdeData.TypeByName[strings.ToLower(name)]
	if !ok {
		return nil, "", fmt.Errorf("no item named %q", name)
	}
	d := s.marketDerivedFor(stockpilePriceRegionID, typeID)
	p, rev := d.Percentiles, d.Reversion
	if p.Basis != engine.PercentileBasisHistory {
		return map[string]any{"item": name, "history": "insufficient", "reason": p.Reason}, name + ": not enough history", nil
	}
	return map[string]any{
		"climb_record":         advisorClimb(d, target),
		"item":                 name,
		"region":               "The Forge (Jita)",
		"latest_daily_avg":     isk(p.Current),
		"year_percentile":      round1(p.CurrentPercentile),
		"year_low":             isk(p.Min),
		"year_p25":             isk(p.P25),
		"year_median":          isk(p.P50),
		"year_p75":             isk(p.P75),
		"year_high":            isk(p.Max),
		"avg_daily_volume":     round1(p.AvgDailyVolume),
		"avg_daily_isk":        isk(p.AvgDailyISK),
		"trend_pct_day":        round2(rev.TrendPctDay),
		"significant_decline":  rev.Declining,
		"recovered_dips":       rev.Episodes,
		"median_recovery_days": round1(rev.MedianDays),
		"reverts":              rev.Reverts(),
	}, fmt.Sprintf("%s at %.0fth percentile of the year", name, p.CurrentPercentile), nil
}

// advisorClimb is the item's record of rising from prices like today's: a few
// typical sizes, or the one the caller asked about.
func advisorClimb(d engine.MarketDerived, target float64) any {
	c := d.Climb
	if c.Basis != engine.RecoveryBasisHistory {
		return "none: " + c.Reason
	}
	line := func(rise float64) string {
		r, ok := c.For(rise)
		if !ok {
			return ""
		}
		out := r.Record(c.HorizonDays)
		if wait := r.ExpectedWaitDays(c.HorizonDays); wait > engine.CapitalReviewLongHoldDays {
			out += fmt.Sprintf("; expect the ISK to be tied up about %.0f days", wait)
		}
		return out
	}
	cur := d.Percentiles.Current
	if target > 0 && cur > 0 {
		if target <= cur {
			return "the target is at or below the latest daily average"
		}
		rise := (target/cur - 1) * 100
		return fmt.Sprintf("target is %.1f%% above the latest daily average; %s", rise, line(rise))
	}
	return []string{line(5), line(12), line(20)}
}

func (s *Server) advisorDipCandidates(scope advisorScope, limit int) (any, string, error) {
	if s.db == nil {
		return nil, "", errors.New("database unavailable")
	}
	payload, generatedAt, _, ok := s.db.LatestAccumulateScan(scope.userID)
	if !ok {
		return map[string]any{"missing": true, "note": "No Accumulate sweep has been run. The pilot can run one on the Accumulate tab (first run takes a few minutes)."}, "no sweep yet", nil
	}
	var res engine.AccumulateResult
	if err := json.Unmarshal([]byte(payload), &res); err != nil {
		return nil, "", errors.New("stored sweep unreadable")
	}
	age := ""
	if built, err := time.Parse(time.RFC3339, generatedAt); err == nil {
		age = fmt.Sprintf("%.0f hours", time.Since(built).Hours())
	}
	type row struct {
		Item         string   `json:"item"`
		BestSell     string   `json:"best_sell"`
		BestBuy      string   `json:"best_buy"`
		Percentile   float64  `json:"year_percentile"`
		DiscountPct  float64  `json:"discount_pct"`
		Target       string   `json:"target_exit"`
		UpsidePct    float64  `json:"upside_pct_after_fees"`
		RecoveryDays float64  `json:"recovery_days"`
		ChancePct    *float64 `json:"chance_to_hit_target_in_90d_pct,omitempty"`
		WaitDays     float64  `json:"expected_days_tied_up,omitempty"`
		TrendPctDay  float64  `json:"trend_pct_day"`
		DailyVolume  float64  `json:"avg_daily_volume"`
		DaysUnwind   float64  `json:"days_to_unwind"`
		SuggestedQty int64    `json:"suggested_qty"`
		Capital      string   `json:"capital"`
		Expected     string   `json:"expected_profit"`
		Grade        string   `json:"grade"`
		Why          string   `json:"why"`
	}
	rows := []row{}
	for i, r := range res.Rows {
		if i >= limit {
			break
		}
		rows = append(rows, row{
			Item: r.TypeName, BestSell: isk(r.BestSell), BestBuy: isk(r.BestBuy),
			Percentile: round1(r.CurrentPercentile), DiscountPct: round1(r.DiscountPct),
			Target: isk(r.TargetPrice), UpsidePct: round1(r.UpsidePct), RecoveryDays: round1(r.RecoveryDays),
			TrendPctDay: round2(r.TrendPctDay), DailyVolume: round1(r.AvgDailyVolume), DaysUnwind: round1(r.DaysToUnwind),
			SuggestedQty: r.SuggestedQty, Capital: isk(r.CapitalISK), Expected: isk(r.ExpectedISK),
			Grade: string(r.Grade), Why: r.Why,
			WaitDays: round1(r.ExpectedWaitDays),
		})
		// Absent, not zero, in a sweep stored before this was measured.
		if r.ClimbBasis == engine.RecoveryBasisHistory {
			chance := round1(r.ClimbChancePct)
			rows[len(rows)-1].ChancePct = &chance
		}
	}
	return map[string]any{"age": age, "candidates_total": len(res.Rows), "candidates": rows},
		fmt.Sprintf("%d candidates from a sweep %s old", len(res.Rows), age), nil
}

func (s *Server) advisorStationCandidates(limit int) (any, string, error) {
	trades := s.todayLastStationScan()
	if len(trades) == 0 {
		return map[string]any{"missing": true, "note": "No Station Trade scan saved. The pilot can run one on the Station Trade tab."}, "no scan yet", nil
	}
	sorted := append([]engine.StationTrade(nil), trades...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].CTS > sorted[j].CTS })
	type row struct {
		Item          string  `json:"item"`
		Station       string  `json:"station"`
		Buy           string  `json:"buy_price"`
		Sell          string  `json:"sell_price"`
		MarginPct     float64 `json:"margin_pct"`
		DailyVolume   float64 `json:"daily_volume"`
		RealizableDay string  `json:"realizable_profit_per_day"`
		Capital       string  `json:"capital_required"`
		Confidence    string  `json:"confidence"`
		Score         float64 `json:"score_0_100"`
		ScamScore     int     `json:"scam_score_0_100"`
		Flags         string  `json:"flags,omitempty"`
	}
	rows := []row{}
	for i, t := range sorted {
		if i >= limit {
			break
		}
		var flags []string
		if t.IsHighRiskFlag {
			flags = append(flags, "high risk")
		}
		if t.IsExtremePriceFlag {
			flags = append(flags, "extreme price")
		}
		rows = append(rows, row{
			Item: t.TypeName, Station: t.StationName, Buy: isk(t.BuyPrice), Sell: isk(t.SellPrice),
			MarginPct: round1(t.MarginPercent), DailyVolume: round1(float64(t.DailyVolume)),
			RealizableDay: isk(t.RealizableDailyProfit), Capital: isk(t.CapitalRequired),
			Confidence: t.ConfidenceLabel, Score: round1(t.CTS), ScamScore: t.SDS, Flags: strings.Join(flags, ", "),
		})
	}
	return map[string]any{"rows_total": len(trades), "best": rows}, fmt.Sprintf("%d rows from the last scan", len(trades)), nil
}

func (s *Server) advisorTradeRecord(scope advisorScope) (any, string, error) {
	sessions, err := s.authSessionsForScope(nil, scope.userID, scope.characterID, scope.allScope, true)
	if err != nil {
		return nil, "", authScopeStatusError(err)
	}
	history, daily := s.todayJournalEvidence(scope.userID, scope.characterID, scope.allScope, sessions)
	items := make([]engine.TodayItemHistory, 0, len(history))
	for _, h := range history {
		items = append(items, h)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].RealizedISK > items[j].RealizedISK })
	names := s.typeNames(items)
	type row struct {
		Item     string `json:"item"`
		Realized string `json:"realized_profit"`
		Lots     int64  `json:"closed_lots"`
	}
	pick := func(src []engine.TodayItemHistory) []row {
		out := []row{}
		for _, h := range src {
			out = append(out, row{Item: names[h.TypeID], Realized: isk(h.RealizedISK), Lots: h.SellsQty})
		}
		return out
	}
	n := len(items)
	best := items[:int(math.Min(float64(n), 10))]
	worst := []engine.TodayItemHistory{}
	for i := n - 1; i >= 0 && len(worst) < 10; i-- {
		if items[i].RealizedISK < 0 {
			worst = append(worst, items[i])
		}
	}
	sort.Slice(daily, func(i, j int) bool { return daily[i].Date > daily[j].Date })
	recent := []map[string]string{}
	var total30 float64
	for i, d := range daily {
		if i < 30 {
			total30 += d.CombinedISK
		}
		if i < 14 {
			recent = append(recent, map[string]string{"date": d.Date, "pnl": isk(d.CombinedISK)})
		}
	}
	return map[string]any{
		"items_traded":         n,
		"best_items":           pick(best),
		"worst_items":          pick(worst),
		"last_30_trading_days": isk(total30),
		"recent_daily_pnl":     recent,
	}, fmt.Sprintf("%d items in the record", n), nil
}

func (s *Server) typeNames(items []engine.TodayItemHistory) map[int32]string {
	out := map[int32]string{}
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	for _, h := range items {
		name := fmt.Sprintf("type %d", h.TypeID)
		if sdeData != nil {
			if t, ok := sdeData.Types[h.TypeID]; ok && t.Name != "" {
				name = t.Name
			}
		}
		out[h.TypeID] = name
	}
	return out
}

func (s *Server) advisorIndustryBatches(scope advisorScope) (any, string, error) {
	if s.db == nil {
		return nil, "", errors.New("database unavailable")
	}
	projects, err := s.db.ListIndustryProjectsForUser(scope.userID, "", 50)
	if err != nil {
		return nil, "", errors.New("could not list batches")
	}
	type row struct {
		Name              string `json:"name"`
		Status            string `json:"status"`
		Created           string `json:"created"`
		StepsDone         string `json:"steps_done"`
		JobsDone          string `json:"jobs_done"`
		MaterialsToBuy    int    `json:"materials_to_buy"`
		BlueprintsMissing int    `json:"blueprints_missing"`
	}
	rows := []row{}
	for _, p := range projects {
		rows = append(rows, row{
			Name: p.Name, Status: p.Status, Created: p.CreatedAt,
			StepsDone:         fmt.Sprintf("%d/%d", p.TasksDone, p.TasksTotal),
			JobsDone:          fmt.Sprintf("%d/%d", p.JobsDone, p.JobsTotal),
			MaterialsToBuy:    p.MaterialsToBuy,
			BlueprintsMissing: p.BlueprintsMissing,
		})
	}
	return map[string]any{"batches": rows}, fmt.Sprintf("%d batches", len(rows)), nil
}

// --- helpers ---------------------------------------------------------------

func advisorJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return `{"error":"unencodable result"}`
	}
	return string(b)
}

func advisorCompactArgs(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" || raw == "null" {
		return ""
	}
	if len(raw) > 120 {
		return raw[:120] + "…"
	}
	return raw
}

func advisorStrArg(args map[string]any, key string) string {
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

func advisorBoolArg(args map[string]any, key string) bool {
	switch v := args[key].(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(v, "true")
	}
	return false
}

func advisorNumArg(args map[string]any, key string) float64 {
	if v, ok := args[key].(float64); ok {
		return v
	}
	return 0
}

func advisorLimitArg(args map[string]any) int {
	n := int(advisorNumArg(args, "limit"))
	if n <= 0 || n > 40 {
		return advisorMaxToolRows
	}
	return n
}

// isk formats ISK the way pilots read it. Strings rather than numbers keep
// the model from re-deriving (and mangling) magnitudes.
func isk(v float64) string {
	abs := math.Abs(v)
	switch {
	case abs >= 1e12:
		return fmt.Sprintf("%.2fT", v/1e12)
	case abs >= 1e9:
		return fmt.Sprintf("%.2fB", v/1e9)
	case abs >= 1e6:
		return fmt.Sprintf("%.1fM", v/1e6)
	case abs >= 1e3:
		return fmt.Sprintf("%.1fk", v/1e3)
	default:
		return fmt.Sprintf("%.2f", v)
	}
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

// advisorWhere renders a holding's piles as short lines for the model:
// "3 @ Jita IV - Moon 4 [in Cargo of 'Hauler'] (Alt Name)". At most four, then
// a count, because a stack spread over a dozen hangars is a story in itself.
func advisorWhere(locs []engine.CapitalLocation) []string {
	if len(locs) == 0 {
		return nil
	}
	out := []string{}
	for i, l := range locs {
		if i >= 4 {
			out = append(out, fmt.Sprintf("+%d more locations", len(locs)-4))
			break
		}
		line := fmt.Sprintf("%d @ %s", l.Qty, l.LocationName)
		switch {
		case l.ContainerName != "" && l.Flag != "":
			line += fmt.Sprintf(" [in %s of '%s']", l.Flag, l.ContainerName)
		case l.ContainerName != "":
			line += fmt.Sprintf(" [in container '%s']", l.ContainerName)
		case l.Flag != "":
			line += " [" + l.Flag + "]"
		}
		if l.CharacterName != "" {
			line += " (" + l.CharacterName + ")"
		}
		out = append(out, line)
	}
	return out
}
