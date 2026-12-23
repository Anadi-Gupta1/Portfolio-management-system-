package trading

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type PnLReportFilter struct {
	ClientID        string
	ExchangeCode    string
	Symbol          string
	MasterTradeID   string
	StrategyGroupID string
	Granularity     string // hour | day | week | month
	Timezone        string
	From            *time.Time
	To              *time.Time
}

type PnLPeriodRow struct {
	Period      string          `json:"period"`
	Fills       int             `json:"fills"`
	GrossProfit decimal.Decimal `json:"gross_profit"`
	GrossLoss   decimal.Decimal `json:"gross_loss"`
	NetPnL      decimal.Decimal `json:"net_pnl"`
	Fees        decimal.Decimal `json:"fees"`
}

type PnLClientSummary struct {
	AccountID   string          `json:"account_id"`
	ClientName  string          `json:"client_name"`
	Exchange    string          `json:"exchange"`
	Fills       int             `json:"fills"`
	RealizedPnL decimal.Decimal `json:"realized_pnl"`
	Fees        decimal.Decimal `json:"fees"`
}

type PnLCoinSummary struct {
	Symbol      string          `json:"symbol"`
	Fills       int             `json:"fills"`
	RealizedPnL decimal.Decimal `json:"realized_pnl"`
	Fees        decimal.Decimal `json:"fees"`
}

type PnLReport struct {
	Timezone       string             `json:"timezone"`
	Granularity    string             `json:"granularity"`
	TotalFills     int                `json:"total_fills"`
	GrossProfit    decimal.Decimal    `json:"gross_profit"`
	GrossLoss      decimal.Decimal    `json:"gross_loss"`
	NetRealizedPnL decimal.Decimal    `json:"net_realized_pnl"`
	UnrealizedPnL  decimal.Decimal    `json:"unrealized_pnl"`
	TotalFees      decimal.Decimal    `json:"total_fees"`
	OpenExposure   decimal.Decimal    `json:"open_exposure"`
	BestClient     string             `json:"best_client,omitempty"`
	WorstClient    string             `json:"worst_client,omitempty"`
	TopCoin        string             `json:"top_coin,omitempty"`
	Periods        []PnLPeriodRow     `json:"periods"`
	ByClient       []PnLClientSummary `json:"by_client"`
	ByCoin         []PnLCoinSummary   `json:"by_coin"`
}

