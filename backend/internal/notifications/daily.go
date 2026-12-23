package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/trading-platform/backend/internal/database"
)

const (
	StatusAccepted DeliveryStatus = "PROVIDER_ACCEPTED"
	StatusUnknown  DeliveryStatus = "DELIVERY_UNKNOWN"
)

type Preferences struct {
	InApp    bool `json:"inApp"`
	Email    bool `json:"email"`
	WhatsApp bool `json:"whatsapp"`
}

func DailyPreferences(ctx context.Context, db *database.DB, org, user, role string, write *Preferences) (Preferences, error) {
	var p Preferences
	err := db.WithTenantTx(ctx, user, org, role, func(tx pgx.Tx) error {
		if write != nil {
			tag, err := tx.Exec(ctx, `INSERT INTO notification_preferences(organization_id,user_id,event_type,in_app_enabled,email_enabled,whatsapp_enabled,approved_email,approved_phone)
 SELECT $1,id,'DAILY_REPORT',$3,$4,$5,case when $4 then email end,case when $5 then phone_e164 end FROM profiles
 WHERE id=$2 AND is_active AND (NOT $5 OR phone_e164 ~ '^\+[1-9][0-9]{7,14}$')
 ON CONFLICT(organization_id,user_id,event_type) DO UPDATE SET in_app_enabled=$3,email_enabled=$4,whatsapp_enabled=$5,approved_email=excluded.approved_email,approved_phone=excluded.approved_phone`, org, user, write.InApp, write.Email, write.WhatsApp)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return errors.New("profile contact missing")
			}
		}
		err := tx.QueryRow(ctx, `select in_app_enabled,email_enabled,whatsapp_enabled from notification_preferences where organization_id=$1 and user_id=$2 and event_type='DAILY_REPORT'`, org, user).Scan(&p.InApp, &p.Email, &p.WhatsApp)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	return p, err
}

// Schedule the last completed UTC day. Only USDT pairs are combined.
// No network operations run in the execution service.
func Schedule(ctx context.Context, db *database.DB, mode string, now time.Time) error {
	end := now.UTC().Truncate(24 * time.Hour)
	_, err := db.Pool.Exec(ctx, `INSERT INTO notification_logs(organization_id,user_id,channel,event_type,title,body,delivery_status,report_day,report_mode,recipient_role)
 SELECT p.organization_id,p.user_id,ch,'DAILY_REPORT','ApexSync '||$1||' · '||to_char($2::timestamptz AT TIME ZONE 'UTC','YYYY-MM-DD')||' UTC',
 format('USDT pairs · %s confirmation changes · gross realized %s USDT · reported USDT fees %s · other or unknown fee records %s',s.n,s.gross,s.fees,s.other),
 CASE WHEN ch='IN_APP' THEN 'DELIVERED' ELSE 'QUEUED' END,($2::timestamptz AT TIME ZONE 'UTC')::date,$1,r.name
 FROM notification_preferences p JOIN organization_members m ON m.organization_id=p.organization_id AND m.user_id=p.user_id AND m.is_active
 JOIN organizations o ON o.id=m.organization_id AND o.trading_mode=$1 JOIN profiles pr ON pr.id=m.user_id AND pr.is_active
 JOIN roles r ON r.id=m.role_id
 CROSS JOIN LATERAL (SELECT count(*) n,coalesce(sum(f.realized),0) gross,coalesce(sum(f.fee) FILTER(WHERE f.fee_asset='USDT'),0) fees,
 count(*) FILTER(WHERE f.fee_asset IS DISTINCT FROM 'USDT') other FROM execution_confirmations f
 JOIN execution_jobs j ON j.id=f.job_id JOIN client_accounts a ON a.id=f.client_account_id JOIN clients c ON c.id=a.client_id AND c.organization_id=f.organization_id
 WHERE f.organization_id=m.organization_id AND j.trading_mode=$1 AND j.symbol LIKE '%/USDT' AND f.observed_at>=$2 AND f.observed_at<$3
 AND (r.name IN ('master_trader','platform_admin') OR (c.user_id=m.user_id AND c.status='ACTIVE'))) s
 CROSS JOIN unnest(ARRAY['IN_APP','EMAIL','WHATSAPP']) ch
 WHERE p.event_type='DAILY_REPORT' AND CASE ch WHEN 'IN_APP' THEN p.in_app_enabled WHEN 'EMAIL' THEN p.email_enabled AND p.approved_email=pr.email ELSE p.whatsapp_enabled AND p.approved_phone=pr.phone_e164 END
 ON CONFLICT DO NOTHING`, mode, end.Add(-24*time.Hour), end)
	return err
}

// Persist uncertainty before leaving the database. A crash or lost receipt
// requires manual reconciliation, never an automatic duplicate delivery.
func DeliverOne(ctx context.Context, db *database.DB, mode string) error {
	if os.Getenv("APEX_EXTERNAL_DELIVERY") != "true" {
		return nil
	}
	var n Notification
	var recipient string
	err := db.Pool.QueryRow(ctx, `WITH picked AS (
 SELECT l.id,case when l.channel='EMAIL' then pr.email else pr.phone_e164 end recipient
 FROM notification_logs l JOIN notification_preferences p ON p.organization_id=l.organization_id AND p.user_id=l.user_id AND p.event_type=l.event_type
 JOIN organization_members m ON m.organization_id=l.organization_id AND m.user_id=l.user_id AND m.is_active
 JOIN organizations o ON o.id=m.organization_id AND o.trading_mode=$1
 JOIN profiles pr ON pr.id=m.user_id AND pr.is_active JOIN roles r ON r.id=m.role_id AND r.name=l.recipient_role
 WHERE l.report_mode=$1 AND l.event_type='DAILY_REPORT' AND (l.delivery_status='QUEUED' OR (l.delivery_status='RETRY_PENDING' AND l.updated_at<now()-interval '5 minutes'))
 AND l.created_at>=p.updated_at AND ((l.channel='EMAIL' AND p.email_enabled AND p.approved_email=pr.email)
 OR (l.channel='WHATSAPP' AND p.whatsapp_enabled AND p.approved_phone=pr.phone_e164))
 ORDER BY l.created_at LIMIT 1 FOR UPDATE OF l SKIP LOCKED)
 UPDATE notification_logs l SET delivery_status='DELIVERY_UNKNOWN',attempt_count=attempt_count+1,updated_at=now()
 FROM picked WHERE picked.id=l.id RETURNING l.id,l.channel,l.title,l.body,picked.recipient`, mode).Scan(&n.ID, &n.Channel, &n.Title, &n.Body, &recipient)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	status, id := send(ctx, client, n, recipient)
	_, err = db.Pool.Exec(ctx, `update notification_logs set delivery_status=case when $2='RETRY_PENDING' and attempt_count>=3 then 'FAILED' else $2 end,provider_message_id=nullif($3,''),updated_at=now() where id=$1 and delivery_status='DELIVERY_UNKNOWN'`, n.ID, status, id)
	return err
}

func send(ctx context.Context, client *http.Client, n Notification, to string) (DeliveryStatus, string) {
	var endpoint, key string
	var payload map[string]any
	switch n.Channel {
	case ChannelEmail:
		endpoint = "https://api.resend.com/emails"
		key = os.Getenv("RESEND_API_KEY")
		from := os.Getenv("REPORT_EMAIL_FROM")
		if from == "" {
			return StatusFailed, ""
		}
		payload = map[string]any{"from": from, "to": []string{to}, "subject": n.Title, "text": n.Body}
	case ChannelWhatsApp:
		version, phone, template := os.Getenv("WHATSAPP_GRAPH_VERSION"), os.Getenv("WHATSAPP_PHONE_ID"), os.Getenv("WHATSAPP_TEMPLATE")
		if !regexp.MustCompile(`^v[0-9]+\.[0-9]+$`).MatchString(version) || !regexp.MustCompile(`^[0-9]+$`).MatchString(phone) || template == "" {
			return StatusFailed, ""
		}
		endpoint = "https://graph.facebook.com/" + version + "/" + phone + "/messages"
		key = os.Getenv("WHATSAPP_TOKEN")
		payload = map[string]any{"messaging_product": "whatsapp", "to": strings.TrimPrefix(to, "+"), "type": "template", "template": map[string]any{"name": template, "language": map[string]string{"code": os.Getenv("WHATSAPP_LANGUAGE")}, "components": []any{map[string]any{"type": "body", "parameters": []any{map[string]string{"type": "text", "text": n.Title}, map[string]string{"type": "text", "text": n.Body}}}}}}
	default:
		return StatusFailed, ""
	}
	if key == "" || to == "" {
		return StatusFailed, ""
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return StatusFailed, ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return StatusFailed, ""
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	if n.Channel == ChannelEmail {
		req.Header.Set("Idempotency-Key", "apexsync/"+n.ID)
	}
	resp, err := client.Do(req)
	if err != nil {
		return StatusUnknown, ""
	}
	defer resp.Body.Close()
	if resp.StatusCode == 429 {
		return StatusRetryPending, ""
	}
	if resp.StatusCode == 408 || resp.StatusCode == 409 || resp.StatusCode >= 500 {
		return StatusUnknown, ""
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return StatusFailed, ""
	}
	var receipt struct {
		ID       string
		Messages []struct{ ID string }
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&receipt) != nil {
		return StatusUnknown, ""
	}
	id := receipt.ID
	if n.Channel == ChannelWhatsApp {
		if len(receipt.Messages) != 1 {
			return StatusUnknown, ""
		}
		id = receipt.Messages[0].ID
	}
	if id == "" || len(id) > 256 {
		return StatusUnknown, ""
	}
	return StatusAccepted, id
}

func DailyHistory(ctx context.Context, db *database.DB, org, user, role, mode string) ([]Notification, error) {
	var out []Notification
	err := db.WithTenantTx(ctx, user, org, role, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select id,channel,event_type,title,body,delivery_status,created_at from notification_logs where organization_id=$1 and user_id=$2 and report_mode=$3 and recipient_role=$4 order by created_at desc limit 100`, org, user, mode, role)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n Notification
			if err := rows.Scan(&n.ID, &n.Channel, &n.EventType, &n.Title, &n.Body, &n.DeliveryStatus, &n.CreatedAt); err != nil {
				return err
			}
			out = append(out, n)
		}
		return rows.Err()
	})
	return out, err
}
