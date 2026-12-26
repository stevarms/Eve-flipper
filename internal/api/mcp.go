package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// mcp.go — a Model Context Protocol endpoint over the advisor's tools, so an
// agent outside the browser (Claude Code, a local model's MCP client) can
// read the same data the in-app advisor reads.
//
// Transport is MCP's Streamable HTTP in its plain-JSON form: each POST
// carries one JSON-RPC message and gets one JSON reply (or 202 for a
// notification). Nothing here streams, so there is no SSE leg and no
// session id. The tools are read-only.
//
// Access is by personal access token (Authorization: Bearer efp_...), because
// these requests do not carry the browser's signed user cookie. Tokens are
// created in the app and map to that app user; hosted deployments refuse
// both the endpoint and token creation.

const (
	mcpDefaultProtocol = "2025-06-18"
	mcpToolTimeout     = 3 * time.Minute
)

var mcpSupportedProtocols = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
}

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

func mcpInstructions() string {
	return strings.Join([]string{
		"EVE Flipper: the pilot's own EVE Online market, asset and industry data, read live from their install.",
		"- Start with get_capital_review for any question about where ISK is or what to do with it.",
		"- Every number you state should come from a tool result. Judge holdings by return per day on locked capital, not margin %.",
		"- Units with kept_by_pilot / verdict \"kept\" are not for sale. Never advise selling them.",
		"- When advising action on a holding, say where it is (the \"where\" field) and whether some is already on sell orders.",
		"- Some tools read the pilot's last run of a tab (Station Trade, Accumulate, Checklist, Industry suggestions, Hauling); if a result says missing or stale, name the tab to run.",
		"- get_build_suggestions answers \"what should I build?\": sized batches from owned blueprints and materials.",
		"- get_hauling_routes ranks trips between hubs by ISK per hour, with a shopping list for each.",
		"- get_eve_news lists items named in recent patch notes and dev blogs. Its effects are guesses; present them as a watchlist, not buy advice.",
		"- get_net_worth for totals by character and corp, including corp wallets the capital review leaves out.",
		"- get_industry_jobs and get_pi_colonies show running and stalled income; call them before advising where to put ISK.",
		"- get_skills_summary gives slot and colony capacity per character; compare it with jobs and colonies to find idle capacity.",
		"- get_lp_balances lists LP; value it with the LP Store tab.",
		"- These tools are read-only: give the pilot in-game steps (item, quantity, price, where).",
	}, "\n")
}

// mcpTools converts the advisor's OpenAI-style function definitions into
// MCP tool descriptors, so both surfaces always offer the same set.
func mcpTools() []map[string]any {
	defs := advisorToolDefinitions()
	out := make([]map[string]any, 0, len(defs))
	for _, d := range defs {
		fn, _ := d["function"].(map[string]any)
		if fn == nil {
			continue
		}
		out = append(out, map[string]any{
			"name":        fn["name"],
			"description": fn["description"],
			"inputSchema": fn["parameters"],
			"annotations": map[string]any{"readOnlyHint": true, "openWorldHint": false},
		})
	}
	return out
}

func bearerToken(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if s.isHostedDeployment() {
		writeError(w, http.StatusNotFound, "not available")
		return
	}
	if r.Method != http.MethodPost {
		// No server-initiated stream: tell clients to stick to POST.
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	token := bearerToken(r)
	if token == "" {
		writeError(w, http.StatusUnauthorized, "missing access token: create one in EVE Flipper (Advisor → Connect Claude Code) and send it as Authorization: Bearer <token>")
		return
	}
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "database not ready")
		return
	}
	userID, err := s.db.ResolveAccessToken(token)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "token lookup failed")
		return
	}
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unknown or revoked access token")
		return
	}

	var req mcpRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeMCP(w, mcpResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &mcpError{Code: -32700, Message: "parse error"}})
		return
	}
	// A notification (no id) gets no reply body.
	if len(req.ID) == 0 || string(req.ID) == "null" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	result, rpcErr := s.mcpDispatch(r.Context(), userID, req)
	resp := mcpResponse{JSONRPC: "2.0", ID: req.ID}
	if rpcErr != nil {
		resp.Error = rpcErr
	} else {
		resp.Result = result
	}
	writeMCP(w, resp)
}

func writeMCP(w http.ResponseWriter, resp mcpResponse) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) mcpDispatch(ctx context.Context, userID string, req mcpRequest) (any, *mcpError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := mcpDefaultProtocol
		if mcpSupportedProtocols[p.ProtocolVersion] {
			version = p.ProtocolVersion
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "eve-flipper", "version": s.appVersion},
			"instructions":    mcpInstructions(),
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": mcpTools()}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || strings.TrimSpace(p.Name) == "" {
			return nil, &mcpError{Code: -32602, Message: "tools/call needs a tool name"}
		}
		if !mcpKnownTool(p.Name) {
			return nil, &mcpError{Code: -32602, Message: "unknown tool " + p.Name}
		}
		if !s.isReady() {
			return mcpText("EVE Flipper is still loading its static data; try again in a minute.", true), nil
		}
		ctx, cancel := context.WithTimeout(ctx, mcpToolTimeout)
		defer cancel()
		var args map[string]any
		if len(p.Arguments) > 0 && string(p.Arguments) != "null" {
			_ = json.Unmarshal(p.Arguments, &args)
		}
		scope := advisorScope{userID: userID, allScope: true}
		result, _, err := s.advisorDispatch(ctx, scope, p.Name, args)
		if err != nil {
			return mcpText(err.Error(), true), nil
		}
		return mcpText(advisorJSON(result), false), nil
	default:
		return nil, &mcpError{Code: -32601, Message: "method not found: " + req.Method}
	}
}

func mcpKnownTool(name string) bool {
	for _, t := range mcpTools() {
		if t["name"] == name {
			return true
		}
	}
	return false
}

func mcpText(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

// --- token management (browser session) -----------------------------------

func (s *Server) handleAuthAccessTokensList(w http.ResponseWriter, r *http.Request) {
	if s.isHostedDeployment() {
		writeError(w, http.StatusNotFound, "not available")
		return
	}
	userID := userIDFromRequest(r)
	tokens, err := s.db.ListAccessTokens(userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]any{"tokens": tokens})
}

func (s *Server) handleAuthAccessTokensCreate(w http.ResponseWriter, r *http.Request) {
	if s.isHostedDeployment() {
		writeError(w, http.StatusNotFound, "not available")
		return
	}
	userID := userIDFromRequest(r)
	if s.sessions == nil || len(s.sessions.ListForUser(userID)) == 0 {
		writeError(w, http.StatusUnauthorized, "sign in with an EVE character first")
		return
	}
	if s.sso == nil {
		writeError(w, http.StatusServiceUnavailable, "EVE SSO is not configured, so a token cannot be confirmed")
		return
	}
	// The token is made only after an EVE sign-in confirms it: see
	// mcp_token_confirm.go.
	req := decodeMintTokenRequest(r)
	writeJSON(w, map[string]any{"confirm_url": s.startMintTokenConfirmation(userID, req.Name, req.Desktop)})
}

func (s *Server) handleAuthAccessTokensDelete(w http.ResponseWriter, r *http.Request) {
	if s.isHostedDeployment() {
		writeError(w, http.StatusNotFound, "not available")
		return
	}
	userID := userIDFromRequest(r)
	ok, err := s.db.DeleteAccessToken(userID, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "token not found")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}