// GeneratePnLReport computes time-range and grouped P&L summaries from confirmed fills and open positions.
func (s *Service) GeneratePnLReport(orgID, role, clientID string, f PnLReportFilter) PnLReport {
	tz := f.Timezone
	if tz == "" {
		tz = s.cfg.DefaultReportTimezone
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
		tz = "UTC"
	}
	gran := strings.ToLower(f.Granularity)
	if gran == "" {
		gran = "day"
	}

	s.mu.RLock()
	accts := make(map[string]*ClientAccount, len(s.accounts))
	for k, a := range s.accounts {
		if a.OrganizationID == orgID {
			if role == "client" && a.ClientID != clientID {
				continue
			}
			accts[k] = a
		}
	}
	execs := make([]*executionCopy, 0, len(s.executions))
	for _, e := range s.executions {
		if _, ok := accts[e.AccountID]; ok {
			execs = append(execs, &executionCopy{
				AccountID:     e.AccountID,
				ClientName:    e.ClientName,
				ExchangeCode:  e.ExchangeCode,
				MasterTradeID: e.MasterTradeID,
				Symbol:        e.Symbol,
				Status:        string(e.Status),
				FilledQty:     e.FilledQuantity,
				AvgFillPrice:  e.AvgFillPrice,
				FeeAmount:     e.FeeAmount,
				FillTime:      e.FillTime,
			})
		}
	}
	positions := make([]*ManagedPosition, 0, len(s.positions))
	for _, p := range s.positions {
		if _, ok := accts[p.AccountID]; ok && p.Status == "OPEN" {
			positions = append(positions, p)
		}
	}
	s.mu.RUnlock()

	report := PnLReport{
		Timezone:    tz,
		Granularity: gran,
	}

	periodMap := make(map[string]*PnLPeriodRow)
	clientMap := make(map[string]*PnLClientSummary)
	coinMap := make(map[string]*PnLCoinSummary)

	for _, a := range accts {
		if f.ClientID != "" && a.ClientID != f.ClientID {
			continue
		}
		if f.ExchangeCode != "" && !strings.EqualFold(a.ExchangeCode, f.ExchangeCode) {
			continue
		}
		cs := &PnLClientSummary{
			AccountID:   a.ID,
			ClientName:  a.ClientName,
			Exchange:    a.ExchangeCode,
			RealizedPnL: a.DailyRealizedPnL,
			Fills:       a.TradesToday,
		}
		clientMap[a.ID] = cs
		if a.DailyRealizedPnL.GreaterThan(decimal.Zero) {
			report.GrossProfit = report.GrossProfit.Add(a.DailyRealizedPnL)
		} else if a.DailyRealizedPnL.IsNegative() {
			report.GrossLoss = report.GrossLoss.Add(a.DailyRealizedPnL.Abs())
		}
		report.NetRealizedPnL = report.NetRealizedPnL.Add(a.DailyRealizedPnL)
	}

	for _, e := range execs {
		if e.Status != "FILLED" && e.Status != "PARTIALLY_FILLED" {
			continue
		}
		if f.ExchangeCode != "" && !strings.EqualFold(e.ExchangeCode, f.ExchangeCode) {
			continue
		}
		if f.Symbol != "" && !strings.EqualFold(e.Symbol, f.Symbol) {
			continue
		}
		if f.MasterTradeID != "" && e.MasterTradeID != f.MasterTradeID {
			continue
		}
		ts := time.Now().UTC()
		if e.FillTime != nil {
			ts = *e.FillTime
		}
		if f.From != nil && ts.Before(*f.From) {
			continue
		}
		if f.To != nil && ts.After(*f.To) {
			continue
		}

		report.TotalFills++
		report.TotalFees = report.TotalFees.Add(e.FeeAmount)

		pKey := formatPeriod(ts.In(loc), gran)
		pr, ok := periodMap[pKey]
		if !ok {
			pr = &PnLPeriodRow{Period: pKey}
			periodMap[pKey] = pr
		}
		pr.Fills++
		pr.Fees = pr.Fees.Add(e.FeeAmount)

		if cs, ok := clientMap[e.AccountID]; ok {
			cs.Fees = cs.Fees.Add(e.FeeAmount)
		}
		coin, ok := coinMap[e.Symbol]
		if !ok {
			coin = &PnLCoinSummary{Symbol: e.Symbol}
			coinMap[e.Symbol] = coin
		}
		coin.Fills++
		coin.Fees = coin.Fees.Add(e.FeeAmount)
	}

	for _, p := range positions {
		if f.Symbol != "" && !strings.EqualFold(p.Symbol, f.Symbol) {
			continue
		}
		report.UnrealizedPnL = report.UnrealizedPnL.Add(p.UnrealizedPnL)
		report.OpenExposure = report.OpenExposure.Add(p.Quantity.Mul(p.MarkPrice))
		if coin, ok := coinMap[p.Symbol]; ok {
			coin.RealizedPnL = coin.RealizedPnL.Add(p.RealizedPnL)
		} else {
			coinMap[p.Symbol] = &PnLCoinSummary{Symbol: p.Symbol, RealizedPnL: p.RealizedPnL}
		}
	}

	for _, pr := range periodMap {
		report.Periods = append(report.Periods, *pr)
	}
	sort.Slice(report.Periods, func(i, j int) bool { return report.Periods[i].Period < report.Periods[j].Period })

	var bestVal, worstVal decimal.Decimal
	firstClient := true
	for _, cs := range clientMap {
		report.ByClient = append(report.ByClient, *cs)
		if firstClient || cs.RealizedPnL.GreaterThan(bestVal) {
			bestVal = cs.RealizedPnL
			report.BestClient = cs.ClientName
		}
		if firstClient || cs.RealizedPnL.LessThan(worstVal) {
			worstVal = cs.RealizedPnL
			report.WorstClient = cs.ClientName
		}
		firstClient = false
	}
	sort.Slice(report.ByClient, func(i, j int) bool { return report.ByClient[i].ClientName < report.ByClient[j].ClientName })

	var topCoinVal decimal.Decimal
	firstCoin := true
	for _, c := range coinMap {
		report.ByCoin = append(report.ByCoin, *c)
		if firstCoin || c.RealizedPnL.GreaterThan(topCoinVal) {
			topCoinVal = c.RealizedPnL
			report.TopCoin = c.Symbol
		}
		firstCoin = false
	}
	sort.Slice(report.ByCoin, func(i, j int) bool { return report.ByCoin[i].Symbol < report.ByCoin[j].Symbol })

	return report
}

// FormatPnLReportCSV renders a PnLReport as deterministic CSV.
func FormatPnLReportCSV(r PnLReport) string {
	var b strings.Builder
	b.WriteString("Section,Name,Fills,RealizedPnL,Fees\n")
	for _, c := range r.ByClient {
		b.WriteString(fmt.Sprintf("Client,%s,%d,%s,%s\n", c.ClientName, c.Fills, c.RealizedPnL.String(), c.Fees.String()))
	}
	for _, coin := range r.ByCoin {
		b.WriteString(fmt.Sprintf("Symbol,%s,%d,%s,%s\n", coin.Symbol, coin.Fills, coin.RealizedPnL.String(), coin.Fees.String()))
	}
	return b.String()
}

type executionCopy struct {
	AccountID     string
	ClientName    string
	ExchangeCode  string
	MasterTradeID string
	Symbol        string
	Status        string
	FilledQty     decimal.Decimal
	AvgFillPrice  decimal.Decimal
	FeeAmount     decimal.Decimal
	FillTime      *time.Time
}

func formatPeriod(t time.Time, gran string) string {
	switch gran {
	case "hour":
		return t.Format("2006-01-02 15:00")
	case "week":
		yr, wk := t.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", yr, wk)
	case "month":
		return t.Format("2006-01")
	default:
		return t.Format("2006-01-02")
	}
}
