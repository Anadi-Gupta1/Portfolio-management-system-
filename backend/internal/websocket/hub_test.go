package websocket

import (
	"encoding/json"
	"github.com/trading-platform/backend/internal/config"
	"log/slog"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestScopedFanout(t *testing.T) {
	h := NewHub(&config.Config{CORSAllowedOrigins: []string{"http://localhost:5173"}}, slog.Default())
	for _, origin := range []string{"http://localhost:5173", "https://untrusted.invalid", "http://localhost:51730"} {
		r := httptest.NewRequest("GET", "/ws", nil)
		r.Header.Set("Origin", origin)
		if h.upgrader.CheckOrigin(r) != (origin == "http://localhost:5173") {
			t.Fatal(origin)
		}
	}
	add := func(org, role, id string) *clientConn {
		c := &clientConn{orgID: org, role: role, clientID: id, send: make(chan []byte, 4)}
		h.clients[c] = struct{}{}
		return c
	}
	owner := add("a", "client", "1")
	other := add("a", "client", "2")
	master := add("a", "master_trader", "")
	foreign := add("b", "master_trader", "")
	slow := add("a", "client", "1")
	slow.send = make(chan []byte)
	h.Broadcast("a", "1", "fill", 42)
	h.Broadcast("a", "", "audit", 43)
	if len(owner.send) != 1 || len(master.send) != 2 || len(other.send) != 0 || len(foreign.send) != 0 {
		t.Fatal("incorrect audience")
	}
	var event Event
	if json.Unmarshal(<-owner.send, &event) != nil || event.Type != "fill" || event.ClientID != "1" {
		t.Fatal("wrong event")
	}
}
func TestConcurrentHistory(t *testing.T) {
	h := NewHub(&config.Config{}, slog.Default())
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				h.Broadcast("a", "1", "fill", j)
			}
		}()
	}
	wg.Wait()
	if len(h.history) != 200 || h.seq.Load() != 400 {
		t.Fatal("history bound")
	}
	ids := map[uint64]bool{}
	for _, e := range h.history {
		if ids[e.Seq] {
			t.Fatal("duplicate sequence")
		}
		ids[e.Seq] = true
	}
}
