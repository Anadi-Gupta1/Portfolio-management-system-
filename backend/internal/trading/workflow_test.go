package trading

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/database"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/listener"
	"github.com/trading-platform/backend/internal/notifications"
	"github.com/trading-platform/backend/internal/repository"
	"github.com/trading-platform/backend/internal/security"
	"github.com/trading-platform/backend/internal/websocket"
)

// Typed Shark events enter through the actual listener parser. No exchange
// networking is required. Clients use the PAPER adapter, including a lost ACK.
func TestExchangeWorkflow(t *testing.T) {
	if !strings.HasPrefix(os.Getenv("APEX_FLOW_DB"), "apex_") || os.Getenv("PGDATABASE") != os.Getenv("APEX_FLOW_DB") || !strings.HasPrefix(os.Getenv("PGHOST"), "/") {
		t.Skip("requires isolated local PostgreSQL")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pool, err := pgxpool.New(ctx, "")
	check(err)
	defer pool.Close()
	db := &database.DB{Pool: pool}
	exec := func(sql string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, sql, args...); check(err) }
	org := uuid.NewString()
	exec("insert into organizations(id,name,slug,trading_mode) values($1,'fixture',$2,'PAPER')", org, org)
	member := func(role string) string {
		id := uuid.NewString()
		exec("insert into profiles(id,email,full_name) values($1,$2,'fixture')", id, id+"@example.invalid")
		exec("insert into organization_members(organization_id,user_id,role_id) select $1,$2,id from roles where name=$3", org, id, role)
		return id
	}
	master := member("master_trader")
	enc, err := security.NewEnvelopeEncryptor(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	check(err)
	repo := repository.NewPostgresRepository(db, enc)
	payload := security.CredentialPayload{APIKey: "fixture-only", APISecret: "fixture"}
	conn, _, err := repo.SaveMasterConnection(ctx, org, master, "master_trader", "shark", payload, "READ_ONLY", false, "ON_FILL")
	check(err)
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("[]")) }))
	defer local.Close()
	adapter := exchanges.NewSharkAdapter(local.URL, time.Second)
	cfg := &config.Config{TradingMode: config.ModePaper, WorkerPoolSize: 4, MaxConcurrencyPerExch: 4, ExecutionTimeout: 2 * time.Second, SharkBaseURL: local.URL, SharkTimeout: time.Second}
	reg := exchanges.NewRegistry()
	mock := exchanges.NewMockAdapter("shark", "fixture")
	mock.SetFailureMode("client-1", exchanges.MockTimeout)
	reg.Register(mock)
	start := func() *Service {
		logger := slog.Default()
		s := NewService(cfg, logger, reg, websocket.NewHub(cfg, logger), notifications.NewService(logger))
		s.SetListenerManager(nil)
		s.SetPersistence(repo, enc)
		check(s.RestoreFromDatabase(ctx))
		return s
	}
	svc := start()
	for i := 0; i < 3; i++ {
		user := member("client")
		name := fmt.Sprintf("client-%d", i)
		a, err := svc.CreateClient(ctx, org, master, "master_trader", AddClientRequest{ClientCode: name, DisplayName: name, Email: user + "@example.invalid", ExchangeCode: "shark", AccountLabel: name})
		check(err)
		_, err = svc.ConnectClientAPI(ctx, org, user, "client", a.ID, ConnectAPIRequest{ExchangeCode: "shark", APIKey: name, APISecret: "fixture"})
		check(err)
		if i == 2 {
			if svc.SyncAccountNow(ctx, org, user, "client", "other", a.ID) {
				t.Fatal("foreign refresh")
			}
			if !svc.SyncAccountNow(ctx, org, user, "client", a.ClientID, a.ID) {
				t.Fatal("owner refresh")
			}
			_, err = svc.ConnectClientAPI(ctx, org, user, "client", a.ID, ConnectAPIRequest{ExchangeCode: "shark", APIKey: "replacement", APISecret: "fixture", Rotate: true})
			check(err)
			key, _, err := repo.LoadDecryptedCredentials(ctx, org, master, "master_trader", a.ID)
			check(err)
			if key.Revision != 2 || key.APIKey != "replacement" {
				t.Fatal("rotation")
			}
		}
		if i < 2 {
			_, err = svc.ToggleAutomatedTrading(org, user, "client", a.ClientID, a.ID, true)
			check(err)
		}
	}
	svc.StartWorkers(ctx)
	defer svc.StopWorkers()
	defer cancel()
	l := listener.NewSharkMasterListener(adapter, "ws://127.0.0.1:1", slog.Default(), svc.HandleDetectedMasterEvent)
	l.SetDurableStore(repo)
	offline, stop := context.WithCancel(ctx)
	stop()
	l.Start(offline, org, conn, exchanges.Credentials{}, listener.PolicyOnFill)
	defer l.Stop()
	event := func(id, side string, reduce bool) {
		frame := []byte(fmt.Sprintf(`{"orderId":"%s","symbol":"BTCUSDT","marketType":"FUTURES","side":"%s","type":"LIMIT","price":"90000","avgPrice":"90000","quantity":"0.01","executedQty":"0.01","reduceOnly":%t,"status":"FILLED"}`, id, side, reduce))
		if !l.ProcessTypedEventJSON(ctx, listener.EventOrderFilled, frame, "SOCKET_IO") {
			t.Fatal(l.Status().LastError)
		}
		if l.ProcessTypedEventJSON(ctx, listener.EventOrderFilled, frame, "SOCKET_IO") {
			t.Fatal("duplicate event")
		}
	}
	wait := func(n int) {
		t.Helper()
		for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); {
			results := svc.ListExecutions(org, "master_trader", "")
			confirmed := 0
			for _, r := range results {
				if r.Status == "FILLED" {
					confirmed++
				}
			}
			if confirmed == n && len(results) == n {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("expected %d fills, got %v", n, svc.ListExecutions(org, "master_trader", ""))
	}
	event("entry", "BUY", false)
	wait(2)
	if len(start().ListPositions(org, "master_trader", "")) != 2 {
		t.Fatal("restart lost positions")
	}
	event("exit", "SELL", true)
	wait(4)
	if len(start().ListPositions(org, "master_trader", "")) != 0 {
		t.Fatal("exit left exposure")
	}
	rows, err := repository.Report(ctx, db, org, master, "master_trader", "", "PAPER", time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	check(err)
	if len(rows) != 2 || rows[0].Confirmations != 2 || rows[1].Confirmations != 2 {
		t.Fatal(rows)
	}
	var attempts int
	check(pool.QueryRow(ctx, "select count(*) from execution_attempts where organization_id=$1", org).Scan(&attempts))
	if attempts != 4 {
		t.Fatalf("expected 4 attempts, got %d", attempts)
	}
}
