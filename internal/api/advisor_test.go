package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeAdvisorProvider answers the first call with a tool call and the second
// with a final answer, recording what it was sent each time.
func fakeAdvisorProvider(t *testing.T) (*httptest.Server, *[]map[string]any) {
	t.Helper()
	var mu sync.Mutex
	var calls []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		mu.Lock()
		calls = append(calls, body)
		n := len(calls)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_, _ = w.Write([]byte(`{"model":"fake","choices":[{"message":{"content":null,"tool_calls":[
				{"id":"c1","type":"function","function":{"name":"get_item_market_profile","arguments":"{\"item_name\":\"Praxis\"}"}}
			]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"model":"fake","choices":[{"message":{"content":"Sell the Praxis."}}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestAdvisorToolLoopRunsToolThenAnswers(t *testing.T) {
	srv, calls := fakeAdvisorProvider(t)
	s := &Server{}
	target := stationAIProviderTarget{ChatURL: srv.URL, ChatTimeout: 5 * time.Second}

	var events []advisorToolEvent
	ans, err := s.runAdvisor(context.Background(),
		advisorChatRequest{Model: "fake", UserMessage: "what about my praxis?", MaxTokens: 100},
		target, advisorScope{userID: "u"},
		func(ev advisorToolEvent) { events = append(events, ev) })
	if err != nil {
		t.Fatalf("runAdvisor: %v", err)
	}
	if ans.Content != "Sell the Praxis." || ans.Model != "fake" {
		t.Fatalf("answer = %+v", ans)
	}
	if len(ans.ToolsUsed) != 1 || ans.ToolsUsed[0] != "get_item_market_profile" {
		t.Fatalf("tools used = %v", ans.ToolsUsed)
	}
	if len(events) != 1 || events[0].Name != "get_item_market_profile" || !strings.HasPrefix(events[0].Summary, "failed:") {
		t.Fatalf("events = %+v", events)
	}

	if len(*calls) != 2 {
		t.Fatalf("provider calls = %d", len(*calls))
	}
	if _, ok := (*calls)[0]["tools"]; !ok {
		t.Fatalf("first call offered no tools")
	}
	// The second call must carry the assistant tool call and the tool result
	// keyed to it, or providers reject the conversation.
	msgs := (*calls)[1]["messages"].([]any)
	last := msgs[len(msgs)-1].(map[string]any)
	if last["role"] != "tool" || last["tool_call_id"] != "c1" {
		t.Fatalf("last message = %v", last)
	}
	if !strings.Contains(last["content"].(string), "error") {
		t.Fatalf("tool content should report the error, got %v", last["content"])
	}
	prev := msgs[len(msgs)-2].(map[string]any)
	if prev["role"] != "assistant" || prev["tool_calls"] == nil {
		t.Fatalf("assistant tool-call message missing: %v", prev)
	}
}

func TestAdvisorStopsOfferingToolsOnLastRound(t *testing.T) {
	var mu sync.Mutex
	var offered []bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, has := body["tools"]
		mu.Lock()
		offered = append(offered, has)
		mu.Unlock()
		if has {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"","tool_calls":[{"id":"x","function":{"name":"nope","arguments":"{}"}}]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"done"}}]}`))
	}))
	defer srv.Close()

	s := &Server{}
	ans, err := s.runAdvisor(context.Background(),
		advisorChatRequest{Model: "m", UserMessage: "hi"},
		stationAIProviderTarget{ChatURL: srv.URL, ChatTimeout: 5 * time.Second},
		advisorScope{userID: "u"}, func(advisorToolEvent) {})
	if err != nil {
		t.Fatalf("runAdvisor: %v", err)
	}
	if ans.Content != "done" {
		t.Fatalf("answer = %q", ans.Content)
	}
	if len(offered) != advisorMaxRounds || offered[len(offered)-1] {
		t.Fatalf("offered = %v", offered)
	}
}

func TestAdvisorToolDefinitionsAreDispatchable(t *testing.T) {
	s := &Server{}
	for _, def := range advisorToolDefinitions() {
		name := def["function"].(map[string]any)["name"].(string)
		_, _, err := s.advisorDispatch(context.Background(), advisorScope{userID: "u"}, name, map[string]any{})
		if err != nil && strings.Contains(err.Error(), "unknown tool") {
			t.Fatalf("tool %s is defined but not dispatched", name)
		}
	}
}
