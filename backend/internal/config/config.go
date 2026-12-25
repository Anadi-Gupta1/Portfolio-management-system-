package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type TradingMode string

const (
	ModeDemo  TradingMode = "DEMO"
	ModePaper TradingMode = "PAPER"
	ModeLive  TradingMode = "LIVE"
)

type Config struct {
	mu sync.RWMutex

	AppEnv                 string
	Port                   string
	LogLevel               string
	TradingMode            TradingMode
	LiveTradingEnabled     bool
	DeltaIndiaLiveEnabled  bool
	DeltaIndiaApprovalFile string
	DefaultReportTimezone  string

	CORSAllowedOrigins []string
	RateLimitRPS       float64
	RateLimitBurst     int
	RequestTimeout     time.Duration

	DatabaseURL string
	DBMaxConns  int32
	DBMinConns  int32

	AuthURL, AuthKey    string
	SupabaseJWTSecret   string
	SupabaseJWTIssuer   string
	SupabaseJWTAudience string

	EncryptionKeyProvider  string
	CredentialMasterKeyB64 string

	WorkerPoolSize         int
	MaxConcurrencyPerExch  int
	ExecutionTimeout       time.Duration
	ReconciliationInterval time.Duration

	SharkBaseURL   string
	SharkWSURL     string
	SharkTimeout   time.Duration
	BinanceBaseURL string
	BinanceTimeout time.Duration
	BybitBaseURL   string
	BybitTimeout   time.Duration
	OKXBaseURL     string
	OKXTimeout     time.Duration
}

func Load() (*Config, error) {
	mode := TradingMode(strings.ToUpper(getEnv("TRADING_MODE", "DEMO")))
	if mode != ModeDemo && mode != ModePaper && mode != ModeLive {
		return nil, fmt.Errorf("invalid TRADING_MODE: %s", mode)
	}

	liveEnabled := getEnvBool("LIVE_TRADING_ENABLED", false)
	if mode == ModeLive && !liveEnabled {
		return nil, fmt.Errorf("TRADING_MODE=LIVE requires LIVE_TRADING_ENABLED=true")
	}

	cfg := &Config{
		AppEnv:                 getEnv("APP_ENV", "development"),
		Port:                   getEnv("APP_PORT", "8080"),
		LogLevel:               getEnv("LOG_LEVEL", "info"),
		TradingMode:            mode,
		LiveTradingEnabled:     liveEnabled,
		DeltaIndiaLiveEnabled:  mode == ModeLive && liveEnabled && getEnvBool("DELTA_INDIA_LIVE_ENABLED", false),
		DeltaIndiaApprovalFile: strings.TrimSpace(os.Getenv("DELTA_INDIA_APPROVAL_FILE")),
		DefaultReportTimezone:  getEnv("DEFAULT_REPORT_TIMEZONE", "Asia/Kolkata"),
		CORSAllowedOrigins:     strings.Split(getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:5173"), ","),
		RateLimitRPS:           getEnvFloat("RATE_LIMIT_RPS", 30),
		RateLimitBurst:         getEnvInt("RATE_LIMIT_BURST", 60),
		RequestTimeout:         time.Duration(getEnvInt("REQUEST_TIMEOUT_SECONDS", 15)) * time.Second,
		DatabaseURL:            getEnv("DATABASE_URL", ""),
		DBMaxConns:             int32(getEnvInt("DB_MAX_CONNS", 25)),
		DBMinConns:             int32(getEnvInt("DB_MIN_CONNS", 5)),
		AuthURL:                os.Getenv("SUPABASE_URL"), AuthKey: os.Getenv("SUPABASE_PUBLISHABLE_KEY"),
		SupabaseJWTSecret:      getEnv("SUPABASE_JWT_SECRET", ""),
		SupabaseJWTIssuer:      getEnv("SUPABASE_JWT_ISSUER", ""),
		SupabaseJWTAudience:    getEnv("SUPABASE_JWT_AUDIENCE", "authenticated"),
		EncryptionKeyProvider:  getEnv("ENCRYPTION_KEY_PROVIDER", "local"),
		CredentialMasterKeyB64: getEnv("CREDENTIAL_MASTER_KEY_B64", ""),
		WorkerPoolSize:         getEnvInt("WORKER_POOL_SIZE", 16),
		MaxConcurrencyPerExch:  getEnvInt("MAX_CONCURRENCY_PER_EXCHANGE", 8),
		ExecutionTimeout:       time.Duration(getEnvInt("EXECUTION_TIMEOUT_MS", 10000)) * time.Millisecond,
		ReconciliationInterval: time.Duration(getEnvInt("RECONCILIATION_INTERVAL_SECONDS", 15)) * time.Second,
		SharkBaseURL:           getEnv("SHARK_EXCHANGE_BASE_URL", "https://api.sharkexchange.in"),
		SharkWSURL:             getEnv("SHARK_EXCHANGE_WS_URL", "wss://fawss-uds.sharkexchange.in/auth-stream"),
		SharkTimeout:           time.Duration(getEnvInt("SHARK_EXCHANGE_TIMEOUT_MS", 8000)) * time.Millisecond,
		BinanceBaseURL:         getEnv("BINANCE_BASE_URL", "https://api.binance.com"),
		BinanceTimeout:         time.Duration(getEnvInt("BINANCE_TIMEOUT_MS", 8000)) * time.Millisecond,
		BybitBaseURL:           getEnv("BYBIT_BASE_URL", "https://api.bybit.com"),
		BybitTimeout:           time.Duration(getEnvInt("BYBIT_TIMEOUT_MS", 8000)) * time.Millisecond,
		OKXBaseURL:             getEnv("OKX_BASE_URL", "https://www.okx.com"),
		OKXTimeout:             time.Duration(getEnvInt("OKX_TIMEOUT_MS", 8000)) * time.Millisecond,
	}

	if cfg.DeltaIndiaLiveEnabled && cfg.DeltaIndiaApprovalFile == "" {
		return nil, fmt.Errorf("DELTA_INDIA_APPROVAL_FILE required for live Delta clients")
	}
	return cfg, nil
}

func (c *Config) GetTradingMode() TradingMode {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.TradingMode
}

func (c *Config) IsLiveTradingEnabled() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.LiveTradingEnabled
}

func (c *Config) IsDeltaIndiaLiveEnabled() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.DeltaIndiaLiveEnabled
}

func (c *Config) SetTradingMode(mode TradingMode, live, deltaLive bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.TradingMode = mode
	c.LiveTradingEnabled = live
	c.DeltaIndiaLiveEnabled = deltaLive
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func getEnvFloat(key string, fallback float64) float64 {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return fallback
}
