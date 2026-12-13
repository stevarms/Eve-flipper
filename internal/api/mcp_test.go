package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func mcpPost(t *testing.T, s *Server, token, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.handleMCP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
	}
	return rec, out
}

func TestMCPRefusesWithoutValidToken(t *testing.T) {
	s := &Server{db: openAPITestDB(t)}
	if rec, _ := mcpPost(t, s, "", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: status %d", rec.Code)
	}
	if rec, _ := mcpPost(t, s, "efp_notarealtokennotarealtoken", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad token: status %d", rec.Code)
	}
}

func TestMCPRefusedWhenHosted(t *testing.T) {
	t.Setenv("EVEFLIPPER_HOSTED", "1")
	s := &Server{db: openAPITestDB(t)}
	_, secret, _ := s.db.CreateAccessToken("u1", "x")
	if rec, _ := mcpPost(t, s, secret, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("hosted: status %d", rec.Code)
	}
}

func TestMCPHandshakeListAndCall(t *testing.T) {
	s := &Server{db: openAPITestDB(t), appVersion: "test"}
	_, secret, err := s.db.CreateAccessToken("u1", "Claude Code")
	if err != nil {
		t.Fatal(err)
	}

	_, init := mcpPost(t, s, secret, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`)
	res := init["result"].(map[string]any)
	if res["protocolVersion"] != "2025-03-26" {
		t.Fatalf("protocol = %v", res["protocolVersion"])
	}
	if res["serverInfo"].(map[string]any)["name"] != "eve-flipper" {
		t.Fatalf("serverInfo = %v", res["serverInfo"])
	}

	if rec, _ := mcpPost(t, s, secret, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
		t.Fatalf("notification: %d %q", rec.Code, rec.Body.String())
	}

	_, list := mcpPost(t, s, secret, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools := list["result"].(map[string]any)["tools"].([]any)
	if len(tools) != len(advisorToolDefinitions()) {
		t.Fatalf("tools = %d, advisor has %d", len(tools), len(advisorToolDefinitions()))
	}
	first := tools[0].(map[string]any)
	if first["name"] != "get_capital_review" || first["inputSchema"] == nil {
		t.Fatalf("first tool = %v", first)
	}

	// SDE is not loaded in this server, so the call reports that as a tool
	// error rather than failing the JSON-RPC request.
	_, call := mcpPost(t, s, secret, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_item_market_profile","arguments":{"item_name":"Praxis"}}}`)
	cres := call["result"].(map[string]any)
	if cres["isError"] != true {
		t.Fatalf("call result = %v", cres)
	}

	_, unknown := mcpPost(t, s, secret, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"drop_tables"}}`)
	if unknown["error"] == nil {
		t.Fatalf("unknown tool should be a JSON-RPC error: %v", unknown)
	}

	_, nope := mcpPost(t, s, secret, `{"jsonrpc":"2.0","id":5,"method":"resources/list"}`)
	if e, _ := nope["error"].(map[string]any); e == nil || e["code"].(float64) != -32601 {
		t.Fatalf("unknown method: %v", nope)
	}
}
