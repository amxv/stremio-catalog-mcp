package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMCPStaticToolsDoNotOpenIdleSubscription(t *testing.T) {
	t.Setenv("MCP_API_KEY", "test-only-key")
	t.Setenv("TV_OPEN_ENABLED", "false")
	t.Setenv("TMDB_READ_ACCESS_TOKEN", "")
	t.Setenv("TMDB_API_KEY", "")
	handler := Handler()
	post := func(ctx context.Context, version, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/mcp?key=test-only-key", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Mcp-Protocol-Version", version)
		if version == "2026-07-28" {
			req.Header.Set("Mcp-Method", "subscriptions/listen")
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		return recorder
	}

	t.Run("legacy initialize", func(t *testing.T) {
		const oldProtocol = "2025-11-25"
		init := post(context.Background(), oldProtocol, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
		var handshake struct {
			Result struct {
				ProtocolVersion string `json:"protocolVersion"`
				Capabilities    struct {
					Logging map[string]json.RawMessage `json:"logging"`
					Tools   *struct {
						ListChanged bool `json:"listChanged"`
					} `json:"tools"`
				} `json:"capabilities"`
			} `json:"result"`
		}
		if err := json.Unmarshal(init.Body.Bytes(), &handshake); init.Code != http.StatusOK || err != nil {
			t.Fatalf("initialize failed: HTTP %d, %s (decode: %v)", init.Code, init.Body.String(), err)
		}
		if handshake.Result.ProtocolVersion != oldProtocol || handshake.Result.Capabilities.Logging == nil || handshake.Result.Capabilities.Tools == nil || handshake.Result.Capabilities.Tools.ListChanged {
			t.Fatalf("initialize must preserve the previous protocol and logging, and advertise static tools: %s", init.Body.String())
		}
	})

	t.Run("modern explicit listen", func(t *testing.T) {
		// A modern client may still explicitly ask for a subscription. It must
		// receive an acknowledgement with no granted topics and a final response,
		// without waiting for a disconnect or the platform's function timeout.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			done <- post(ctx, "2026-07-28", `{"jsonrpc":"2.0","id":2,"method":"subscriptions/listen","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"}},"notifications":{"toolsListChanged":true}}}`)
		}()
		select {
		case res := <-done:
			if ctx.Err() != nil {
				t.Fatal("subscriptions/listen did not complete before the deadline")
			}
			if res.Code != http.StatusOK || !strings.HasPrefix(res.Header().Get("Content-Type"), "text/event-stream") {
				t.Fatalf("subscriptions/listen: HTTP %d, %s", res.Code, res.Body.String())
			}
			var acknowledged, completed bool
			for _, line := range strings.Split(res.Body.String(), "\n") {
				data, ok := strings.CutPrefix(line, "data: ")
				if !ok || data == "" {
					continue
				}
				var msg struct {
					ID     int    `json:"id"`
					Method string `json:"method"`
					Params struct {
						Notifications map[string]json.RawMessage `json:"notifications"`
					} `json:"params"`
					Result json.RawMessage `json:"result"`
				}
				if err := json.Unmarshal([]byte(data), &msg); err != nil {
					t.Fatal(err)
				}
				if msg.Method == "notifications/subscriptions/acknowledged" {
					acknowledged = msg.Params.Notifications != nil && len(msg.Params.Notifications) == 0
				}
				if msg.ID == 2 && len(msg.Result) != 0 {
					completed = true
				}
			}
			if !acknowledged || !completed {
				t.Fatalf("expected an empty acknowledgement and final result: %s", res.Body.String())
			}
		case <-ctx.Done():
			t.Fatal("subscriptions/listen held open an idle stream")
		}
	})
}
