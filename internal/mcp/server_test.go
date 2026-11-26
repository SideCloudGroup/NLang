package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SideCloudGroup/NLang/app/model"
)

type testDictionary struct {
	dictionary
	updated updateInput
}

func (d *testDictionary) Segment(_ context.Context, text string) (model.SegmentResult, error) {
	pairs := []model.SegmentPair{{Token: text, Values: []string{"你"}}}
	return model.SegmentResult{Candidates: []model.SegmentCandidate{{Pairs: pairs}}}, nil
}

func (d *testDictionary) Update(_ context.Context, id int64, abbr, value string) (model.Entry, error) {
	d.updated = updateInput{ID: id, Abbr: abbr, Value: value}
	return model.Entry{ID: id, Abbr: abbr, Value: value}, nil
}

func TestHTTPToolPermissions(t *testing.T) {
	store := new(testDictionary)
	tokenActive := true
	handler := NewHandler(store, func(r *http.Request) bool {
		return tokenActive && r.Header.Get("Authorization") == "Bearer test-token"
	})
	post := func(message string, signedIn bool, wantStatus int) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(message))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-11-25")
		if signedIn {
			req.Header.Set("Authorization", "Bearer test-token")
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != wantStatus {
			t.Fatalf("HTTP %d, want %d: %s", response.Code, wantStatus, response.Body.String())
		}
		return response.Body.String()
	}
	body := post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","clientInfo":{"name":"test","version":"1"},"capabilities":{}}}`, false, 200)
	if !strings.Contains(body, `"serverInfo"`) {
		t.Fatalf("initialize failed: %s", body)
	}
	post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, false, 202)
	body = post(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"segment","arguments":{"text":"n"}}}`, false, 200)
	if !strings.Contains(body, `"structuredContent"`) || !strings.Contains(body, `"values":["你"]`) {
		t.Fatalf("public segment failed: %s", body)
	}

	for _, signedIn := range []bool{false, true} {
		body = post(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`, signedIn, 200)
		var listing struct {
			Result struct {
				Tools []struct{ Name string }
			}
		}
		if err := json.Unmarshal([]byte(body), &listing); err != nil {
			t.Fatal(err)
		}
		names := make(map[string]bool)
		for _, tool := range listing.Result.Tools {
			names[tool.Name] = true
		}
		if !names["lookup"] || !names["segment"] || names["create_entry"] != signedIn || names["update_entry"] != signedIn || names["delete_entry"] != signedIn {
			t.Fatalf("signedIn=%v: unexpected tool list %v", signedIn, names)
		}
	}

	const update = `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"update_entry","arguments":{"id":7,"abbr":"n","value":"你"}}}`
	body = post(update, false, 200)
	if !strings.Contains(body, `"error"`) || store.updated.ID != 0 {
		t.Fatalf("public mutation was not rejected: %s", body)
	}
	body = post(update, true, 200)
	if !strings.Contains(body, `"structuredContent"`) || store.updated.ID != 7 || store.updated.Abbr != "n" || store.updated.Value != "你" {
		t.Fatalf("authenticated update failed: %s", body)
	}
	tokenActive = false
	post(update, true, 401)
}
