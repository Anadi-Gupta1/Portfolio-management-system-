package repository

import (
	"context"
	"encoding/base64"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/database"
	"github.com/trading-platform/backend/internal/listener"
	"github.com/trading-platform/backend/internal/middleware"
	"github.com/trading-platform/backend/internal/notifications"
	"github.com/trading-platform/backend/internal/security"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// Use a fresh local database for each run. This test commits queue claims.
func TestDurableRecovery(t *testing.T) {
	if !strings.HasPrefix(os.Getenv("APEX_TEST_DB"), "apex_") || os.Getenv("PGDATABASE") != os.Getenv("APEX_TEST_DB") || !strings.HasPrefix(os.Getenv("PGHOST"), "/") {
		t.Skip("requires disposable local PostgreSQL")
	}
	ctx := context.Background()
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
	org, master, client := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec("insert into organizations(id,name,slug,trading_mode) values($1,'fixture',$2,'PAPER')", org, org)
	for role, user := range map[string]string{"master_trader": master, "client": client} {
		exec("insert into profiles(id,email,full_name) values($1,$2,'fixture')", user, user+"@example.invalid")
		exec("insert into organization_members(organization_id,user_id,role_id) select $1,$2,id from roles where name=$3", org, user, role)
	}
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"id":"` + master + `"}`)) }))
	defer auth.Close()
	cfg := &config.Config{TradingMode: config.ModePaper, AuthURL: auth.URL, AuthKey: "fixture"}
	login := func(aal, tenant string) error {
		tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": master, "iss": auth.URL + "/auth/v1", "exp": time.Now().Add(time.Minute).Unix(), "role": "authenticated", "aal": aal})
		token, err := tok.SignedString([]byte("fixture"))
		check(err)
		_, err = middleware.Session(ctx, cfg, db, token, tenant)
		return err
	}
	check(login("aal2", org))
	if login("aal1", org) == nil || login("aal2", uuid.NewString()) == nil {
		t.Fatal("unauthorized session")
	}
	enc, err := security.NewEnvelopeEncryptor(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	check(err)
	repo := NewPostgresRepository(db, enc)
	payload := security.CredentialPayload{APIKey: "fixture-only", APISecret: "fixture"}
	connection, _, err := repo.SaveMasterConnection(ctx, org, master, "master_trader", "shark", payload, "READ_ONLY", false, "ON_FILL")
	check(err)
	_, _, err = repo.LoadMasterCredentials(ctx, org, master, "master_trader")
	check(err)
	one := decimal.NewFromInt(1)
	account, err := repo.CreateClientWithAccount(ctx, CreateClientInput{OrgID: org, ActorUserID: master, ActorRole: "master_trader", ClientCode: "fixture", DisplayName: "test", Email: client + "@example.invalid", ExchangeCode: "shark", SizingMode: "MASTER_MULTIPLIER", MasterMultiplier: one, MaxQtyPerTrade: one, MaxOrderValue: decimal.NewFromInt(100), MaxLeverage: 1})
	check(err)
	id := account.AccountID
	if _, err := repo.SaveEncryptedCredentials(ctx, org, client, "client", id, "shark", payload, "READ_TRADE", true, one, true); err == nil {
		t.Fatal("rotation without active key")
	}

	_, err = repo.SaveEncryptedCredentials(ctx, org, client, "client", id, "shark", payload, "READ_TRADE", true, decimal.NewFromInt(100), false)
	check(err)
	if _, err := repo.SaveEncryptedCredentials(ctx, org, master, "master_trader", id, "shark", payload, "READ_TRADE", true, one, true); err == nil {
		t.Fatal("operator replaced client key")
	}
	if err := repo.SaveRefresh(ctx, org, master, id, 77, "CONNECTED", "READ_TRADE", true, one, decimal.Zero, true); err == nil {
		t.Fatal("stale revision")
	}
	limits := Limits{Quantity: one, Value: decimal.NewFromInt(100), Loss: one, Leverage: 1, Buy: true, Spot: true}
	check(repo.SetLimits(ctx, org, client, "client", id, limits))
	limits.Sell = true
	if repo.SetLimits(ctx, org, master, "master_trader", id, limits) == nil {
		t.Fatal("operator widened permission")
	}
	limits.Sell = false
	limits.Value = decimal.NewFromInt(50)
	check(repo.SetLimits(ctx, org, master, "master_trader", id, limits))
	key, _, err := repo.LoadDecryptedCredentials(ctx, org, master, "master_trader", id)
	check(err)
	if key.Revision != 1 {
		t.Fatal("revision")
	}
	enabled, err := repo.Participation(ctx, org, master, "master_trader", id, true)
	check(err)
	if enabled {
		t.Fatal("operator gave consent")
	}
	_, err = repo.Participation(ctx, org, client, "client", id, true)
	check(err)
	job := PersistedJobSpec{JobID: uuid.NewString(), AccountID: id, ClientOrderID: uuid.NewString(), Qty: one}
	event := uuid.NewString()
	evt := listener.DetectedMasterEvent{OrganizationID: org, MasterConnectionID: connection, DedupKey: event, EventType: "orderFilled", ExchangeCode: "shark", ExchangeOrderID: "fixture", Symbol: "BTC/USDT", MarketType: "SPOT", Side: "BUY", OrderType: "LIMIT", LimitPrice: &one, OrderStatus: "FILLED", TotalQty: one, FilledQty: one, AvgFillPrice: one, CopyPolicy: listener.PolicyOnFill, SourceChannel: "SOCKET_IO", DetectedAt: time.Now()}
	for i := 0; i < 2; i++ {
		dispatch, err := repo.ComputeDeltaAndPersistMasterEvent(ctx, &evt)
		check(err)
		if dispatch != (i == 0) {
			t.Fatal("event replay")
		}
	}
	pending, err := repo.ListPendingMasterEventsForRecovery(ctx, "PAPER")
	check(err)
	if len(pending) != 1 {
		t.Fatal("pending event")
	}
	check(repo.SaveRefresh(ctx, org, master, id, 1, "CONNECTED", "READ_TRADE", true, decimal.NewFromInt(100), decimal.Zero, true))
	if repo.SaveRefresh(ctx, org, master, id, 2, "CONNECTED", "READ_TRADE", true, one, decimal.Zero, true) == nil {
		t.Fatal("stale refresh")
	}

	for i := 0; i < 2; i++ {
		_, _, err = repo.PersistCopyCommandAndJobs(ctx, org, master, "master_trader", uuid.NewString(), event, "PAPER", "shark", "SPOT", "BTC/USDT", "BUY", "LIMIT", one, &one, "fixture", []PersistedJobSpec{job})
		check(err)
	}
	jobs, err := repo.ClaimQueuedExecutionJobs(ctx, "worker", "PAPER", 10)
	check(err)
	if len(jobs) != 1 {
		t.Fatal(len(jobs))
	}
	j := jobs[0]
	if repo.BeginSubmission(ctx, j, master, "PAPER", 2) == nil {
		t.Fatal("revision mismatch")
	}
	_, err = repo.Participation(ctx, org, client, "client", id, false)
	check(err)
	if repo.BeginSubmission(ctx, j, master, "PAPER", 1) == nil {
		t.Fatal("revocation ignored")
	}
	_, err = repo.Participation(ctx, org, client, "client", id, true)
	check(err)
	check(repo.BeginSubmission(ctx, j, master, "PAPER", 1))
	if repo.BeginSubmission(ctx, j, master, "PAPER", 1) == nil {
		t.Fatal("duplicate attempt")
	}
	exec("update execution_jobs set lease_expires_at=now()-interval '1 minute' where id=$1", job.JobID)
	repo = NewPostgresRepository(db, enc)
	jobs, err = repo.ClaimQueuedExecutionJobs(ctx, "worker2", "PAPER", 10)
	check(err)
	if len(jobs) != 0 {
		t.Fatal("blind replay")
	}
	jobs, err = repo.ClaimExpiredOrReconcilableJobs(ctx, "worker2", "PAPER", 10)
	check(err)
	if len(jobs) != 1 {
		t.Fatal("missing recovery")
	}
	complete := func(j ClaimedExecutionJob) error {
		return repo.UpdateExecutionJobLifecycle(ctx, org, master, j.ID, "FILLED", "fixture", one, one, decimal.Zero, decimal.Zero, "", "", "", nil, nil, j.LeaseExpiresAt, nil, "USDT")
	}
	if complete(j) == nil {
		t.Fatal("stale update")
	}
	check(complete(jobs[0]))
	books, err := NewPostgresRepository(db, enc).LatestBooks(ctx, org, master, "PAPER")
	check(err)
	if len(books) != 1 || !decimal.RequireFromString(books[0].Quantity).Equal(one) {
		t.Fatal("book restoration")
	}

	var count int
	check(pool.QueryRow(ctx, "select count(*) from execution_confirmations where job_id=$1 and quantity=1 and signed_position=1", j.ID).Scan(&count))
	if count != 1 {
		t.Fatal("missing confirmation")
	}
	for _, test := range []struct {
		clientID string
		expected int
	}{{account.ClientID, 1}, {uuid.NewString(), 0}} {
		rows, err := Report(ctx, db, org, client, "client", test.clientID, "PAPER", time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
		check(err)
		if len(rows) != test.expected {
			t.Fatal("report scope", len(rows))
		}
	}
	for _, group := range []string{"client", "coin", "master"} {
		for _, period := range []string{"hour", "day", "week", "month"} {
			rows, err := GroupedReport(ctx, db, org, client, "client", account.ClientID, "PAPER", time.Now().Add(-time.Hour), time.Now().Add(time.Hour), ReportOptions{Group: group, Period: period})
			check(err)
			if len(rows) != 1 || rows[0].Period == "" || (group == "master" && rows[0].Master == "") {
				t.Fatal("missing period", group, period)
			}
		}
	}
	for _, tc := range []struct {
		owner  string
		until  time.Time
		symbol string
	}{{uuid.NewString(), time.Now(), ""}, {account.ClientID, time.Now().Add(-time.Minute), ""}, {account.ClientID, time.Now(), "FAKE"}} {
		rows, err := GroupedReport(ctx, db, org, client, "client", tc.owner, "PAPER", time.Now().Add(-time.Hour), tc.until, ReportOptions{Group: "coin", Symbol: tc.symbol})
		check(err)
		if len(rows) != 0 {
			t.Fatal("unexpected report rows")
		}
	}
	for _, mode := range []string{"DEMO", "LIVE"} {
		rows, err := Report(ctx, db, org, master, "master_trader", "", mode, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
		check(err)
		if len(rows) != 0 {
			t.Fatal("mode isolation", mode)
		}
	}
	for _, options := range []ReportOptions{{Period: "minute"}, {Group: "unknown"}} {
		if _, err := GroupedReport(ctx, db, org, master, "master_trader", "", "PAPER", time.Now().Add(-time.Hour), time.Now(), options); err == nil {
			t.Fatal("invalid options")
		}
	}
	_, err = notifications.DailyPreferences(ctx, db, org, client, "client", &notifications.Preferences{InApp: true, Email: true})
	check(err)
	for i := 0; i < 2; i++ {
		check(notifications.Schedule(ctx, db, "PAPER", time.Now().UTC().Add(24*time.Hour)))
	}
	history, err := notifications.DailyHistory(ctx, db, org, client, "client", "PAPER")
	check(err)
	if len(history) != 2 {
		t.Fatal("duplicate or missing scheduled report", len(history))
	}
	t.Setenv("APEX_EXTERNAL_DELIVERY", "false")
	check(notifications.DeliverOne(ctx, db, "PAPER"))
}
