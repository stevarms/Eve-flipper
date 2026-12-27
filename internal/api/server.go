package api

import (
	"bufio"
	"bytes"
	"html"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	httppprof "net/http/pprof"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"eve-flipper/internal/auth"
	"eve-flipper/internal/config"
	"eve-flipper/internal/corp"
	"eve-flipper/internal/db"
	"eve-flipper/internal/engine"
	"eve-flipper/internal/esi"
	"eve-flipper/internal/gankcheck"
	"eve-flipper/internal/sde"
	"eve-flipper/internal/zkillboard"
	"golang.org/x/sync/singleflight"
)

// Server is the HTTP API server that connects the ESI client, scanner engine, and database.
type Server struct {
	cfg              *config.Config
	sdeData          atomic.Pointer[sde.Data]
	scanner          atomic.Pointer[engine.Scanner]
	industryAnalyzer atomic.Pointer[engine.IndustryAnalyzer]
	demandAnalyzer   atomic.Pointer[zkillboard.DemandAnalyzer]
	esi              *esi.Client
	db               *db.DB
	sso              *auth.SSOConfig
	sessions         *auth.SessionStore
	mu               sync.RWMutex
	ready            bool
	wikiRAG          *stationAIWikiRAG

	// SSO state: map of CSRF state tokens → (expiry, desktop flag).
	// Supports concurrent login flows from multiple tabs.
	ssoStatesMu sync.Mutex
	ssoStates   map[string]ssoStateEntry

	// Wallet transaction cache for P&L tab (TTL 2 min).
	txnCacheMu          sync.RWMutex
	txnCache            []esi.WalletTransaction
	txnCacheTime        time.Time
	txnCacheCharacterID int64

	// PLEX dashboard cache (TTL 5 min) to avoid hammering ESI with 5 concurrent requests per click.
	plexCacheMu    sync.RWMutex
	plexCache      *engine.PLEXDashboard
	plexCacheTime  time.Time
	plexCacheKey   string // "salesTax_brokerFee_nesE_nesO_omegaUSD"
	plexBuildGroup singleflight.Group
	plexBuildSem   chan struct{} // global limiter for heavy PLEX refreshes

	// Corporation demo provider (initialized on SDE load).
	demoCorpProvider atomic.Pointer[corp.DemoCorpProvider]

	// Gank check route danger analyzer (initialized on SDE load).
	ganker atomic.Pointer[gankcheck.Checker]
	news   newsCache

	// fwSystems caches the faction warfare map. One shared cache rather than one
	// per request: the endpoint is unauthenticated and the same 160 systems answer
	// every user, so a per-campaign fetch would re-read the whole warzone for each
	// plan generated and each plan read.
	fwSystems *esi.FWSystemsCache

	userIDCookieSecretMu sync.Mutex
	userIDCookieSecret   []byte

	authRevisionMu sync.Mutex
	authRevision   map[string]int64

	appVersion string
	sdeUpdater *sdeUpdater
	appFlavor  string
	updateHTTP *http.Client

	updateSkipMu     sync.RWMutex
	updateSkipByUser map[string]string

	telemetry telemetrySink
}

// ssoStateEntry holds metadata for a pending SSO login flow.
type ssoStateEntry struct {
	ExpiresAt time.Time
	Desktop   bool
	UserID    string
	// MintTokenName is set when this login confirms creating an MCP access
	// token rather than signing a character in (see mcp_token_confirm.go).
	MintTokenName string
}

const walletTxnCacheTTL = 2 * time.Minute
const plexCacheTTL = 5 * time.Minute
const plexStaleCacheTTL = 30 * time.Minute
const userIDCookieName = "eveflipper_uid"
const userIDHeaderName = "X-EveFlipper-UID"
const userIDCookieMaxAge = 365 * 24 * 60 * 60
const userIDCookieSignatureBytes = 16
const userIDCookieSecretMetaKey = "user_cookie_secret_v1"
const defaultStationAIWikiRepo = "ilyaux/Eve-flipper"
const defaultStationAIPlannerModel = ""
const aiWikiCacheTTL = 30 * time.Minute
const aiWikiErrorCacheTTL = 90 * time.Second
const stationAIWebMaxQueries = 3
const stationAIWebMaxSnippets = 4
const stationAIRuntimeTopItems = 5
const stationAIRuntimeTxnWindowDays = 30
const stationAIHistoryMaxMessages = 16
const stationAIStreamHTTPTimeout = 12 * time.Minute
const stationAIProviderResponseMaxBodyBytes int64 = 4 * 1024 * 1024
const stationAIProviderErrorMaxBodyBytes int64 = 64 * 1024
const defaultAPIRequestBodyMaxBytes int64 = 2 * 1024 * 1024
const stationAIWikiWebhookSecretEnv = "STATION_AI_WIKI_WEBHOOK_SECRET"
const hostedMaintenanceOverrideEnv = "EVEFLIPPER_ALLOW_HOSTED_MAINTENANCE"
const stationAIWikiWebhookRefreshTimeout = 2 * time.Minute
const stationAIMaxTokensLimit = 1_000_000
const industryAnalyzeMaxBodyBytes = 64 * 1024
const industryAnalyzeMaxRuns int32 = 10000
const industryAnalyzeMaxDepth = 20
const industrySearchMaxLimit = 100

type contextKey string

const userIDContextKey contextKey = "user_id"

var aiRepoPartRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

type aiWikiCacheEntry struct {
	Body      string
	URL       string
	FetchedAt time.Time
	Err       string
}

type aiKnowledgeSnippet struct {
	SourceLabel  string
	Title        string
	Page         string
	Section      string
	Locale       string
	URL          string
	Content      string
	Score        int
	VectorScore  float64
	KeywordScore float64
	HybridScore  float64
}

type stationAIContextSummary struct {
	TotalRows      int     `json:"total_rows"`
	VisibleRows    int     `json:"visible_rows"`
	HighRiskRows   int     `json:"high_risk_rows"`
	ExtremeRows    int     `json:"extreme_rows"`
	AverageCTS     float64 `json:"avg_cts"`
	AverageMargin  float64 `json:"avg_margin"`
	AverageProfit  float64 `json:"avg_daily_profit"`
	AverageVolume  float64 `json:"avg_daily_volume"`
	ActionableRows int     `json:"actionable_rows"`
}

type stationAIRuntimeItemFlow struct {
	TypeID      int32   `json:"type_id"`
	TypeName    string  `json:"type_name"`
	Trades      int     `json:"trades"`
	Volume      int64   `json:"volume"`
	TurnoverISK float64 `json:"turnover_isk"`
}

type stationAIRuntimeContext struct {
	Available             bool                         `json:"available"`
	CharacterID           int64                        `json:"character_id"`
	CharacterName         string                       `json:"character_name"`
	WalletAvailable       bool                         `json:"wallet_available"`
	WalletISK             float64                      `json:"wallet_isk"`
	OrdersAvailable       bool                         `json:"orders_available"`
	ActiveOrders          int                          `json:"active_orders"`
	BuyOrders             int                          `json:"buy_orders"`
	SellOrders            int                          `json:"sell_orders"`
	OpenOrderNotionalISK  float64                      `json:"open_order_notional_isk"`
	TransactionsAvailable bool                         `json:"transactions_available"`
	TransactionCount      int                          `json:"transactions_count"`
	TxnWindowDays         int                          `json:"txn_window_days"`
	BuyFlowISK            float64                      `json:"buy_flow_isk"`
	SellFlowISK           float64                      `json:"sell_flow_isk"`
	NetFlowISK            float64                      `json:"net_flow_isk"`
	TopItems              []stationAIRuntimeItemFlow   `json:"top_items,omitempty"`
	Risk                  *engine.PortfolioRiskSummary `json:"risk,omitempty"`
	Notes                 []string                     `json:"notes,omitempty"`
	FetchedAt             string                       `json:"fetched_at"`
}

type stationAIContextRow struct {
	TypeID       int32   `json:"type_id"`
	TypeName     string  `json:"type_name"`
	StationName  string  `json:"station_name"`
	CTS          float64 `json:"cts"`
	Margin       float64 `json:"margin_percent"`
	DailyProfit  float64 `json:"daily_profit"`
	DailyVolume  float64 `json:"daily_volume"`
	S2BBfSRatio  float64 `json:"s2b_bfs_ratio"`
	Action       string  `json:"action"`
	Reason       string  `json:"reason"`
	Confidence   string  `json:"confidence"`
	HighRisk     bool    `json:"high_risk"`
	ExtremePrice bool    `json:"extreme_price"`
}

type stationAIScanSnapshot struct {
	ScopeMode           string  `json:"scope_mode"`
	SystemName          string  `json:"system_name"`
	RegionID            int32   `json:"region_id"`
	StationID           int64   `json:"station_id"`
	Radius              int     `json:"radius"`
	MinMargin           float64 `json:"min_margin"`
	SalesTaxPercent     float64 `json:"sales_tax_percent"`
	BrokerFee           float64 `json:"broker_fee"`
	SplitTradeFees      bool    `json:"split_trade_fees"`
	BuyBrokerFee        float64 `json:"buy_broker_fee_percent"`
	SellBrokerFee       float64 `json:"sell_broker_fee_percent"`
	BuySalesTaxPercent  float64 `json:"buy_sales_tax_percent"`
	SellSalesTaxPercent float64 `json:"sell_sales_tax_percent"`
	CTSProfile          string  `json:"cts_profile"`
	MinDailyVolume      int64   `json:"min_daily_volume"`
	MinItemProfit       float64 `json:"min_item_profit"`
	MinS2BPerDay        float64 `json:"min_s2b_per_day"`
	MinBfSPerDay        float64 `json:"min_bfs_per_day"`
	AvgPricePeriod      int     `json:"avg_price_period"`
	MinPeriodROI        float64 `json:"min_period_roi"`
	BVSRatioMin         float64 `json:"bvs_ratio_min"`
	BVSRatioMax         float64 `json:"bvs_ratio_max"`
	MaxPVI              float64 `json:"max_pvi"`
	MaxSDS              float64 `json:"max_sds"`
	LimitBuyToPriceLow  bool    `json:"limit_buy_to_price_low"`
	FlagExtremePrices   bool    `json:"flag_extreme_prices"`
	IncludeStructures   bool    `json:"include_structures"`
	StructuresApplied   bool    `json:"structures_applied"`
	StructureCount      int     `json:"structure_count"`
	StructureIDs        []int64 `json:"structure_ids"`
}

type stationAIContextPayload struct {
	TabID          string                   `json:"tab_id"`
	TabTitle       string                   `json:"tab_title"`
	SystemName     string                   `json:"system_name"`
	StationScope   string                   `json:"station_scope"`
	RegionID       int32                    `json:"region_id"`
	StationID      int64                    `json:"station_id"`
	Radius         int                      `json:"radius"`
	MinMargin      float64                  `json:"min_margin"`
	MinDailyVolume int64                    `json:"min_daily_volume"`
	MinItemProfit  float64                  `json:"min_item_profit"`
	ScanSnapshot   stationAIScanSnapshot    `json:"scan_snapshot"`
	Summary        stationAIContextSummary  `json:"summary"`
	Rows           []stationAIContextRow    `json:"rows"`
	Runtime        *stationAIRuntimeContext `json:"runtime,omitempty"`
}

type stationAIHistoryMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type stationAIChatRequestPayload struct {
	Provider      string                    `json:"provider"`
	BaseURL       string                    `json:"base_url"`
	APIKey        string                    `json:"api_key"`
	Model         string                    `json:"model"`
	PlannerModel  string                    `json:"planner_model"`
	Temperature   float64                   `json:"temperature"`
	MaxTokens     int                       `json:"max_tokens"`
	AssistantName string                    `json:"assistant_name"`
	Locale        string                    `json:"locale"`
	UserMessage   string                    `json:"user_message"`
	EnableWiki    *bool                     `json:"enable_wiki_context"`
	EnableWeb     *bool                     `json:"enable_web_research"`
	EnablePlanner *bool                     `json:"enable_planner"`
	WikiRepo      string                    `json:"wiki_repo"`
	History       []stationAIHistoryMessage `json:"history"`
	Context       stationAIContextPayload   `json:"context"`
}

type stationAIIntentKind string

const (
	stationAIIntentSmallTalk stationAIIntentKind = "smalltalk"
	stationAIIntentTrading   stationAIIntentKind = "trading_analysis"
	stationAIIntentProduct   stationAIIntentKind = "product_help"
	stationAIIntentDebug     stationAIIntentKind = "debug_support"
	stationAIIntentResearch  stationAIIntentKind = "web_research"
	stationAIIntentGeneral   stationAIIntentKind = "general"
)

type stationAIPlannerPlan struct {
	Intent           stationAIIntentKind `json:"intent"`
	ContextLevel     string              `json:"context_level"` // none|summary|full
	ResponseMode     string              `json:"response_mode"` // short|structured|diagnostic|qa
	NeedWiki         bool                `json:"need_wiki"`
	NeedWeb          bool                `json:"need_web"`
	AskClarification bool                `json:"ask_clarification"`
	Clarification    string              `json:"clarification"`
	Agents           []string            `json:"agents"`
}

type stationAIPreflightResult struct {
	Status  string
	Missing []string
	Caveats []string
}

type stationAIProviderReply struct {
	Answer     string
	Model      string
	ProviderID string
	Usage      map[string]interface{}
}

var aiWikiPageCache sync.Map

func (s *Server) getWalletTxnCache(characterID int64) ([]esi.WalletTransaction, bool) {
	s.txnCacheMu.RLock()
	defer s.txnCacheMu.RUnlock()

	if s.txnCache == nil {
		return nil, false
	}
	if s.txnCacheCharacterID != characterID {
		return nil, false
	}
	if time.Since(s.txnCacheTime) >= walletTxnCacheTTL {
		return nil, false
	}

	// Return a copy to avoid accidental sharing across handlers.
	out := make([]esi.WalletTransaction, len(s.txnCache))
	copy(out, s.txnCache)
	return out, true
}

func (s *Server) setWalletTxnCache(characterID int64, txns []esi.WalletTransaction) {
	cached := make([]esi.WalletTransaction, len(txns))
	copy(cached, txns)

	s.txnCacheMu.Lock()
	s.txnCache = cached
	s.txnCacheTime = time.Now()
	s.txnCacheCharacterID = characterID
	s.txnCacheMu.Unlock()
}

func (s *Server) enrichWalletTransactionTypeNames(txns []esi.WalletTransaction) {
	if len(txns) == 0 {
		return
	}
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData == nil {
		return
	}
	enrichWalletTransactionTypeNamesFromSDE(txns, sdeData)
}

func enrichWalletTransactionTypeNamesFromSDE(txns []esi.WalletTransaction, sdeData *sde.Data) {
	if sdeData == nil {
		return
	}
	for i := range txns {
		if strings.TrimSpace(txns[i].TypeName) != "" {
			continue
		}
		if t, ok := sdeData.Types[txns[i].TypeID]; ok && t != nil {
			txns[i].TypeName = strings.TrimSpace(t.Name)
		}
	}
}

func (s *Server) clearWalletTxnCache() {
	s.txnCacheMu.Lock()
	s.txnCache = nil
	s.txnCacheTime = time.Time{}
	s.txnCacheCharacterID = 0
	s.txnCacheMu.Unlock()
}

func (s *Server) getPLEXCache(cacheKey string, maxAge time.Duration) (engine.PLEXDashboard, bool) {
	s.plexCacheMu.RLock()
	defer s.plexCacheMu.RUnlock()

	if s.plexCache == nil || s.plexCacheKey != cacheKey {
		return engine.PLEXDashboard{}, false
	}
	age := time.Since(s.plexCacheTime)
	if age >= maxAge {
		return engine.PLEXDashboard{}, false
	}
	return *s.plexCache, true
}

func (s *Server) setPLEXCache(cacheKey string, dashboard engine.PLEXDashboard) {
	s.plexCacheMu.Lock()
	s.plexCache = &dashboard
	s.plexCacheTime = time.Now()
	s.plexCacheKey = cacheKey
	s.plexCacheMu.Unlock()
}

func cloneConfig(cfg *config.Config) *config.Config {
	if cfg == nil {
		return config.Default()
	}
	copied := *cfg
	if cfg.SourceRegions != nil {
		copied.SourceRegions = append([]string(nil), cfg.SourceRegions...)
	}
	if cfg.CategoryIDs != nil {
		copied.CategoryIDs = append([]int32(nil), cfg.CategoryIDs...)
	}
	return &copied
}

func secureCookieFromRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return true
	}
	return false
}

func generateUserID() string {
	var raw [18]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic(fmt.Sprintf("generate user id: %v", err))
	}
	return base64.RawURLEncoding.EncodeToString(raw[:])
}

func generateUserCookieSecret() []byte {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		panic(fmt.Sprintf("generate user cookie secret: %v", err))
	}
	return secret
}

func loadOrCreateUserCookieSecret(database *db.DB) []byte {
	secret := generateUserCookieSecret()
	if database == nil || database.SqlDB() == nil {
		return secret
	}

	sqlDB := database.SqlDB()
	if _, err := sqlDB.Exec(`
		CREATE TABLE IF NOT EXISTS app_meta (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);
	`); err != nil {
		log.Printf("[API] Failed to ensure app_meta table for user cookie secret: %v", err)
		return secret
	}

	var encoded string
	err := sqlDB.QueryRow("SELECT value FROM app_meta WHERE key = ? LIMIT 1", userIDCookieSecretMetaKey).Scan(&encoded)
	switch {
	case err == nil:
		decoded, decodeErr := base64.RawURLEncoding.DecodeString(strings.TrimSpace(encoded))
		if decodeErr == nil && len(decoded) >= 32 {
			return decoded
		}
	case err != sql.ErrNoRows:
		log.Printf("[API] Failed to load user cookie secret from app_meta: %v", err)
		return secret
	}

	encoded = base64.RawURLEncoding.EncodeToString(secret)
	if _, err := sqlDB.Exec(`
		INSERT INTO app_meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, userIDCookieSecretMetaKey, encoded); err != nil {
		log.Printf("[API] Failed to persist user cookie secret to app_meta: %v", err)
	}

	return secret
}

func isValidUserID(userID string) bool {
	userID = strings.TrimSpace(userID)
	if userID == "" || len(userID) > 128 {
		return false
	}
	for _, ch := range userID {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' {
			continue
		}
		return false
	}
	return true
}

func (s *Server) ensureUserIDCookieSecret() []byte {
	if s == nil {
		panic("server is not initialized")
	}
	s.userIDCookieSecretMu.Lock()
	defer s.userIDCookieSecretMu.Unlock()
	if len(s.userIDCookieSecret) == 0 {
		// Safety for tests/manual Server{} construction without falling back to
		// a deterministic signing key.
		s.userIDCookieSecret = generateUserCookieSecret()
	}
	return append([]byte(nil), s.userIDCookieSecret...)
}

func (s *Server) userIDCookieSignature(userID string) []byte {
	secret := s.ensureUserIDCookieSecret()
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(userID))
	sum := mac.Sum(nil)
	return sum[:userIDCookieSignatureBytes]
}

func (s *Server) signedUserIDCookieValue(userID string) string {
	signature := base64.RawURLEncoding.EncodeToString(s.userIDCookieSignature(userID))
	return userID + "." + signature
}

func (s *Server) parseSignedUserIDCookieValue(value string) (string, bool) {
	value = strings.TrimSpace(value)
	sep := strings.LastIndexByte(value, '.')
	if sep <= 0 || sep >= len(value)-1 {
		return "", false
	}

	userID := strings.TrimSpace(value[:sep])
	signatureValue := strings.TrimSpace(value[sep+1:])
	if !isValidUserID(userID) || signatureValue == "" {
		return "", false
	}

	gotSignature, err := base64.RawURLEncoding.DecodeString(signatureValue)
	if err != nil {
		return "", false
	}
	wantSignature := s.userIDCookieSignature(userID)
	if len(gotSignature) != len(wantSignature) {
		return "", false
	}
	if !hmac.Equal(gotSignature, wantSignature) {
		return "", false
	}
	return userID, true
}

func (s *Server) setUserIDCookie(w http.ResponseWriter, r *http.Request, userID string) string {
	userID = strings.TrimSpace(userID)
	if !isValidUserID(userID) {
		userID = generateUserID()
		if !isValidUserID(userID) {
			userID = db.DefaultUserID
		}
	}

	http.SetCookie(w, &http.Cookie{
		Name:     userIDCookieName,
		Value:    s.signedUserIDCookieValue(userID),
		Path:     "/",
		HttpOnly: true,
		Secure:   secureCookieFromRequest(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   userIDCookieMaxAge,
		Expires:  time.Now().Add(365 * 24 * time.Hour),
	})
	return userID
}

func (s *Server) ensureRequestUserID(w http.ResponseWriter, r *http.Request) string {
	headerUserID := strings.TrimSpace(r.Header.Get(userIDHeaderName))
	if s.acceptsUserIDHeader() && isValidUserID(headerUserID) {
		// Keep cookie in sync for browser flows; header remains source of truth.
		if c, err := r.Cookie(userIDCookieName); err != nil {
			s.setUserIDCookie(w, r, headerUserID)
		} else if cookieUserID, ok := s.parseSignedUserIDCookieValue(c.Value); !ok || cookieUserID != headerUserID {
			s.setUserIDCookie(w, r, headerUserID)
		}
		return headerUserID
	}

	if c, err := r.Cookie(userIDCookieName); err == nil {
		if userID, ok := s.parseSignedUserIDCookieValue(c.Value); ok {
			return userID
		}
	}

	return s.setUserIDCookie(w, r, generateUserID())
}

func (s *Server) acceptsUserIDHeader() bool {
	return s.isDesktopFlavor()
}

func (s *Server) isDesktopFlavor() bool {
	return s != nil && strings.EqualFold(strings.TrimSpace(s.appFlavor), "desktop")
}

func (s *Server) isHostedDeployment() bool {
	return HostedDeploymentFromEnv()
}

// HostedDeploymentFromEnv reports whether this is a hosted (one user per
// person) deployment, for startup code that runs before the Server exists.
func HostedDeploymentFromEnv() bool {
	return envFlagEnabled("EVEFLIPPER_HOSTED")
}

func envFlagEnabled(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "y", "on":
		return true
	default:
		return false
	}
}

func (s *Server) rejectHostedMaintenance(w http.ResponseWriter, action string) bool {
	if s == nil || !s.isHostedDeployment() || envFlagEnabled(hostedMaintenanceOverrideEnv) {
		return false
	}
	writeError(w, http.StatusForbidden, action+" is disabled on hosted deployment")
	return true
}

func userIDFromRequest(r *http.Request) string {
	if r == nil {
		return db.DefaultUserID
	}
	if v := r.Context().Value(userIDContextKey); v != nil {
		if userID, ok := v.(string); ok {
			userID = strings.TrimSpace(userID)
			if isValidUserID(userID) {
				return userID
			}
		}
	}
	return db.DefaultUserID
}

func (s *Server) userScopeMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID := s.ensureRequestUserID(w, r)
		ctx := context.WithValue(r.Context(), userIDContextKey, userID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func normalizeAuthRevisionUserID(userID string) string {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return db.DefaultUserID
	}
	return userID
}

func (s *Server) authRevisionForUser(userID string) int64 {
	userID = normalizeAuthRevisionUserID(userID)
	s.authRevisionMu.Lock()
	defer s.authRevisionMu.Unlock()
	if s.authRevision == nil {
		return 0
	}
	return s.authRevision[userID]
}

func (s *Server) bumpAuthRevision(userID string) int64 {
	userID = normalizeAuthRevisionUserID(userID)
	s.authRevisionMu.Lock()
	defer s.authRevisionMu.Unlock()
	if s.authRevision == nil {
		s.authRevision = make(map[string]int64)
	}
	s.authRevision[userID]++
	return s.authRevision[userID]
}

func (s *Server) loadConfigForUser(userID string) *config.Config {
	if s.db != nil {
		return s.db.LoadConfigForUser(userID)
	}
	return cloneConfig(s.cfg)
}

func (s *Server) saveConfigForUser(userID string, cfg *config.Config) error {
	if s.db != nil {
		return s.db.SaveConfigForUser(userID, cfg)
	}
	s.cfg = cloneConfig(cfg)
	return nil
}

// NewServer creates a Server with the given config, ESI client, and database.
func NewServer(cfg *config.Config, esiClient *esi.Client, database *db.DB, ssoConfig *auth.SSOConfig, sessions *auth.SessionStore) *Server {
	s := &Server{
		cfg:                cfg,
		esi:                esiClient,
		db:                 database,
		sso:                ssoConfig,
		sessions:           sessions,
		wikiRAG:            newStationAIWikiRAG(),
		ssoStates:          make(map[string]ssoStateEntry),
		plexBuildSem:       make(chan struct{}, 1),
		userIDCookieSecret: loadOrCreateUserCookieSecret(database),
		authRevision:       make(map[string]int64),
		appVersion:         "dev",
		appFlavor:          "classic",
		updateHTTP:         &http.Client{Timeout: 45 * time.Second},
		updateSkipByUser:   make(map[string]string),
		fwSystems:          esi.NewFWSystemsCache(),
	}
	if s.wikiRAG != nil && stationAIWikiRAGAutoStartEnabled() {
		s.wikiRAG.Start(defaultStationAIWikiRepo)
	}
	s.applyOrderBookRecording()
	s.startOrderBookRetention()
	return s
}

func (s *Server) SetAppVersion(v string) {
	v = strings.TrimSpace(v)
	if v == "" {
		v = "dev"
	}
	s.appVersion = v
}

func (s *Server) SetAppFlavor(v string) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		v = "classic"
	}
	s.appFlavor = v
}

// SetSDE is called when SDE data finishes loading.
func (s *Server) SetSDE(data *sde.Data) {
	s.installSDE(data)

	// Keep every authorized wallet's archive fresh in the background.
	// Best-effort — errors are logged, never fatal. Started once, however
	// many times SetSDE runs.
	journalSyncLoopOnce.Do(func() { go s.journalSyncLoop() })
}

var journalSyncLoopOnce sync.Once

// journalSyncInterval is how often a long-running server looks for stale
// wallets. A wallet counts as stale after 24h, so a few checks a day keep
// every archive within a day of current without the app being restarted.
const journalSyncInterval = 6 * time.Hour

func (s *Server) journalSyncLoop() {
	for {
		s.backgroundJournalSync()
		time.Sleep(journalSyncInterval)
	}
}

// installSDE swaps in SDE data and everything built from it. Startup and
// the background updater both come through here; handlers read sdeData under
// s.mu, so a request already holding the old pointer finishes on it.
func (s *Server) installSDE(data *sde.Data) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sdeData.Store(data)
	scanner := engine.NewScanner(data, s.esi)
	scanner.History = s.db
	s.scanner.Store(scanner)
	s.industryAnalyzer.Store(engine.NewIndustryAnalyzer(data, s.esi))

	// Initialize demand analyzer with region names from SDE
	s.demandAnalyzer.Store(zkillboard.NewDemandAnalyzer(data.RegionNames()))

	// Initialize corporation demo provider
	s.demoCorpProvider.Store(corp.NewDemoCorpProvider())

	// Initialize gank check route analyzer
	s.ganker.Store(gankcheck.NewChecker(zkillboard.NewClient(), s.esi, data, data.Universe))

	s.ready = true
}

// backgroundJournalSync syncs, for every user with signed-in characters,
// each character whose wallet archive was last touched more than 24h ago.
//
// Every user, not only the default one: the web build gives each browser
// its own user ID, so on a server install the characters normally live
// under an ID that is not the default, and syncing only the default user
// synced nothing.
func (s *Server) backgroundJournalSync() {
	if s.sessions == nil || s.db == nil || s.esi == nil {
		return
	}
	// Give the server a moment to fully warm up (SSO config, caches).
	time.Sleep(2 * time.Second)
	userIDs, err := s.sessions.ListUserIDs()
	if err != nil {
		log.Printf("[TradeJournal] auto-sync: skip (list users: %v)", err)
		return
	}
	for _, userID := range userIDs {
		s.syncStaleJournalsForUser(userID)
	}
}

// syncStaleJournalsForUser syncs one user's stale character wallets, serially
// with a 500ms pause between characters to be polite to ESI, then any corp
// divisions the characters have the role for.
func (s *Server) syncStaleJournalsForUser(userID string) {
	sessions := s.sessions.ListForUser(userID)
	if len(sessions) == 0 {
		return
	}
	staleAt := 24 * time.Hour
	now := time.Now().UTC()

	// Build stale set from wallet_archive_sync metadata.
	meta, err := s.db.ListWalletArchiveMetaForUser(userID, db.WalletScopeFilter{IncludeAll: true})
	if err != nil {
		log.Printf("[TradeJournal] auto-sync: skip (meta read: %v)", err)
		return
	}
	staleWallets := map[string]bool{}
	for _, m := range meta {
		// Both halves count: other screens refresh the wallet timestamp
		// without reading jobs, which used to keep jobs from ever syncing.
		for _, ts := range []string{m.LastSyncAt, m.IndustrySyncAt} {
			t, err := time.Parse(time.RFC3339, ts)
			if err != nil || now.Sub(t) > staleAt {
				staleWallets[m.WalletKey] = true
			}
		}
	}

	synced := 0
	for _, sess := range sessions {
		key := fmt.Sprintf("char:%d", sess.CharacterID)
		// Sync if never seen (not in meta) OR marked stale.
		if _, inMeta := findMeta(meta, key); !inMeta || staleWallets[key] {
			stat := s.syncOneCharacter(userID, sess)
			if stat.Error != "" {
				log.Printf("[TradeJournal] auto-sync %s: %s", sess.CharacterName, stat.Error)
			} else {
				synced++
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	// Corp wallet auto-sync — only if any corp divisions are stale, and
	// we have at least one session to fetch through.
	if len(sessions) > 0 {
		corpStats := s.syncCorpWallets(userID, sessions, &db.WalletScopeFilter{IncludeAll: true})
		if len(corpStats) > 0 {
			synced += len(corpStats)
		}
	}
	// Reconcile industry job links after any sync.
	if synced > 0 {
		linked, ambig := s.reconcileIndustryJobLinks(userID)
		if linked > 0 || ambig > 0 {
			log.Printf("[TradeJournal] auto-sync reconcile: linked=%d ambiguous=%d", linked, ambig)
		}
		journalRuntime.invalidateUser(userID)
	}
	log.Printf("[TradeJournal] auto-sync complete for user %s: %d wallets refreshed", userID, synced)
}

func findMeta(meta []db.WalletArchiveMeta, key string) (db.WalletArchiveMeta, bool) {
	for _, m := range meta {
		if m.WalletKey == key {
			return m, true
		}
	}
	return db.WalletArchiveMeta{}, false
}

func (s *Server) isReady() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ready
}

// Handler returns the HTTP handler with all API routes and CORS middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Debug endpoints: net/http/pprof heap / goroutine / block / mutex
	// samplers, plus the default index. Gated to loopback so a hosted
	// deployment or a user who accidentally binds :0 to a public interface
	// doesn't leak heap contents. Enabled unconditionally on local builds
	// because the whole point is being able to answer "why is my server
	// using 32 GB of RAM?" without needing a rebuild first.
	registerPprofRoutes(mux)

	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/update/check", s.handleUpdateCheck)
	mux.HandleFunc("POST /api/update/skip", s.handleUpdateSkipForSession)
	mux.HandleFunc("POST /api/update/apply", s.handleUpdateApply)
	mux.HandleFunc("POST /api/internal/wiki/gollum", s.handleInternalWikiGollumWebhook)
	mux.HandleFunc("POST /api/telemetry/client", s.handleTelemetryClient)
	mux.HandleFunc("GET /api/hosted/access", s.handleHostedAccess)
	mux.HandleFunc("POST /api/hosted/payments/request", s.handleHostedPaymentRequest)
	mux.HandleFunc("POST /api/hosted/payments/mark-sent", s.handleHostedPaymentMarkSent)
	mux.HandleFunc("POST /api/hosted/payments/cancel", s.handleHostedPaymentCancel)
	mux.HandleFunc("GET /api/config", s.handleGetConfig)
	mux.HandleFunc("POST /api/config", s.handleSetConfig)
	mux.HandleFunc("GET /api/cockpit/preferences", s.handleGetCockpitPreferences)
	mux.HandleFunc("PUT /api/cockpit/preferences", s.handlePutCockpitPreferences)
	mux.HandleFunc("GET /api/cockpit/loadouts", s.handleGetCockpitLoadouts)
	mux.HandleFunc("POST /api/cockpit/loadouts", s.handleCreateCockpitLoadout)
	mux.HandleFunc("PUT /api/cockpit/loadouts/{loadoutID}", s.handleUpdateCockpitLoadout)
	mux.HandleFunc("POST /api/cockpit/loadouts/{loadoutID}/activate", s.handleActivateCockpitLoadout)
	mux.HandleFunc("DELETE /api/cockpit/loadouts/{loadoutID}", s.handleDeleteCockpitLoadout)
	mux.HandleFunc("GET /api/presets", s.handleGetSavedPresets)
	mux.HandleFunc("POST /api/presets", s.handleCreateSavedPreset)
	mux.HandleFunc("PUT /api/presets/{presetID}", s.handleUpdateSavedPreset)
	mux.HandleFunc("POST /api/presets/{presetID}/activate", s.handleActivateSavedPreset)
	mux.HandleFunc("DELETE /api/presets/{presetID}", s.handleDeleteSavedPreset)
	mux.HandleFunc("POST /api/alerts/test", s.handleAlertsTest)
	mux.HandleFunc("GET /api/systems", s.handleGetSystems)
	mux.HandleFunc("GET /api/systems/autocomplete", s.handleAutocomplete)
	mux.HandleFunc("GET /api/regions/autocomplete", s.handleRegionAutocomplete)
	mux.HandleFunc("POST /api/scan", s.handleScan)
	mux.HandleFunc("POST /api/scan/multi-region", s.handleScanMultiRegion)
	mux.HandleFunc("POST /api/scan/regional-day", s.handleScanRegionalDay)
	mux.HandleFunc("POST /api/scan/contracts", s.handleScanContracts)
	mux.HandleFunc("POST /api/backtest/flips", s.handleBacktestFlips)
	mux.HandleFunc("POST /api/orderbook/coverage", s.handleOrderBookCoverage)
	mux.HandleFunc("GET /api/orderbook/stats", s.handleOrderBookStats)
	mux.HandleFunc("POST /api/orderbook/cleanup", s.handleOrderBookCleanup)
	// Seed the backtester with archived depth. See
	// internal/api/fuzzwork_import.go.
	mux.HandleFunc("POST /api/orderbook/import/fuzzwork", s.handleFuzzworkImport)
	mux.HandleFunc("GET /api/orderbook/recording", s.handleOrderBookRecording)
	mux.HandleFunc("POST /api/orderbook/recording", s.handleOrderBookRecording)
	mux.HandleFunc("GET /api/orderbook/snapshots", s.handleOrderBookSnapshots)
	mux.HandleFunc("GET /api/orderbook/snapshots/{snapshotID}/levels", s.handleOrderBookLevels)
	mux.HandleFunc("POST /api/route/find", s.handleRouteFind)
	mux.HandleFunc("GET /api/watchlist", s.handleGetWatchlist)
	mux.HandleFunc("POST /api/watchlist", s.handleAddWatchlist)
	mux.HandleFunc("DELETE /api/watchlist/{typeID}", s.handleDeleteWatchlist)
	mux.HandleFunc("PUT /api/watchlist/{typeID}", s.handleUpdateWatchlist)
	mux.HandleFunc("GET /api/alerts/history", s.handleGetAlertHistory)
	mux.HandleFunc("POST /api/scan/station", s.handleScanStation)
	// Accumulate: items near the bottom of their own year. See
	// internal/api/accumulate.go.
	mux.HandleFunc("POST /api/scan/accumulate", s.handleAccumulateScan)
	mux.HandleFunc("GET /api/scan/accumulate", s.handleAccumulateResult)
	mux.HandleFunc("POST /api/market/price-audit", s.handlePriceAudit)
	mux.HandleFunc("POST /api/market/hub-allocate", s.handleHubAllocate)
	mux.HandleFunc("GET /api/pi/schematics", s.handlePISchematics)
	mux.HandleFunc("POST /api/pi/factory-plan", s.handlePIFactoryPlan)
	mux.HandleFunc("GET /api/pi/portfolio", s.handleGetPIFactoryPortfolio)
	mux.HandleFunc("PUT /api/pi/portfolio", s.handlePutPIFactoryPortfolio)
	mux.HandleFunc("GET /api/stations", s.handleGetStations)
	mux.HandleFunc("GET /api/scan/history", s.handleGetHistory)
	mux.HandleFunc("GET /api/scan/history/{id}", s.handleGetHistoryByID)
	mux.HandleFunc("GET /api/scan/history/{id}/results", s.handleGetHistoryResults)
	mux.HandleFunc("DELETE /api/scan/history/{id}", s.handleDeleteHistory)
	mux.HandleFunc("POST /api/scan/history/clear", s.handleClearHistory)
	// Auth
	mux.HandleFunc("GET /api/auth/login", s.handleAuthLogin)
	mux.HandleFunc("GET /api/auth/callback", s.handleAuthCallback)
	mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)
	mux.HandleFunc("POST /api/auth/character/select", s.handleAuthCharacterSelect)
	mux.HandleFunc("DELETE /api/auth/characters/{characterID}", s.handleAuthCharacterDelete)
	mux.HandleFunc("GET /api/security/vault/status", s.handleSecurityVaultStatus)
	mux.HandleFunc("POST /api/security/vault/setup", s.handleSecurityVaultSetup)
	mux.HandleFunc("POST /api/security/vault/unlock", s.handleSecurityVaultUnlock)
	mux.HandleFunc("POST /api/security/vault/lock", s.handleSecurityVaultLock)
	mux.HandleFunc("POST /api/security/vault/reset", s.handleSecurityVaultReset)
	mux.HandleFunc("GET /api/auth/character", s.handleAuthCharacter)
	mux.HandleFunc("GET /api/auth/owners", s.handleAuthOwners)
	mux.HandleFunc("GET /api/auth/location", s.handleAuthLocation)
	mux.HandleFunc("GET /api/auth/pi/planets", s.handleAuthPIPlanets)
	mux.HandleFunc("GET /api/auth/pi/alpha-timer", s.handleAuthPIAlphaTimer)
	mux.HandleFunc("PUT /api/auth/pi/alpha-timer", s.handleAuthPIAlphaTimerSet)
	mux.HandleFunc("DELETE /api/auth/pi/alpha-timer", s.handleAuthPIAlphaTimerClear)
	mux.HandleFunc("GET /api/auth/undercuts", s.handleAuthUndercuts)
	mux.HandleFunc("GET /api/auth/orders/desk", s.handleAuthOrderDesk)
	// Today, the ranked work order. See internal/api/today.go.
	mux.HandleFunc("GET /api/auth/today", s.handleAuthToday)
	mux.HandleFunc("GET /api/auth/capital/review", s.handleAuthCapitalReview)
	mux.HandleFunc("POST /api/sde/update", s.handleSDEUpdate)
	mux.HandleFunc("GET /api/auth/ai-keys", s.handleAIProviderKeysList)
	mux.HandleFunc("POST /api/auth/ai-keys", s.handleAIProviderKeysSet)
	mux.HandleFunc("GET /api/auth/access-tokens", s.handleAuthAccessTokensList)
	mux.HandleFunc("GET /api/auth/access-tokens/pending", s.handleAuthAccessTokensPending)
	mux.HandleFunc("POST /api/auth/access-tokens", s.handleAuthAccessTokensCreate)
	mux.HandleFunc("DELETE /api/auth/access-tokens/{id}", s.handleAuthAccessTokensDelete)
	// MCP for local agents (Claude Code); token auth, read-only advisor tools.
	mux.HandleFunc("/api/mcp", s.handleMCP)
	mux.HandleFunc("POST /api/auth/today/refresh", s.handleAuthTodayRefresh)
	mux.HandleFunc("POST /api/auth/today/state", s.handleAuthTodayState)
	// FW Supply: campaigns, lots and the campaign-to-desk reconciliation.
	// See internal/api/fw_campaign.go and internal/api/fw_orders.go.
	mux.HandleFunc("GET /api/auth/fw/campaigns", s.handleFWCampaigns)
	mux.HandleFunc("POST /api/auth/fw/campaigns", s.handleFWCampaignCreate)
	mux.HandleFunc("GET /api/auth/fw/campaigns/{id}", s.handleFWCampaignGet)
	mux.HandleFunc("PATCH /api/auth/fw/campaigns/{id}", s.handleFWCampaignUpdate)
	mux.HandleFunc("DELETE /api/auth/fw/campaigns/{id}", s.handleFWCampaignDelete)
	mux.HandleFunc("POST /api/auth/fw/campaigns/{id}/lots", s.handleFWLotSave)
	mux.HandleFunc("POST /api/auth/fw/campaigns/{id}/lots/{lotID}/state", s.handleFWLotState)
	mux.HandleFunc("DELETE /api/auth/fw/campaigns/{id}/lots/{lotID}", s.handleFWLotDelete)
	mux.HandleFunc("POST /api/auth/fw/campaigns/{id}/lots/bulk", s.handleFWLotsBulk)
	mux.HandleFunc("GET /api/auth/fw/campaigns/{id}/orders", s.handleFWCampaignOrders)
	mux.HandleFunc("POST /api/auth/fw/campaigns/{id}/orders/apply", s.handleFWCampaignOrdersApply)
	mux.HandleFunc("GET /api/auth/fw/campaigns/{id}/plan", s.handleFWCampaignPlan)
	mux.HandleFunc("POST /api/auth/fw/campaigns/{id}/plan", s.handleFWCampaignPlanGenerate)
	// LP Store: what each loyalty-point offer is worth, per LP.
	mux.HandleFunc("GET /api/lp/corporations", s.handleLPCorporations)
	mux.HandleFunc("POST /api/lp/analyze", s.handleLPAnalyze)
	mux.HandleFunc("GET /api/auth/lp/balances", s.handleLPBalances)
	mux.HandleFunc("GET /api/auth/lp/bpc-prices", s.handleLPBPCPricesGet)
	mux.HandleFunc("PUT /api/auth/lp/bpc-prices", s.handleLPBPCPricesPut)
	mux.HandleFunc("GET /api/auth/lp/corp-balances", s.handleLPCorpBalancesGet)
	mux.HandleFunc("PUT /api/auth/lp/corp-balances", s.handleLPCorpBalancesPut)
	mux.HandleFunc("GET /api/auth/orders/history", s.handleAuthOrderHistory)
	// Assets → Positions. See internal/api/positions.go.
	mux.HandleFunc("GET /api/auth/positions", s.handleAuthPositions)
	mux.HandleFunc("POST /api/auth/positions", s.handleAuthPositionSave)
	mux.HandleFunc("DELETE /api/auth/positions/{id}", s.handleAuthPositionDelete)
	// Holding rules: hold-until-price and reserved units. Primary surface is
	// Assets -> Positions; see internal/api/holding_rules.go.
	mux.HandleFunc("GET /api/auth/holding-rules", s.handleAuthHoldingRules)
	mux.HandleFunc("PUT /api/auth/holding-rules/{typeID}", s.handleAuthHoldingRuleSave)
	mux.HandleFunc("DELETE /api/auth/holding-rules/{typeID}", s.handleAuthHoldingRuleDelete)
	mux.HandleFunc("GET /api/auth/holding-rules/{typeID}/percentiles", s.handleAuthHoldingRulePercentiles)
	mux.HandleFunc("GET /api/auth/orders/desk/disposition", s.handleAuthOrderDisposition)
	mux.HandleFunc("GET /api/auth/station/trade-states", s.handleAuthGetStationTradeStates)
	mux.HandleFunc("POST /api/auth/station/trade-states/set", s.handleAuthSetStationTradeState)
	mux.HandleFunc("POST /api/auth/station/trade-states/delete", s.handleAuthDeleteStationTradeStates)
	mux.HandleFunc("POST /api/auth/station/trade-states/clear", s.handleAuthClearStationTradeStates)
	mux.HandleFunc("POST /api/auth/station/cache/reboot", s.handleAuthRebootStationCache)
	mux.HandleFunc("GET /api/auth/paper-trades", s.handleAuthListPaperTrades)
	mux.HandleFunc("POST /api/auth/paper-trades", s.handleAuthCreatePaperTrade)
	mux.HandleFunc("POST /api/auth/paper-trades/reconcile", s.handleAuthReconcilePaperTrades)
	mux.HandleFunc("PATCH /api/auth/paper-trades/{tradeID}", s.handleAuthUpdatePaperTrade)
	mux.HandleFunc("DELETE /api/auth/paper-trades/{tradeID}", s.handleAuthDeletePaperTrade)
	mux.HandleFunc("GET /api/auth/trading-edge", s.handleAuthTradingEdge)
	mux.HandleFunc("GET /api/auth/achievements", s.handleAuthListAchievements)
	mux.HandleFunc("PATCH /api/auth/achievements", s.handleAuthPatchAchievements)
	mux.HandleFunc("POST /api/auth/achievements/seen", s.handleAuthMarkAchievementsSeen)
	mux.HandleFunc("GET /api/auth/industry/projects", s.handleAuthListIndustryProjects)
	mux.HandleFunc("POST /api/auth/industry/projects", s.handleAuthCreateIndustryProject)
	mux.HandleFunc("DELETE /api/auth/industry/projects/{projectID}", s.handleAuthDeleteIndustryProject)
	mux.HandleFunc("PATCH /api/auth/industry/projects/{projectID}/status", s.handleAuthUpdateIndustryProjectStatus)
	mux.HandleFunc("POST /api/auth/industry/coverage", s.handleAuthIndustryCoverage)
	mux.HandleFunc("GET /api/auth/industry/projects/{projectID}/snapshot", s.handleAuthIndustryProjectSnapshot)
	mux.HandleFunc("POST /api/auth/industry/projects/{projectID}/plan/preview", s.handleAuthPreviewIndustryProjectPlan)
	mux.HandleFunc("POST /api/auth/industry/projects/{projectID}/plan", s.handleAuthPlanIndustryProject)
	mux.HandleFunc("POST /api/auth/industry/projects/{projectID}/materials/rebalance", s.handleAuthRebalanceIndustryProjectMaterials)
	mux.HandleFunc("POST /api/auth/industry/projects/{projectID}/materials/recalc-remaining", s.handleAuthRecalcRemainingIndustryProjectMaterials)
	mux.HandleFunc("POST /api/auth/industry/projects/{projectID}/blueprints/sync", s.handleAuthSyncIndustryProjectBlueprintPool)
	mux.HandleFunc("POST /api/auth/industry/projects/{projectID}/jobs/resplit", s.handleAuthResplitIndustryProjectJobs)
	mux.HandleFunc("GET /api/auth/industry/projects/{projectID}/tracking", s.handleAuthIndustryProjectTracking)
	mux.HandleFunc("POST /api/auth/industry/tracking/sync", s.handleAuthIndustryTrackingSync)
	mux.HandleFunc("POST /api/auth/industry/tracking/link", s.handleAuthIndustryTrackingLink)
	mux.HandleFunc("POST /api/auth/industry/tracking/reset", s.handleAuthIndustryTrackingReset)
	mux.HandleFunc("POST /api/auth/industry/tracking/mode", s.handleAuthIndustryTrackingMode)
	mux.HandleFunc("POST /api/auth/industry/blueprints/profitable-scan", s.handleAuthIndustryProfitableScan)
	mux.HandleFunc("GET /api/auth/industry/favorites", s.handleAuthListIndustryFavorites)
	mux.HandleFunc("POST /api/auth/industry/favorites", s.handleAuthAddIndustryFavorite)
	mux.HandleFunc("DELETE /api/auth/industry/favorites", s.handleAuthDeleteIndustryFavorite)
	mux.HandleFunc("GET /api/auth/stockpiles", s.handleListStockpiles)
	mux.HandleFunc("POST /api/auth/stockpiles", s.handleCreateStockpile)
	mux.HandleFunc("POST /api/auth/stockpiles/resolve", s.handleResolveStockpileNames)
	mux.HandleFunc("GET /api/auth/stockpiles/{id}", s.handleGetStockpile)
	mux.HandleFunc("PATCH /api/auth/stockpiles/{id}", s.handleUpdateStockpile)
	mux.HandleFunc("DELETE /api/auth/stockpiles/{id}", s.handleDeleteStockpile)
	mux.HandleFunc("POST /api/auth/stockpiles/{id}/items", s.handleUpsertStockpileItems)
	mux.HandleFunc("PUT /api/auth/stockpiles/{id}/items", s.handleReplaceStockpileItems)
	mux.HandleFunc("DELETE /api/auth/stockpiles/{id}/items/{typeID}", s.handleDeleteStockpileItem)
	mux.HandleFunc("POST /api/auth/stockpiles/{id}/scan", s.handleScanStockpile)
	// Trade Journal — realized P&L across trading + manufacturing.
	mux.HandleFunc("POST /api/auth/journal/sync", s.handleTradeJournalSync)
	mux.HandleFunc("GET /api/auth/journal/summary", s.handleTradeJournalSummary)
	mux.HandleFunc("GET /api/auth/journal/by-type", s.handleTradeJournalByType)
	mux.HandleFunc("GET /api/auth/journal/lots", s.handleTradeJournalLots)
	mux.HandleFunc("GET /api/auth/journal/analytics", s.handleTradeJournalAnalytics)
	mux.HandleFunc("PUT /api/auth/journal/sale-costs", s.handleTradeJournalSaleCosts)
	mux.HandleFunc("POST /api/auth/journal/link-job", s.handleTradeJournalLinkJob)
	mux.HandleFunc("GET /api/auth/journal/link-candidates", s.handleTradeJournalLinkCandidates)
	mux.HandleFunc("GET /api/auth/character/market-fees", s.handleAuthCharacterMarketFees)
	mux.HandleFunc("PATCH /api/auth/industry/tasks/status", s.handleAuthUpdateIndustryTaskStatus)
	mux.HandleFunc("PATCH /api/auth/industry/tasks/status/bulk", s.handleAuthBulkUpdateIndustryTaskStatus)
	mux.HandleFunc("PATCH /api/auth/industry/tasks/priority", s.handleAuthUpdateIndustryTaskPriority)
	mux.HandleFunc("PATCH /api/auth/industry/tasks/priority/bulk", s.handleAuthBulkUpdateIndustryTaskPriority)
	mux.HandleFunc("PATCH /api/auth/industry/jobs/status", s.handleAuthUpdateIndustryJobStatus)
	mux.HandleFunc("PATCH /api/auth/industry/jobs/status/bulk", s.handleAuthBulkUpdateIndustryJobStatus)
	mux.HandleFunc("GET /api/auth/industry/ledger", s.handleAuthIndustryLedger)
	mux.HandleFunc("GET /api/auth/industry/owned-blueprints", s.handleAuthIndustryOwnedBlueprints)
	mux.HandleFunc("POST /api/auth/station/command", s.handleAuthStationCommand)
	mux.HandleFunc("POST /api/auth/station/ai/chat", s.handleAuthStationAIChat)
	mux.HandleFunc("POST /api/auth/station/ai/chat/stream", s.handleAuthStationAIChatStream)
	mux.HandleFunc("POST /api/auth/station/ai/models", s.handleAuthStationAIModels)
	mux.HandleFunc("POST /api/auth/advisor/chat", s.handleAuthAdvisorChat)
	mux.HandleFunc("GET /api/auth/advisor/builds", s.handleBuildSuggestions)
	mux.HandleFunc("POST /api/auth/advisor/builds", s.handleBuildSuggestionsRun)
	mux.HandleFunc("GET /api/auth/advisor/routes", s.handleHaulSuggestions)
	mux.HandleFunc("POST /api/auth/advisor/routes", s.handleHaulSuggestionsRun)
	mux.HandleFunc("GET /api/auth/advisor/news", s.handleNewsWatch)
	mux.HandleFunc("POST /api/auth/advisor/news", s.handleNewsWatchRun)
	mux.HandleFunc("GET /api/auth/ledger", s.handleAuthLedger)
	mux.HandleFunc("GET /api/auth/networth", s.handleAuthNetWorth)
	mux.HandleFunc("PUT /api/auth/networth/settings", s.handleAuthNetWorthSettings)
	mux.HandleFunc("GET /api/auth/character-groups", s.handleAuthCharacterGroups)
	mux.HandleFunc("PUT /api/auth/character-groups", s.handleAuthCharacterGroups)
	mux.HandleFunc("GET /api/auth/income", s.handleAuthIncome)
	mux.HandleFunc("POST /api/auth/income/start", s.handleAuthIncomeStart)
	mux.HandleFunc("POST /api/auth/income/stop", s.handleAuthIncomeStop)
	mux.HandleFunc("GET /api/auth/income/history", s.handleAuthIncomeHistory)
	mux.HandleFunc("GET /api/auth/income/online", s.handleAuthIncomeOnline)
	mux.HandleFunc("GET /api/auth/portfolio", s.handleAuthPortfolio)
	mux.HandleFunc("GET /api/auth/portfolio/optimize", s.handleAuthPortfolioOptimize)
	mux.HandleFunc("GET /api/auth/structures", s.handleAuthStructures)
	// UI operations (requires auth)
	mux.HandleFunc("POST /api/ui/open-market", s.handleUIOpenMarket)
	mux.HandleFunc("POST /api/ui/set-waypoint", s.handleUISetWaypoint)
	mux.HandleFunc("POST /api/ui/open-contract", s.handleUIOpenContract)
	// Browser-side ESI-UI token endpoint. Returns a short-lived ESI access
	// token so the frontend can call CCP's esi-ui.* endpoints directly
	// from the user's browser (matching source IP to the game client's).
	mux.HandleFunc("GET /api/auth/esi-token", s.handleAuthESIToken)
	// Contracts
	mux.HandleFunc("GET /api/contracts/{contract_id}/items", s.handleGetContractItems)
	// Item intelligence
	mux.HandleFunc("GET /api/items/search", s.handleItemSearch)
	mux.HandleFunc("GET /api/items/intelligence", s.handleItemIntelligence)
	// Industry
	mux.HandleFunc("POST /api/industry/analyze", s.handleIndustryAnalyze)
	mux.HandleFunc("GET /api/industry/search", s.handleIndustrySearch)
	mux.HandleFunc("GET /api/industry/systems", s.handleIndustrySystems)
	mux.HandleFunc("GET /api/industry/status", s.handleIndustryStatus)
	mux.HandleFunc("GET /api/industry/structure-rigs", s.handleIndustryStructureRigs)
	mux.HandleFunc("POST /api/execution/plan", s.handleExecutionPlan)
	// Demand / War Tracker
	mux.HandleFunc("GET /api/demand/regions", s.handleDemandRegions)
	mux.HandleFunc("GET /api/demand/hotzones", s.handleDemandHotZones)
	mux.HandleFunc("GET /api/demand/region/{regionID}", s.handleDemandRegion)
	mux.HandleFunc("GET /api/demand/opportunities/{regionID}", s.handleDemandOpportunities)
	mux.HandleFunc("GET /api/demand/fittings/{regionID}", s.handleDemandFittings)
	mux.HandleFunc("POST /api/demand/refresh", s.handleDemandRefresh)
	// PLEX+
	mux.HandleFunc("GET /api/plex/dashboard", s.handlePLEXDashboard)
	// Corporation
	mux.HandleFunc("GET /api/auth/roles", s.handleAuthRoles)
	mux.HandleFunc("GET /api/corp/dashboard", s.handleCorpDashboard)
	mux.HandleFunc("GET /api/corp/members", s.handleCorpMembers)
	mux.HandleFunc("GET /api/corp/wallets", s.handleCorpWallets)
	mux.HandleFunc("GET /api/corp/journal", s.handleCorpJournal)
	mux.HandleFunc("GET /api/corp/orders", s.handleCorpOrders)
	mux.HandleFunc("GET /api/corp/industry", s.handleCorpIndustry)
	mux.HandleFunc("GET /api/corp/mining", s.handleCorpMining)
	// Gank Check
	mux.HandleFunc("GET /api/gankcheck", s.handleGankCheck)
	mux.HandleFunc("GET /api/gankcheck/detail", s.handleGankCheckDetail)
	mux.HandleFunc("GET /api/gankcheck/batch", s.handleGankCheckBatch)
	return securityHeadersMiddleware(s.corsMiddleware(s.originGuardMiddleware(requestBodyLimitMiddleware(s.userScopeMiddleware(s.telemetryMiddleware(s.hostedQuotaMiddleware(mux)))))))
}

func corsMiddleware(next http.Handler) http.Handler {
	return corsMiddlewareWithOriginCheck(next, isAllowedCORSOrigin)
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return corsMiddlewareWithOriginCheck(next, s.isAllowedRequestOrigin)
}

func corsMiddlewareWithOriginCheck(next http.Handler, isAllowed func(origin, requestHost string) bool) http.Handler {
	if isAllowed == nil {
		isAllowed = isAllowedCORSOrigin
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		allowedOrigin := ""
		if origin != "" && isAllowed(origin, r.Host) {
			allowedOrigin = origin
			w.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-EveFlipper-UID")
		if r.Method == "OPTIONS" {
			if origin != "" && allowedOrigin == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// SecurityHeaders applies the API's security headers to any handler. main.go
// wraps the whole site with it so the embedded SPA cannot be framed by
// another origin (clickjacking) either.
func SecurityHeaders(next http.Handler) http.Handler { return securityHeadersMiddleware(next) }

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		// Live, per-user data: without this a browser or proxy may keep a reply
		// for as long as it likes. Handlers that want caching override it.
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func originGuardMiddleware(next http.Handler) http.Handler {
	return originGuardMiddlewareWithOriginCheck(next, isAllowedCORSOrigin, isAllowedRequestReferer)
}

func (s *Server) originGuardMiddleware(next http.Handler) http.Handler {
	return originGuardMiddlewareWithOriginCheck(next, s.isAllowedRequestOrigin, s.isAllowedRequestReferer)
}

func originGuardMiddlewareWithOriginCheck(
	next http.Handler,
	isAllowedOrigin func(origin, requestHost string) bool,
	isAllowedReferer func(referer, requestHost string) bool,
) http.Handler {
	if isAllowedOrigin == nil {
		isAllowedOrigin = isAllowedCORSOrigin
	}
	if isAllowedReferer == nil {
		isAllowedReferer = isAllowedRequestReferer
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isStateChangingMethod(r.Method) {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if origin != "" && !isAllowedOrigin(origin, r.Host) {
				writeError(w, http.StatusForbidden, "forbidden origin")
				return
			}
			referer := strings.TrimSpace(r.Header.Get("Referer"))
			if origin == "" && referer != "" && !isAllowedReferer(referer, r.Host) {
				writeError(w, http.StatusForbidden, "forbidden referer")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func requestBodyLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && isStateChangingMethod(r.Method) {
			r.Body = http.MaxBytesReader(w, r.Body, defaultAPIRequestBodyMaxBytes)
		}
		next.ServeHTTP(w, r)
	})
}

func isStateChangingMethod(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func isAllowedCORSOrigin(origin, requestHost string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	originHostPort := normalizeHostPort(u.Host)
	reqHostPort := normalizeHostPort(requestHost)
	if originHostPort == "" || reqHostPort == "" {
		return false
	}
	if originHostPort == reqHostPort {
		return true
	}
	if originListContains(strings.TrimSpace(os.Getenv("EVEFLIPPER_ALLOWED_ORIGINS")), origin) {
		return true
	}
	originHost := normalizeHost(u.Host)
	reqHost := normalizeHost(requestHost)
	if !isLoopbackHost(originHost) || !isLoopbackHost(reqHost) {
		return false
	}
	return isAllowedLoopbackDevPort(u.Port())
}

func isAllowedRequestReferer(referer, requestHost string) bool {
	u, err := url.Parse(referer)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	return isAllowedCORSOrigin(u.Scheme+"://"+u.Host, requestHost)
}

func (s *Server) isAllowedRequestOrigin(origin, requestHost string) bool {
	if isAllowedCORSOrigin(origin, requestHost) {
		return true
	}
	return s.isDesktopFlavor() && isAllowedDesktopAppOrigin(origin)
}

func (s *Server) isAllowedRequestReferer(referer, requestHost string) bool {
	u, err := url.Parse(referer)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	return s.isAllowedRequestOrigin(u.Scheme+"://"+u.Host, requestHost)
}

func isAllowedDesktopAppOrigin(origin string) bool {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http":
		return normalizeHostPort(u.Host) == "wails.localhost"
	case "wails":
		return normalizeHostPort(u.Host) == "wails"
	default:
		return false
	}
}

func originListContains(rawList, origin string) bool {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if origin == "" || rawList == "" {
		return false
	}
	for _, part := range strings.Split(rawList, ",") {
		if strings.EqualFold(strings.TrimRight(strings.TrimSpace(part), "/"), origin) {
			return true
		}
	}
	return false
}

func normalizeHostPort(hostPort string) string {
	hostPort = strings.TrimSpace(hostPort)
	if hostPort == "" {
		return ""
	}
	u, err := url.Parse("http://" + hostPort)
	if err != nil {
		return strings.ToLower(strings.Trim(hostPort, "[]"))
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		return host
	}
	return host + ":" + port
}

func normalizeHost(hostPort string) string {
	if hostPort == "" {
		return ""
	}
	u, err := url.Parse("http://" + hostPort)
	if err != nil {
		return strings.ToLower(strings.Trim(hostPort, "[]"))
	}
	return strings.ToLower(u.Hostname())
}

// registerPprofRoutes wires net/http/pprof's samplers onto the given mux
// with a loopback gate. The default net/http/pprof.Index handles subpath
// routing internally, so we expose it under both /debug/pprof and
// /debug/pprof/{name} — Go's 1.22 mux treats those as distinct patterns.
// Named samplers (goroutine, heap, allocs, threadcreate, block, mutex)
// are all reachable through the Index handler; the four fixed endpoints
// (cmdline, profile, symbol, trace) need their own patterns because
// they're not driven off the URL parameter that Index inspects.
//
// Loopback gate: an accidental public bind would otherwise let anyone
// fetch a heap dump (leaks arbitrary memory contents). RemoteAddr is
// checked directly; there's no X-Forwarded-For handling because these
// endpoints are never meant to be reverse-proxied.
func registerPprofRoutes(mux *http.ServeMux) {
	gate := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				host = r.RemoteAddr
			}
			if !isLoopbackHost(host) {
				http.Error(w, "pprof is loopback-only", http.StatusForbidden)
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("GET /debug/pprof/", gate(httppprof.Index))
	mux.HandleFunc("GET /debug/pprof/cmdline", gate(httppprof.Cmdline))
	mux.HandleFunc("GET /debug/pprof/profile", gate(httppprof.Profile))
	mux.HandleFunc("GET /debug/pprof/symbol", gate(httppprof.Symbol))
	mux.HandleFunc("GET /debug/pprof/trace", gate(httppprof.Trace))
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func isAllowedLoopbackDevPort(port string) bool {
	switch strings.TrimSpace(port) {
	case "1420", "5173":
		return true
	default:
		return false
	}
}

// writeJSON encodes v as the response body.
//
// The encode runs into a buffer first so that an unmarshalable payload — in
// practice a NaN or ±Inf float64 that leaked out of a division — becomes a
// legible 500 rather than a 200 with an empty body. json.Encoder marshals
// fully before it writes anything, so on failure the old version sent status
// 200, Content-Type: application/json, and zero bytes: the browser reported
// only a JSON parse error naming no endpoint, and the server logged nothing
// at all.
func writeJSON(w http.ResponseWriter, v interface{}) {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		log.Printf("[API] Response encode failed for %T: %v", v, err)
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("response encode failed: %v", err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(buf.Bytes())
}

func writeJSONStatus(w http.ResponseWriter, status int, v interface{}) {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		log.Printf("[API] Response encode failed for %T (status %d): %v", v, status, err)
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("response encode failed: %v", err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

type stationAIWikiGollumPayload struct {
	Repository struct {
		FullName string `json:"full_name"`
		Name     string `json:"name"`
		Owner    struct {
			Login string `json:"login"`
		} `json:"owner"`
	} `json:"repository"`
	Pages []struct {
		PageName string `json:"page_name"`
		Title    string `json:"title"`
		Action   string `json:"action"`
		SHA      string `json:"sha"`
	} `json:"pages"`
}

func stationAIWikiWebhookSecret() string {
	return strings.TrimSpace(os.Getenv(stationAIWikiWebhookSecretEnv))
}

func validateGitHubWebhookSignature(body []byte, signatureHeader, secret string) bool {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return false
	}
	signatureHeader = strings.TrimSpace(signatureHeader)
	if !strings.HasPrefix(strings.ToLower(signatureHeader), "sha256=") {
		return false
	}
	signatureHex := strings.TrimSpace(signatureHeader[len("sha256="):])
	if signatureHex == "" {
		return false
	}
	got, err := hex.DecodeString(signatureHex)
	if err != nil || len(got) == 0 {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	want := mac.Sum(nil)
	return hmac.Equal(got, want)
}

func stationAIWebhookRepoFromPayload(payload stationAIWikiGollumPayload) string {
	repo := strings.TrimSpace(payload.Repository.FullName)
	if repo == "" {
		owner := strings.TrimSpace(payload.Repository.Owner.Login)
		name := strings.TrimSpace(payload.Repository.Name)
		if owner != "" && name != "" {
			repo = owner + "/" + name
		}
	}
	return sanitizeWikiRepo(repo)
}

func clearAIWikiPageCacheForRepo(repo string) {
	repo = sanitizeWikiRepo(repo)
	if strings.TrimSpace(repo) == "" {
		return
	}
	prefix := repo + "|"
	aiWikiPageCache.Range(func(key, value interface{}) bool {
		keyStr, ok := key.(string)
		if ok && strings.HasPrefix(keyStr, prefix) {
			aiWikiPageCache.Delete(keyStr)
		}
		return true
	})
}

func (s *Server) handleInternalWikiGollumWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 2_000_000))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read webhook body")
		return
	}

	secret := stationAIWikiWebhookSecret()
	if secret == "" {
		writeError(w, http.StatusServiceUnavailable, "wiki webhook secret is not configured")
		return
	}
	signature := r.Header.Get("X-Hub-Signature-256")
	if !validateGitHubWebhookSignature(body, signature, secret) {
		writeError(w, http.StatusUnauthorized, "invalid webhook signature")
		return
	}

	event := strings.ToLower(strings.TrimSpace(r.Header.Get("X-GitHub-Event")))
	delivery := strings.TrimSpace(r.Header.Get("X-GitHub-Delivery"))
	if event == "" {
		writeError(w, http.StatusBadRequest, "missing X-GitHub-Event header")
		return
	}
	if event == "ping" {
		writeJSONStatus(w, http.StatusAccepted, map[string]interface{}{
			"ok":       true,
			"accepted": true,
			"event":    event,
			"delivery": delivery,
			"message":  "ping acknowledged",
		})
		return
	}
	if event != "gollum" {
		writeJSONStatus(w, http.StatusAccepted, map[string]interface{}{
			"ok":       true,
			"accepted": true,
			"event":    event,
			"delivery": delivery,
			"ignored":  true,
			"message":  "event ignored (expected gollum)",
		})
		return
	}

	var payload stationAIWikiGollumPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid webhook json")
		return
	}
	repo := stationAIWebhookRepoFromPayload(payload)
	clearAIWikiPageCacheForRepo(repo)

	if s.wikiRAG != nil {
		go func(repo string, pages int, delivery string) {
			start := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), stationAIWikiWebhookRefreshTimeout)
			defer cancel()
			idx, err := s.wikiRAG.ForceRefresh(ctx, repo)
			if err != nil {
				log.Printf(
					"[AI][WIKI-RAG] webhook refresh failed repo=%s pages=%d delivery=%s err=%v",
					repo,
					pages,
					delivery,
					err,
				)
				return
			}
			chunks := 0
			builtAt := ""
			if idx != nil {
				chunks = len(idx.Chunks)
				builtAt = idx.BuiltAt
			}
			log.Printf(
				"[AI][WIKI-RAG] webhook refresh complete repo=%s pages=%d delivery=%s chunks=%d built_at=%s took=%s",
				repo,
				pages,
				delivery,
				chunks,
				builtAt,
				time.Since(start).Round(time.Millisecond),
			)
		}(repo, len(payload.Pages), delivery)
	}

	writeJSONStatus(w, http.StatusAccepted, map[string]interface{}{
		"ok":       true,
		"accepted": true,
		"queued":   s.wikiRAG != nil,
		"event":    event,
		"delivery": delivery,
		"repo":     repo,
		"pages":    len(payload.Pages),
	})
}

// isPlayerStructure returns true if the location ID is a player-owned structure (not NPC station).
func isPlayerStructure(id int64) bool {
	return engine.IsPlayerStructureLocationID(id)
}

func filterFlipResultsExcludeStructures(results []engine.FlipResult) []engine.FlipResult {
	if len(results) == 0 {
		return results
	}
	filtered := results[:0]
	for _, r := range results {
		if isPlayerStructure(r.BuyLocationID) || isPlayerStructure(r.SellLocationID) {
			continue
		}
		filtered = append(filtered, r)
	}
	return filtered
}

func filterFlipResultsMarketDisabled(results []engine.FlipResult) []engine.FlipResult {
	if len(results) == 0 {
		return results
	}
	filtered := results[:0]
	for _, r := range results {
		if engine.IsMarketDisabledTypeID(r.TypeID) {
			continue
		}
		filtered = append(filtered, r)
	}
	return filtered
}

func flipResultKPIProfit(r engine.FlipResult) float64 {
	if r.RealProfit > 0 {
		return r.RealProfit
	}
	if r.ExpectedProfit > 0 {
		return r.ExpectedProfit
	}
	return r.TotalProfit
}

func stationTradeKPIProfit(r engine.StationTrade) float64 {
	if r.DailyProfit != 0 {
		return r.DailyProfit
	}
	if r.RealProfit > 0 {
		return r.RealProfit
	}
	// TotalProfit is full-book notional, not a daily metric — do not use as fallback.
	return 0
}

func contractResultKPIProfit(r engine.ContractResult) float64 {
	if r.ExpectedProfit > 0 {
		return r.ExpectedProfit
	}
	return r.Profit
}

func filterRouteResultsExcludeStructures(results []engine.RouteResult) []engine.RouteResult {
	if len(results) == 0 {
		return results
	}
	filtered := results[:0]
	for _, route := range results {
		skip := false
		for _, hop := range route.Hops {
			if isPlayerStructure(hop.LocationID) || isPlayerStructure(hop.DestLocationID) {
				skip = true
				break
			}
		}
		if !skip {
			filtered = append(filtered, route)
		}
	}
	return filtered
}

func filterRouteResultsMarketDisabled(results []engine.RouteResult) []engine.RouteResult {
	if len(results) == 0 {
		return results
	}
	filtered := results[:0]
	for _, route := range results {
		blocked := false
		for _, hop := range route.Hops {
			if engine.IsMarketDisabledTypeID(hop.TypeID) {
				blocked = true
				break
			}
		}
		if blocked {
			continue
		}
		filtered = append(filtered, route)
	}
	return filtered
}

func filterStationTradesExcludeStructures(results []engine.StationTrade) []engine.StationTrade {
	if len(results) == 0 {
		return results
	}
	filtered := results[:0]
	for _, r := range results {
		if isPlayerStructure(r.StationID) {
			continue
		}
		filtered = append(filtered, r)
	}
	return filtered
}

func filterStationTradesMarketDisabled(results []engine.StationTrade) []engine.StationTrade {
	if len(results) == 0 {
		return results
	}
	filtered := results[:0]
	for _, r := range results {
		if engine.IsMarketDisabledTypeID(r.TypeID) {
			continue
		}
		filtered = append(filtered, r)
	}
	return filtered
}

type stationCacheMeta struct {
	CurrentRevision int64  `json:"current_revision"`
	LastRefreshAt   string `json:"last_refresh_at,omitempty"`
	NextExpiryAt    string `json:"next_expiry_at,omitempty"`
	MinTTLSec       int64  `json:"min_ttl_sec"`
	MaxTTLSec       int64  `json:"max_ttl_sec"`
	Regions         int    `json:"regions"`
	Entries         int    `json:"entries"`
	Stale           bool   `json:"stale"`
}

func mapRegionIDSet(regionIDs map[int32]bool) []int32 {
	if len(regionIDs) == 0 {
		return nil
	}
	out := make([]int32, 0, len(regionIDs))
	for regionID := range regionIDs {
		out = append(out, regionID)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (s *Server) stationCacheMetaForRegions(regionIDs map[int32]bool) stationCacheMeta {
	if s == nil || s.esi == nil {
		return stationCacheMeta{Regions: len(regionIDs)}
	}
	window := s.esi.OrderCacheWindow(mapRegionIDSet(regionIDs), "all")
	meta := stationCacheMeta{
		CurrentRevision: window.CurrentRevision,
		MinTTLSec:       window.MinTTLSeconds,
		MaxTTLSec:       window.MaxTTLSeconds,
		Regions:         window.Regions,
		Entries:         window.Entries,
		Stale:           window.Stale,
	}
	if !window.LastRefreshAt.IsZero() {
		meta.LastRefreshAt = window.LastRefreshAt.UTC().Format(time.RFC3339)
	}
	if !window.NextExpiryAt.IsZero() {
		meta.NextExpiryAt = window.NextExpiryAt.UTC().Format(time.RFC3339)
	}
	return meta
}

func mergeRegionSets(sets ...map[int32]bool) map[int32]bool {
	out := make(map[int32]bool)
	for _, set := range sets {
		for regionID := range set {
			if regionID > 0 {
				out[regionID] = true
			}
		}
	}
	return out
}

func stationCacheMetaFromWindows(regionCount int, windows ...esi.OrderCacheWindow) stationCacheMeta {
	meta := stationCacheMeta{Regions: regionCount}
	now := time.Now()

	var (
		found       bool
		minExpiry   time.Time
		maxExpiry   time.Time
		lastRefresh time.Time
		entries     int
	)

	for _, window := range windows {
		entries += window.Entries
		if window.NextExpiryAt.IsZero() {
			continue
		}
		if !found || window.NextExpiryAt.Before(minExpiry) {
			minExpiry = window.NextExpiryAt
		}
		if !found || window.NextExpiryAt.After(maxExpiry) {
			maxExpiry = window.NextExpiryAt
		}
		if window.LastRefreshAt.After(lastRefresh) {
			lastRefresh = window.LastRefreshAt
		}
		found = true
	}

	meta.Entries = entries
	if !found {
		return meta
	}

	minTTL := int64(time.Until(minExpiry).Seconds())
	maxTTL := int64(time.Until(maxExpiry).Seconds())
	if minTTL < 0 {
		minTTL = 0
	}
	if maxTTL < 0 {
		maxTTL = 0
	}

	meta.CurrentRevision = minExpiry.Unix()
	meta.MinTTLSec = minTTL
	meta.MaxTTLSec = maxTTL
	meta.Stale = now.After(minExpiry)
	if !lastRefresh.IsZero() {
		meta.LastRefreshAt = lastRefresh.UTC().Format(time.RFC3339)
	}
	meta.NextExpiryAt = minExpiry.UTC().Format(time.RFC3339)
	return meta
}

// filterContractResultsMarketDisabled is a defense-in-depth guard:
// even if upstream scan/history contained unsafe contracts, drop ones that include
// market-disabled types (e.g. MPTC) before returning to UI.
func (s *Server) filterContractResultsMarketDisabled(results []engine.ContractResult) []engine.ContractResult {
	if len(results) == 0 {
		return results
	}
	s.mu.RLock()
	scanner := s.scanner.Load()
	s.mu.RUnlock()
	if scanner == nil {
		return results
	}

	contractIDs := make([]int32, 0, len(results))
	for _, r := range results {
		if r.ContractID > 0 {
			contractIDs = append(contractIDs, r.ContractID)
		}
	}
	if len(contractIDs) == 0 {
		return results
	}

	// Prefer fail-closed for this risk class: if contract items cannot be verified,
	// do not surface the result to avoid ghost-market losses.
	itemsByContract := s.esi.FetchContractItemsBatch(contractIDs, scanner.ContractItemsCache, func(done, total int) {})
	filtered := results[:0]
	dropped := 0

	for _, r := range results {
		items, ok := itemsByContract[r.ContractID]
		if !ok {
			dropped++
			continue
		}

		blocked := false
		for _, item := range items {
			if item.Quantity > 0 && engine.IsMarketDisabledTypeID(item.TypeID) {
				blocked = true
				break
			}
		}
		if blocked {
			dropped++
			continue
		}
		filtered = append(filtered, r)
	}

	if dropped > 0 {
		log.Printf("[API] Contracts post-filter: dropped %d/%d results (market-disabled types or unverifiable items)", dropped, len(results))
	}
	return filtered
}

// enrichStructureNames resolves player-structure names in FlipResult slice
// if the user is authenticated. Results with unresolved structure names are
// filtered out (user can't find unnamed structures in-game).
func (s *Server) enrichStructureNames(userID string, results []engine.FlipResult) []engine.FlipResult {
	if s.sessions == nil {
		return results
	}
	token, err := s.sessions.EnsureValidTokenForUser(s.sso, userID)
	if err != nil {
		return results // not authenticated, skip
	}
	structureIDs := make(map[int64]bool)
	for _, r := range results {
		if isPlayerStructure(r.BuyLocationID) {
			structureIDs[r.BuyLocationID] = true
		}
		if isPlayerStructure(r.SellLocationID) {
			structureIDs[r.SellLocationID] = true
		}
	}
	if len(structureIDs) == 0 {
		return results
	}
	s.esi.PrefetchStructureNames(structureIDs, token)

	// Resolve names and track which IDs remain unresolved
	resolved := make(map[int64]string)
	unresolved := make(map[int64]bool)
	for id := range structureIDs {
		name := s.esi.StationName(id)
		if strings.HasPrefix(name, "Structure ") || strings.HasPrefix(name, "Location ") {
			unresolved[id] = true
		} else {
			resolved[id] = name
		}
	}

	// Update names and filter out results with unresolved structures
	filtered := make([]engine.FlipResult, 0, len(results))
	for i := range results {
		if unresolved[results[i].BuyLocationID] || unresolved[results[i].SellLocationID] {
			continue // skip — user can't find this structure in-game
		}
		if name, ok := resolved[results[i].BuyLocationID]; ok {
			results[i].BuyStation = name
		}
		if name, ok := resolved[results[i].SellLocationID]; ok {
			results[i].SellStation = name
		}
		filtered = append(filtered, results[i])
	}
	if dropped := len(results) - len(filtered); dropped > 0 {
		log.Printf("[API] Filtered %d results with unresolved structure names", dropped)
	}
	return filtered
}

// enrichRouteStructureNames resolves player-structure names in RouteResult slice.
// Routes containing hops with unresolved structure names are filtered out.
func (s *Server) enrichRouteStructureNames(userID string, results []engine.RouteResult) []engine.RouteResult {
	if s.sessions == nil {
		return results
	}
	token, err := s.sessions.EnsureValidTokenForUser(s.sso, userID)
	if err != nil {
		return results
	}
	structureIDs := make(map[int64]bool)
	for _, route := range results {
		for _, hop := range route.Hops {
			if isPlayerStructure(hop.LocationID) {
				structureIDs[hop.LocationID] = true
			}
			if isPlayerStructure(hop.DestLocationID) {
				structureIDs[hop.DestLocationID] = true
			}
		}
	}
	if len(structureIDs) == 0 {
		return results
	}
	s.esi.PrefetchStructureNames(structureIDs, token)

	// Resolve names and track which IDs remain unresolved
	resolved := make(map[int64]string)
	unresolved := make(map[int64]bool)
	for id := range structureIDs {
		name := s.esi.StationName(id)
		if strings.HasPrefix(name, "Structure ") || strings.HasPrefix(name, "Location ") {
			unresolved[id] = true
		} else {
			resolved[id] = name
		}
	}

	// Update names and filter out routes with unresolved structures
	filtered := make([]engine.RouteResult, 0, len(results))
	for i := range results {
		skip := false
		for j := range results[i].Hops {
			if unresolved[results[i].Hops[j].LocationID] || unresolved[results[i].Hops[j].DestLocationID] {
				skip = true
				break
			}
			if name, ok := resolved[results[i].Hops[j].LocationID]; ok {
				results[i].Hops[j].StationName = name
			}
			if name, ok := resolved[results[i].Hops[j].DestLocationID]; ok {
				results[i].Hops[j].DestStationName = name
			}
		}
		if !skip {
			filtered = append(filtered, results[i])
		}
	}
	if dropped := len(results) - len(filtered); dropped > 0 {
		log.Printf("[API] Filtered %d routes with unresolved structure names", dropped)
	}
	return filtered
}

// --- Handlers ---

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	sdeLoaded := s.ready
	var systemCount, typeCount int
	if s.sdeData.Load() != nil {
		systemCount = len(s.sdeData.Load().Systems)
		typeCount = len(s.sdeData.Load().Types)
	}
	s.mu.RUnlock()

	esiOK := s.esi.HealthCheck()
	_, lastOK := s.esi.HealthStatus()

	result := map[string]interface{}{
		"sde_loaded":  sdeLoaded,
		"sde_systems": systemCount,
		"sde_types":   typeCount,
		"esi_ok":      esiOK,
	}

	s.sdeStatusFields(result)

	// Add last successful ESI connection time if available
	if !lastOK.IsZero() {
		result["esi_last_ok"] = lastOK.Unix()
	}

	// Why the probe failed (or succeeded with a caveat), so a container
	// operator can read the cause off the UI instead of needing a shell in a
	// distroless image.
	if reason := s.esi.HealthError(); reason != "" {
		result["esi_error"] = reason
	}

	writeJSON(w, result)
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	cfg := s.loadConfigForUser(userID)
	writeJSON(w, cfg)
}

func (s *Server) handleSetConfig(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	cfg := s.loadConfigForUser(userID)

	var patch map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, 400, "invalid json")
		return
	}

	if v, ok := patch["system_name"]; ok {
		json.Unmarshal(v, &cfg.SystemName)
	}
	if v, ok := patch["ignored_system_ids"]; ok {
		json.Unmarshal(v, &cfg.IgnoredSystemIDs)
	}
	if v, ok := patch["cargo_capacity"]; ok {
		json.Unmarshal(v, &cfg.CargoCapacity)
	}
	if v, ok := patch["buy_radius"]; ok {
		json.Unmarshal(v, &cfg.BuyRadius)
	}
	if v, ok := patch["sell_radius"]; ok {
		json.Unmarshal(v, &cfg.SellRadius)
	}
	if v, ok := patch["min_margin"]; ok {
		json.Unmarshal(v, &cfg.MinMargin)
	}
	if v, ok := patch["sales_tax_percent"]; ok {
		json.Unmarshal(v, &cfg.SalesTaxPercent)
	}
	if v, ok := patch["broker_fee_percent"]; ok {
		json.Unmarshal(v, &cfg.BrokerFeePercent)
	}
	if v, ok := patch["split_trade_fees"]; ok {
		json.Unmarshal(v, &cfg.SplitTradeFees)
	}
	if v, ok := patch["buy_broker_fee_percent"]; ok {
		json.Unmarshal(v, &cfg.BuyBrokerFeePercent)
	}
	if v, ok := patch["sell_broker_fee_percent"]; ok {
		json.Unmarshal(v, &cfg.SellBrokerFeePercent)
	}
	if v, ok := patch["buy_sales_tax_percent"]; ok {
		json.Unmarshal(v, &cfg.BuySalesTaxPercent)
	}
	if v, ok := patch["sell_sales_tax_percent"]; ok {
		json.Unmarshal(v, &cfg.SellSalesTaxPercent)
	}
	if v, ok := patch["min_daily_volume"]; ok {
		json.Unmarshal(v, &cfg.MinDailyVolume)
	}
	if v, ok := patch["max_investment"]; ok {
		json.Unmarshal(v, &cfg.MaxInvestment)
	}
	if v, ok := patch["min_item_profit"]; ok {
		json.Unmarshal(v, &cfg.MinItemProfit)
	}
	if v, ok := patch["min_s2b_per_day"]; ok {
		json.Unmarshal(v, &cfg.MinS2BPerDay)
	}
	if v, ok := patch["min_bfs_per_day"]; ok {
		json.Unmarshal(v, &cfg.MinBfSPerDay)
	}
	if v, ok := patch["min_s2b_bfs_ratio"]; ok {
		json.Unmarshal(v, &cfg.MinS2BBfSRatio)
	}
	if v, ok := patch["max_s2b_bfs_ratio"]; ok {
		json.Unmarshal(v, &cfg.MaxS2BBfSRatio)
	}
	if v, ok := patch["min_route_security"]; ok {
		json.Unmarshal(v, &cfg.MinRouteSecurity)
	}
	if v, ok := patch["avg_price_period"]; ok {
		json.Unmarshal(v, &cfg.AvgPricePeriod)
	}
	if v, ok := patch["min_period_roi"]; ok {
		json.Unmarshal(v, &cfg.MinPeriodROI)
	}
	if v, ok := patch["max_dos"]; ok {
		json.Unmarshal(v, &cfg.MaxDOS)
	}
	if v, ok := patch["min_demand_per_day"]; ok {
		json.Unmarshal(v, &cfg.MinDemandPerDay)
	}
	if v, ok := patch["purchase_demand_days"]; ok {
		json.Unmarshal(v, &cfg.PurchaseDemandDays)
	}
	if v, ok := patch["shipping_cost_per_m3_jump"]; ok {
		json.Unmarshal(v, &cfg.ShippingCostPerM3Jump)
	}
	if v, ok := patch["source_regions"]; ok {
		json.Unmarshal(v, &cfg.SourceRegions)
	}
	if v, ok := patch["target_region"]; ok {
		json.Unmarshal(v, &cfg.TargetRegion)
	}
	if v, ok := patch["target_market_system"]; ok {
		json.Unmarshal(v, &cfg.TargetMarketSystem)
	}
	if v, ok := patch["target_market_location_id"]; ok {
		json.Unmarshal(v, &cfg.TargetMarketLocationID)
	}
	if v, ok := patch["category_ids"]; ok {
		json.Unmarshal(v, &cfg.CategoryIDs)
	}
	if v, ok := patch["sell_order_mode"]; ok {
		json.Unmarshal(v, &cfg.SellOrderMode)
	}
	if v, ok := patch["alert_telegram"]; ok {
		json.Unmarshal(v, &cfg.AlertTelegram)
	}
	if v, ok := patch["alert_discord"]; ok {
		json.Unmarshal(v, &cfg.AlertDiscord)
	}
	if v, ok := patch["alert_desktop"]; ok {
		json.Unmarshal(v, &cfg.AlertDesktop)
	}
	if v, ok := patch["alert_telegram_token"]; ok {
		json.Unmarshal(v, &cfg.AlertTelegramToken)
	}
	if v, ok := patch["alert_telegram_chat_id"]; ok {
		json.Unmarshal(v, &cfg.AlertTelegramChatID)
	}
	if v, ok := patch["alert_discord_webhook"]; ok {
		json.Unmarshal(v, &cfg.AlertDiscordWebhook)
	}
	if v, ok := patch["opacity"]; ok {
		json.Unmarshal(v, &cfg.Opacity)
	}
	if v, ok := patch["plex_alerts_enabled"]; ok {
		json.Unmarshal(v, &cfg.PlexAlertsEnabled)
	}
	if v, ok := patch["browser_esi_tokens_disabled"]; ok {
		json.Unmarshal(v, &cfg.BrowserESITokensDisabled)
	}
	if v, ok := patch["plex_alert_below_price"]; ok {
		json.Unmarshal(v, &cfg.PlexAlertBelowPrice)
	}
	if v, ok := patch["plex_alert_above_price"]; ok {
		json.Unmarshal(v, &cfg.PlexAlertAbovePrice)
	}
	if v, ok := patch["plex_alert_on_ccp_sale"]; ok {
		json.Unmarshal(v, &cfg.PlexAlertOnCCPSale)
	}
	if v, ok := patch["plex_alert_on_signal_change"]; ok {
		json.Unmarshal(v, &cfg.PlexAlertOnSignalChange)
	}
	if v, ok := patch["station_system_name"]; ok {
		json.Unmarshal(v, &cfg.StationSystemName)
	}
	if v, ok := patch["station_station_id"]; ok {
		json.Unmarshal(v, &cfg.StationStationID)
	}
	if v, ok := patch["station_discount_bid_target"]; ok {
		json.Unmarshal(v, &cfg.StationDiscountBidTarget)
	}
	if v, ok := patch["station_operator_mode"]; ok {
		json.Unmarshal(v, &cfg.StationOperatorMode)
	}
	if v, ok := patch["station_ignored_categories"]; ok {
		json.Unmarshal(v, &cfg.StationIgnoredCategories)
	}
	if v, ok := patch["pi_factory_system_name"]; ok {
		json.Unmarshal(v, &cfg.PIFactorySystemName)
	}
	if v, ok := patch["pi_factory_station_id"]; ok {
		json.Unmarshal(v, &cfg.PIFactoryStationID)
	}
	if v, ok := patch["pi_factory_poco_tax_pct"]; ok {
		json.Unmarshal(v, &cfg.PIFactoryPocoTaxPct)
	}
	if v, ok := patch["pi_factory_sales_tax_pct"]; ok {
		json.Unmarshal(v, &cfg.PIFactorySalesTaxPct)
	}
	if v, ok := patch["pi_factory_broker_fee_pct"]; ok {
		json.Unmarshal(v, &cfg.PIFactoryBrokerFeePct)
	}
	if v, ok := patch["pi_factory_buffer_days"]; ok {
		json.Unmarshal(v, &cfg.PIFactoryBufferDays)
	}
	if v, ok := patch["pi_factory_launchpad_m3"]; ok {
		json.Unmarshal(v, &cfg.PIFactoryLaunchpadM3)
	}
	if v, ok := patch["orders_prefs_json"]; ok {
		json.Unmarshal(v, &cfg.OrdersPrefsJSON)
	}
	if v, ok := patch["active_preset_ids_json"]; ok {
		json.Unmarshal(v, &cfg.ActivePresetIDsJSON)
	}
	if len(cfg.IgnoredSystemIDs) > 0 {
		s.mu.RLock()
		var systems map[int32]*sde.SolarSystem
		if s.sdeData.Load() != nil {
			systems = s.sdeData.Load().Systems
		}
		s.mu.RUnlock()
		if len(systems) > 0 {
			cfg.IgnoredSystemIDs = normalizeIgnoredSystemIDs(systems, cfg.IgnoredSystemIDs)
		}
	}

	// Validate bounds
	if cfg.CargoCapacity < 0 {
		cfg.CargoCapacity = 0
	}
	if cfg.BuyRadius < 0 {
		cfg.BuyRadius = 0
	}
	if cfg.SellRadius < 0 {
		cfg.SellRadius = 0
	}
	if cfg.MinMargin < 0 {
		cfg.MinMargin = 0
	} else if cfg.MinMargin > 100 {
		cfg.MinMargin = 100
	}
	if cfg.SalesTaxPercent < 0 {
		cfg.SalesTaxPercent = 0
	} else if cfg.SalesTaxPercent > 100 {
		cfg.SalesTaxPercent = 100
	}
	if cfg.BrokerFeePercent < 0 {
		cfg.BrokerFeePercent = 0
	} else if cfg.BrokerFeePercent > 100 {
		cfg.BrokerFeePercent = 100
	}
	if cfg.BuyBrokerFeePercent < 0 {
		cfg.BuyBrokerFeePercent = 0
	} else if cfg.BuyBrokerFeePercent > 100 {
		cfg.BuyBrokerFeePercent = 100
	}
	if cfg.SellBrokerFeePercent < 0 {
		cfg.SellBrokerFeePercent = 0
	} else if cfg.SellBrokerFeePercent > 100 {
		cfg.SellBrokerFeePercent = 100
	}
	if cfg.BuySalesTaxPercent < 0 {
		cfg.BuySalesTaxPercent = 0
	} else if cfg.BuySalesTaxPercent > 100 {
		cfg.BuySalesTaxPercent = 100
	}
	if cfg.SellSalesTaxPercent < 0 {
		cfg.SellSalesTaxPercent = 0
	} else if cfg.SellSalesTaxPercent > 100 {
		cfg.SellSalesTaxPercent = 100
	}
	if cfg.MinDailyVolume < 0 {
		cfg.MinDailyVolume = 0
	}
	if cfg.MaxInvestment < 0 {
		cfg.MaxInvestment = 0
	}
	if cfg.MinItemProfit < 0 {
		cfg.MinItemProfit = 0
	}
	if cfg.MinS2BPerDay < 0 {
		cfg.MinS2BPerDay = 0
	}
	if cfg.MinBfSPerDay < 0 {
		cfg.MinBfSPerDay = 0
	}
	if cfg.MinS2BBfSRatio < 0 {
		cfg.MinS2BBfSRatio = 0
	}
	if cfg.MaxS2BBfSRatio < 0 {
		cfg.MaxS2BBfSRatio = 0
	}
	if cfg.MinRouteSecurity < 0 {
		cfg.MinRouteSecurity = 0
	} else if cfg.MinRouteSecurity > 1 {
		cfg.MinRouteSecurity = 1
	}
	if cfg.AvgPricePeriod <= 0 {
		cfg.AvgPricePeriod = 14
	} else if cfg.AvgPricePeriod > 365 {
		cfg.AvgPricePeriod = 365
	}
	if cfg.MinPeriodROI < 0 {
		cfg.MinPeriodROI = 0
	}
	if cfg.MaxDOS < 0 {
		cfg.MaxDOS = 0
	}
	if cfg.MinDemandPerDay < 0 {
		cfg.MinDemandPerDay = 0
	}
	if cfg.PurchaseDemandDays < 0 {
		cfg.PurchaseDemandDays = 0
	}
	if cfg.ShippingCostPerM3Jump < 0 {
		cfg.ShippingCostPerM3Jump = 0
	}
	if cfg.TargetMarketLocationID < 0 {
		cfg.TargetMarketLocationID = 0
	}
	cfg.TargetRegion = strings.TrimSpace(cfg.TargetRegion)
	cfg.TargetMarketSystem = strings.TrimSpace(cfg.TargetMarketSystem)
	{
		clean := make([]string, 0, len(cfg.SourceRegions))
		seen := make(map[string]bool, len(cfg.SourceRegions))
		for _, name := range cfg.SourceRegions {
			trimmed := strings.TrimSpace(name)
			if trimmed == "" {
				continue
			}
			key := strings.ToLower(trimmed)
			if seen[key] {
				continue
			}
			seen[key] = true
			clean = append(clean, trimmed)
			if len(clean) >= 32 {
				break
			}
		}
		cfg.SourceRegions = clean
	}
	{
		clean := make([]int32, 0, len(cfg.CategoryIDs))
		seen := make(map[int32]bool, len(cfg.CategoryIDs))
		for _, id := range cfg.CategoryIDs {
			if id <= 0 || seen[id] {
				continue
			}
			seen[id] = true
			clean = append(clean, id)
			if len(clean) >= 64 {
				break
			}
		}
		cfg.CategoryIDs = clean
	}
	if cfg.Opacity < 0 {
		cfg.Opacity = 0
	} else if cfg.Opacity > 100 {
		cfg.Opacity = 100
	}
	// Keep at least one alert channel enabled.
	if !cfg.AlertTelegram && !cfg.AlertDiscord && !cfg.AlertDesktop {
		cfg.AlertDesktop = true
	}
	if cfg.PlexAlertBelowPrice < 0 {
		cfg.PlexAlertBelowPrice = 0
	}
	if cfg.PlexAlertAbovePrice < 0 {
		cfg.PlexAlertAbovePrice = 0
	}
	if cfg.StationStationID < 0 {
		cfg.StationStationID = 0
	}
	// The same clamp StationTrading.tsx already applies before it ever hits
	// localStorage: a fraction of the region average, never 0 (buy at
	// nothing) or 1+ (no discount at all).
	if cfg.StationDiscountBidTarget < 0.01 || cfg.StationDiscountBidTarget > 0.99 {
		cfg.StationDiscountBidTarget = 0.5
	}
	{
		clean := make([]int32, 0, len(cfg.StationIgnoredCategories))
		seen := make(map[int32]bool, len(cfg.StationIgnoredCategories))
		for _, id := range cfg.StationIgnoredCategories {
			if id <= 0 || seen[id] {
				continue
			}
			seen[id] = true
			clean = append(clean, id)
		}
		cfg.StationIgnoredCategories = clean
	}
	if cfg.PIFactoryStationID < 0 {
		cfg.PIFactoryStationID = 0
	}
	clampPct := func(v float64) float64 {
		if v < 0 {
			return 0
		}
		if v > 100 {
			return 100
		}
		return v
	}
	cfg.PIFactoryPocoTaxPct = clampPct(cfg.PIFactoryPocoTaxPct)
	cfg.PIFactorySalesTaxPct = clampPct(cfg.PIFactorySalesTaxPct)
	cfg.PIFactoryBrokerFeePct = clampPct(cfg.PIFactoryBrokerFeePct)
	if cfg.PIFactoryBufferDays < 1 {
		cfg.PIFactoryBufferDays = 1
	} else if cfg.PIFactoryBufferDays > 90 {
		cfg.PIFactoryBufferDays = 90
	}
	if cfg.PIFactoryLaunchpadM3 < 0 {
		cfg.PIFactoryLaunchpadM3 = 0
	}
	// Stored opaquely -- ordersPrefs.ts already validates its own shape on
	// read -- but a bound stops one bad request from growing the row forever.
	// Discarded rather than truncated: a truncated JSON string is not valid
	// JSON, and a corrupt row is worse than an empty one here.
	if len(cfg.OrdersPrefsJSON) > 8192 {
		cfg.OrdersPrefsJSON = ""
	}
	// A handful of short ids per tab; the same discard-not-truncate rule as
	// OrdersPrefsJSON above.
	if len(cfg.ActivePresetIDsJSON) > 2048 {
		cfg.ActivePresetIDsJSON = ""
	}

	if err := s.saveConfigForUser(userID, cfg); err != nil {
		writeError(w, 500, "failed to save config")
		return
	}
	writeJSON(w, cfg)
}

type alertSendResult struct {
	Sent   []string          `json:"sent"`
	Failed map[string]string `json:"failed,omitempty"`
}

func (s *Server) handleAlertsTest(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	cfg := s.loadConfigForUser(userID)

	var req struct {
		Message string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
		writeError(w, 400, "invalid json")
		return
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		msg = fmt.Sprintf("EVE Flipper test alert (%s)", time.Now().Format(time.RFC3339))
	}
	if len(msg) > 500 {
		msg = msg[:500]
	}

	res := s.sendConfiguredExternalAlerts(cfg, msg)
	writeJSON(w, res)
}

func (s *Server) sendConfiguredExternalAlerts(cfg *config.Config, message string) alertSendResult {
	out := alertSendResult{
		Sent:   []string{},
		Failed: map[string]string{},
	}
	if cfg == nil {
		out.Failed["config"] = "config is not loaded"
		return out
	}

	if cfg.AlertTelegram {
		if strings.TrimSpace(cfg.AlertTelegramToken) == "" || strings.TrimSpace(cfg.AlertTelegramChatID) == "" {
			out.Failed["telegram"] = "telegram token/chat_id not configured"
		} else if err := sendTelegramAlert(cfg.AlertTelegramToken, cfg.AlertTelegramChatID, message); err != nil {
			out.Failed["telegram"] = err.Error()
		} else {
			out.Sent = append(out.Sent, "telegram")
		}
	}
	if cfg.AlertDiscord {
		if strings.TrimSpace(cfg.AlertDiscordWebhook) == "" {
			out.Failed["discord"] = "discord webhook not configured"
		} else if err := sendDiscordAlert(cfg.AlertDiscordWebhook, message); err != nil {
			out.Failed["discord"] = err.Error()
		} else {
			out.Sent = append(out.Sent, "discord")
		}
	}
	if len(out.Failed) == 0 {
		out.Failed = nil
	}
	return out
}

// telegramBotTokenPattern is the shape of a Telegram bot token: the bot's
// numeric ID, a colon, and a URL-safe secret.
var telegramBotTokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)

func sendTelegramAlert(token, chatID, message string) error {
	token = strings.TrimSpace(token)
	if !telegramBotTokenPattern.MatchString(token) {
		// The token goes into the URL path; refuse anything that could
		// steer the request to another path on the API.
		return fmt.Errorf("telegram bot token is not in the form 123456:ABC-xyz")
	}
	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", token)
	body, _ := json.Marshal(map[string]any{
		"chat_id":                  strings.TrimSpace(chatID),
		"text":                     message,
		"disable_web_page_preview": true,
	})
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("telegram http %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func sendDiscordAlert(webhookURL, message string) error {
	safeURL, err := validateDiscordWebhookURL(webhookURL)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{
		"content": message,
	})
	req, err := http.NewRequest(http.MethodPost, safeURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// Discord webhook usually returns 204 No Content.
	if resp.StatusCode != http.StatusNoContent && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("discord http %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func validateDiscordWebhookURL(rawURL string) (string, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return "", fmt.Errorf("discord webhook URL is empty")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("invalid discord webhook URL")
	}
	if u.Scheme != "https" {
		return "", fmt.Errorf("discord webhook URL must use https")
	}
	if u.User != nil {
		return "", fmt.Errorf("discord webhook URL must not include credentials")
	}
	if port := strings.TrimSpace(u.Port()); port != "" && port != "443" {
		return "", fmt.Errorf("discord webhook URL must use the default https port")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host != "discord.com" && host != "discordapp.com" {
		return "", fmt.Errorf("discord webhook URL host is not allowed")
	}
	if !strings.HasPrefix(u.EscapedPath(), "/api/webhooks/") {
		return "", fmt.Errorf("discord webhook URL path is not allowed")
	}
	return u.String(), nil
}

func (s *Server) handleGetSystems(w http.ResponseWriter, r *http.Request) {
	type systemInfo struct {
		ID       int32   `json:"id"`
		Name     string  `json:"name"`
		Security float64 `json:"security"`
		RegionID int32   `json:"region_id"`
	}
	type systemsResponse struct {
		Systems []systemInfo `json:"systems"`
	}

	if !s.isReady() {
		writeJSON(w, systemsResponse{Systems: []systemInfo{}})
		return
	}

	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}

	s.mu.RLock()
	systems := s.sdeData.Load().Systems
	s.mu.RUnlock()

	rows := make([]systemInfo, 0, len(systems))
	for _, sys := range systems {
		if sys == nil {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(sys.Name), query) {
			continue
		}
		rows = append(rows, systemInfo{
			ID:       sys.ID,
			Name:     sys.Name,
			Security: sys.Security,
			RegionID: sys.RegionID,
		})
	}

	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Name == rows[j].Name {
			return rows[i].ID < rows[j].ID
		}
		return rows[i].Name < rows[j].Name
	})
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}

	writeJSON(w, systemsResponse{Systems: rows})
}

func (s *Server) handleAutocomplete(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if q == "" || !s.isReady() {
		writeJSON(w, map[string][]string{"systems": {}})
		return
	}

	s.mu.RLock()
	names := s.sdeData.Load().SystemNames
	s.mu.RUnlock()

	var prefix, contains []string
	for _, name := range names {
		lower := strings.ToLower(name)
		if strings.HasPrefix(lower, q) {
			prefix = append(prefix, name)
		} else if strings.Contains(lower, q) {
			contains = append(contains, name)
		}
	}

	result := append(prefix, contains...)
	if len(result) > 15 {
		result = result[:15]
	}

	writeJSON(w, map[string][]string{"systems": result})
}

func (s *Server) handleRegionAutocomplete(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if q == "" || !s.isReady() {
		writeJSON(w, map[string][]string{"regions": {}})
		return
	}

	s.mu.RLock()
	regions := s.sdeData.Load().Regions
	systems := s.sdeData.Load().Systems
	s.mu.RUnlock()

	seen := map[string]bool{}
	var prefix, contains, bySystem []string
	for _, region := range regions {
		lower := strings.ToLower(region.Name)
		if strings.HasPrefix(lower, q) {
			prefix = append(prefix, region.Name)
			seen[region.Name] = true
		} else if strings.Contains(lower, q) {
			contains = append(contains, region.Name)
			seen[region.Name] = true
		}
	}

	// Also match by system name → suggest the region that system belongs to
	for _, sys := range systems {
		if strings.HasPrefix(strings.ToLower(sys.Name), q) {
			if r, ok := regions[sys.RegionID]; ok && !seen[r.Name] {
				bySystem = append(bySystem, r.Name+" ("+sys.Name+")")
				seen[r.Name] = true
			}
		}
	}

	result := append(prefix, contains...)
	result = append(result, bySystem...)
	if len(result) > 15 {
		result = result[:15]
	}

	writeJSON(w, map[string][]string{"regions": result})
}

func normalizeIgnoredSystemIDs(systems map[int32]*sde.SolarSystem, ids []int32) []int32 {
	if len(ids) == 0 || len(systems) == 0 {
		return nil
	}
	seen := make(map[int32]bool, len(ids))
	out := make([]int32, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := systems[id]; !ok {
			continue
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func ignoredSystemSet(systems map[int32]*sde.SolarSystem, ids []int32) map[int32]bool {
	normalized := normalizeIgnoredSystemIDs(systems, ids)
	if len(normalized) == 0 {
		return nil
	}
	out := make(map[int32]bool, len(normalized))
	for _, id := range normalized {
		out[id] = true
	}
	return out
}

// ignoredCategorySet turns a request-supplied list of category IDs into a
// lookup set the engine can consult per order. Returns nil for empty input.
func ignoredCategorySet(ids []int32) map[int32]bool {
	if len(ids) == 0 {
		return nil
	}
	out := make(map[int32]bool, len(ids))
	for _, id := range ids {
		if id > 0 {
			out[id] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

type scanRequest struct {
	SystemName           string  `json:"system_name"`
	IgnoredSystemIDs     []int32 `json:"ignored_system_ids"`
	CargoCapacity        float64 `json:"cargo_capacity"`
	BuyRadius            int     `json:"buy_radius"`
	SellRadius           int     `json:"sell_radius"`
	MinMargin            float64 `json:"min_margin"`
	SalesTaxPercent      float64 `json:"sales_tax_percent"`
	BrokerFeePercent     float64 `json:"broker_fee_percent"` // 0 = instant trades (no broker fee); >0 = applied to both sides
	SplitTradeFees       bool    `json:"split_trade_fees"`
	BuyBrokerFeePercent  float64 `json:"buy_broker_fee_percent"`
	SellBrokerFeePercent float64 `json:"sell_broker_fee_percent"`
	BuySalesTaxPercent   float64 `json:"buy_sales_tax_percent"`
	SellSalesTaxPercent  float64 `json:"sell_sales_tax_percent"`
	// Advanced filters
	MinDailyVolume         int64    `json:"min_daily_volume"`
	MaxInvestment          float64  `json:"max_investment"`
	MinItemProfit          float64  `json:"min_item_profit"`
	MinPeriodROI           float64  `json:"min_period_roi"`
	MaxDOS                 float64  `json:"max_dos"`
	MinDemandPerDay        float64  `json:"min_demand_per_day"`
	PurchaseDemandDays     float64  `json:"purchase_demand_days"`
	MinS2BPerDay           float64  `json:"min_s2b_per_day"`
	MinBfSPerDay           float64  `json:"min_bfs_per_day"`
	MinS2BBfSRatio         float64  `json:"min_s2b_bfs_ratio"`
	MaxS2BBfSRatio         float64  `json:"max_s2b_bfs_ratio"`
	AvgPricePeriod         int      `json:"avg_price_period"`
	ShippingCostPerM3Jump  float64  `json:"shipping_cost_per_m3_jump"`
	MinRouteSecurity       float64  `json:"min_route_security"`        // 0 = all; 0.45 = highsec only; 0.7 = min 0.7
	SourceRegions          []string `json:"source_regions"`            // Optional source region names (e.g. ["The Forge","Domain"]).
	TargetRegion           string   `json:"target_region"`             // Empty = search all by radius; region name = search only in that region
	TargetMarketSystem     string   `json:"target_market_system"`      // Optional destination marketplace system.
	TargetMarketLocationID int64    `json:"target_market_location_id"` // Optional destination marketplace location_id.
	RestrictToTargetMarket *bool    `json:"restrict_to_target_market"` // false = ignore target_market_system/location for radius scans
	// Contract-specific filters
	MinContractPrice           float64 `json:"min_contract_price"`
	MaxContractMargin          float64 `json:"max_contract_margin"`
	MinPricedRatio             float64 `json:"min_priced_ratio"`
	RequireHistory             bool    `json:"require_history"`
	ContractInstantLiquidation bool    `json:"contract_instant_liquidation"`
	ContractHoldDays           int     `json:"contract_hold_days"`
	ContractTargetConfidence   float64 `json:"contract_target_confidence"`
	ExcludeRigsWithShip        bool    `json:"exclude_rigs_with_ship"`
	// Category filter for regional day trader (empty = all categories)
	CategoryIDs []int32 `json:"category_ids"`
	// Sell-order mode: use target lowest sell price instead of highest buy order price
	SellOrderMode bool `json:"sell_order_mode"`
	// Regional diagnostic mode: include capped rejected regional-day rows with reason/status metadata.
	RegionalDiagnosticMode bool `json:"regional_diagnostic_mode"`
	// Player structures
	IncludeStructures bool `json:"include_structures"`
}

func (s *Server) parseScanParams(req scanRequest) (engine.ScanParams, error) {
	if !s.isReady() {
		return engine.ScanParams{}, fmt.Errorf("SDE not loaded yet")
	}

	s.mu.RLock()
	systemID, ok := s.sdeData.Load().SystemByName[strings.ToLower(req.SystemName)]
	ignoredSystemIDs := normalizeIgnoredSystemIDs(s.sdeData.Load().Systems, req.IgnoredSystemIDs)

	// Parse target region if specified.
	var targetRegionID int32
	var targetMarketSystemID int32
	var targetMarketLocationID int64
	sourceRegionIDs := make([]int32, 0, len(req.SourceRegions))
	sourceRegionSeen := make(map[int32]bool, len(req.SourceRegions))
	for _, sourceRegionName := range req.SourceRegions {
		name := strings.TrimSpace(sourceRegionName)
		if name == "" {
			continue
		}
		rid, regionOK := s.sdeData.Load().RegionByName[strings.ToLower(name)]
		if !regionOK {
			s.mu.RUnlock()
			return engine.ScanParams{}, fmt.Errorf("source region not found: %s", sourceRegionName)
		}
		if !sourceRegionSeen[rid] {
			sourceRegionSeen[rid] = true
			sourceRegionIDs = append(sourceRegionIDs, rid)
		}
	}
	targetRegionName := strings.TrimSpace(req.TargetRegion)
	if targetRegionName != "" {
		rid, regionOK := s.sdeData.Load().RegionByName[strings.ToLower(targetRegionName)]
		if regionOK {
			targetRegionID = rid
		} else {
			s.mu.RUnlock()
			return engine.ScanParams{}, fmt.Errorf("region not found: %s", req.TargetRegion)
		}
	}
	restrictToTargetMarket := req.RestrictToTargetMarket == nil || *req.RestrictToTargetMarket
	if restrictToTargetMarket {
		targetMarketLocationID = req.TargetMarketLocationID
	}
	if restrictToTargetMarket && strings.TrimSpace(req.TargetMarketSystem) != "" {
		sid, systemOK := s.sdeData.Load().SystemByName[strings.ToLower(strings.TrimSpace(req.TargetMarketSystem))]
		if !systemOK {
			s.mu.RUnlock()
			return engine.ScanParams{}, fmt.Errorf("target market system not found: %s", req.TargetMarketSystem)
		}
		targetMarketSystemID = sid
		// A concrete destination marketplace system implies its region.
		// Force region scope to that region to avoid conflicting combinations.
		if sys, okSys := s.sdeData.Load().Systems[targetMarketSystemID]; okSys {
			targetRegionID = sys.RegionID
		}
	}
	s.mu.RUnlock()

	if !ok {
		return engine.ScanParams{}, fmt.Errorf("system not found: %s", req.SystemName)
	}

	return engine.ScanParams{
		CurrentSystemID:            systemID,
		IgnoredSystemIDs:           ignoredSystemIDs,
		CargoCapacity:              req.CargoCapacity,
		BuyRadius:                  req.BuyRadius,
		SellRadius:                 req.SellRadius,
		MinMargin:                  req.MinMargin,
		SalesTaxPercent:            req.SalesTaxPercent,
		BrokerFeePercent:           req.BrokerFeePercent,
		SplitTradeFees:             req.SplitTradeFees,
		BuyBrokerFeePercent:        req.BuyBrokerFeePercent,
		SellBrokerFeePercent:       req.SellBrokerFeePercent,
		BuySalesTaxPercent:         req.BuySalesTaxPercent,
		SellSalesTaxPercent:        req.SellSalesTaxPercent,
		MinDailyVolume:             req.MinDailyVolume,
		MaxInvestment:              req.MaxInvestment,
		MinItemProfit:              req.MinItemProfit,
		MinPeriodROI:               req.MinPeriodROI,
		MaxDOS:                     req.MaxDOS,
		MinDemandPerDay:            req.MinDemandPerDay,
		PurchaseDemandDays:         req.PurchaseDemandDays,
		MinS2BPerDay:               req.MinS2BPerDay,
		MinBfSPerDay:               req.MinBfSPerDay,
		MinS2BBfSRatio:             req.MinS2BBfSRatio,
		MaxS2BBfSRatio:             req.MaxS2BBfSRatio,
		AvgPricePeriod:             req.AvgPricePeriod,
		ShippingCostPerM3Jump:      req.ShippingCostPerM3Jump,
		SourceRegionIDs:            sourceRegionIDs,
		TargetMarketSystemID:       targetMarketSystemID,
		TargetMarketLocationID:     targetMarketLocationID,
		MinRouteSecurity:           req.MinRouteSecurity,
		TargetRegionID:             targetRegionID,
		MinContractPrice:           req.MinContractPrice,
		MaxContractMargin:          req.MaxContractMargin,
		MinPricedRatio:             req.MinPricedRatio,
		RequireHistory:             req.RequireHistory,
		ContractInstantLiquidation: req.ContractInstantLiquidation,
		ContractHoldDays:           req.ContractHoldDays,
		ContractTargetConfidence:   req.ContractTargetConfidence,
		ExcludeRigsWithShip:        req.ExcludeRigsWithShip,
		CategoryIDs:                req.CategoryIDs,
		SellOrderMode:              req.SellOrderMode,
		RegionalDiagnosticMode:     req.RegionalDiagnosticMode,
		IncludeStructures:          req.IncludeStructures,
	}, nil
}

func mergeRegionSet(dst, src map[int32]bool) {
	if dst == nil || len(src) == 0 {
		return
	}
	for regionID := range src {
		dst[regionID] = true
	}
}

func mergeRegionIDs(dst map[int32]bool, ids []int32) {
	if dst == nil || len(ids) == 0 {
		return
	}
	for _, regionID := range ids {
		if regionID > 0 {
			dst[regionID] = true
		}
	}
}

func (s *Server) regionsWithinRadius(systemID int32, radius int, minSec float64) map[int32]bool {
	out := make(map[int32]bool)
	if systemID == 0 {
		return out
	}
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData == nil || sdeData.Universe == nil {
		return out
	}

	var systems map[int32]int
	if minSec > 0 {
		systems = sdeData.Universe.SystemsWithinRadiusMinSecurity(systemID, radius, minSec)
	} else {
		systems = sdeData.Universe.SystemsWithinRadius(systemID, radius)
	}
	regions := sdeData.Universe.RegionsInSet(systems)
	for regionID := range regions {
		out[regionID] = true
	}
	return out
}

func (s *Server) regionScopeForFlipScan(params engine.ScanParams, multiRegion bool) map[int32]bool {
	out := make(map[int32]bool)
	// SourceRegionIDs are a regional-trade concept; radius scan keeps classic buy-radius scope.
	if multiRegion && len(params.SourceRegionIDs) > 0 {
		mergeRegionIDs(out, params.SourceRegionIDs)
	} else {
		mergeRegionSet(out, s.regionsWithinRadius(params.CurrentSystemID, params.BuyRadius, params.MinRouteSecurity))
	}
	if multiRegion && params.TargetRegionID > 0 {
		out[params.TargetRegionID] = true
		return out
	}
	mergeRegionSet(out, s.regionsWithinRadius(params.CurrentSystemID, params.SellRadius, params.MinRouteSecurity))
	return out
}

func (s *Server) flipScanRegionScopes(params engine.ScanParams, multiRegion bool) (map[int32]bool, map[int32]bool) {
	buyRegions := make(map[int32]bool)
	sellRegions := make(map[int32]bool)

	// Source regions are used only in multi-region/regional-day flows.
	if multiRegion && len(params.SourceRegionIDs) > 0 {
		mergeRegionIDs(buyRegions, params.SourceRegionIDs)
	} else {
		mergeRegionSet(
			buyRegions,
			s.regionsWithinRadius(params.CurrentSystemID, params.BuyRadius, params.MinRouteSecurity),
		)
	}

	if multiRegion && params.TargetRegionID > 0 {
		sellRegions[params.TargetRegionID] = true
	} else {
		mergeRegionSet(
			sellRegions,
			s.regionsWithinRadius(params.CurrentSystemID, params.SellRadius, params.MinRouteSecurity),
		)
	}

	return buyRegions, sellRegions
}

func (s *Server) stationCacheMetaForFlipScan(
	params engine.ScanParams,
	multiRegion bool,
	includeSourceBuy bool,
) stationCacheMeta {
	buyRegions, sellRegions := s.flipScanRegionScopes(params, multiRegion)
	regionUnion := mergeRegionSets(buyRegions, sellRegions)

	if s == nil || s.esi == nil {
		return stationCacheMeta{Regions: len(regionUnion)}
	}

	// Scanner dependencies:
	// - sell orders are used from BOTH source (buy) and destination (sell) region sets
	//   (destination sell-book is used for S2B/BfS and sell-order mode metrics).
	// - buy orders are used from destination (sell) region set.
	// - optionally, source-side buy orders are used when private-structure discovery is enabled.
	sellTypeRegions := mergeRegionSets(buyRegions, sellRegions)
	buyTypeRegions := mergeRegionSets(sellRegions)
	if includeSourceBuy {
		buyTypeRegions = mergeRegionSets(buyTypeRegions, buyRegions)
	}

	sellWindow := s.esi.OrderCacheWindow(mapRegionIDSet(sellTypeRegions), "sell")
	buyWindow := s.esi.OrderCacheWindow(mapRegionIDSet(buyTypeRegions), "buy")

	return stationCacheMetaFromWindows(len(regionUnion), sellWindow, buyWindow)
}

func (s *Server) regionScopeForContractScan(params engine.ScanParams) map[int32]bool {
	// Contracts are sourced from buy-side radius but liquidation can depend on sell-side market context.
	out := make(map[int32]bool)
	mergeRegionSet(out, s.regionsWithinRadius(params.CurrentSystemID, params.BuyRadius, params.MinRouteSecurity))
	mergeRegionSet(out, s.regionsWithinRadius(params.CurrentSystemID, params.SellRadius, params.MinRouteSecurity))
	return out
}

func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	userCfg := s.loadConfigForUser(userID)

	var req scanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}

	params, err := s.parseScanParams(req)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if req.IncludeStructures && s.sessions != nil {
		if token, tokenErr := s.sessions.EnsureValidTokenForUser(s.sso, userID); tokenErr == nil {
			params.AccessToken = token
		}
	}
	scanTelemetry := scanRequestTelemetryProps(req)
	s.trackScanStarted(r, "radius", scanTelemetry)

	em, ok := beginNdjson(w, r)
	if !ok {
		return
	}
	defer em.Done()
	sendProgress := em.Progress

	s.mu.RLock()
	scanner := s.scanner.Load()
	s.mu.RUnlock()

	log.Printf("[API] Scan starting: system=%d, cargo=%.0f, buyR=%d, sellR=%d, margin=%.1f, tax=%.1f",
		params.CurrentSystemID, params.CargoCapacity, params.BuyRadius, params.SellRadius, params.MinMargin, params.SalesTaxPercent)

	startTime := time.Now()

	results, err := scanner.Scan(params, sendProgress)
	if err != nil {
		log.Printf("[API] Scan error: %v", err)
		s.trackScanFailed(r, "radius", err, scanTelemetry)
		em.Error(err.Error())
		return
	}

	durationMs := time.Since(startTime).Milliseconds()
	log.Printf("[API] Scan complete: %d results in %dms", len(results), durationMs)

	// Resolve structure names if user enabled the toggle
	if req.IncludeStructures {
		results = s.enrichStructureNames(userID, results)
	} else {
		results = filterFlipResultsExcludeStructures(results)
	}
	results = filterFlipResultsMarketDisabled(results)
	if inventory := s.loadRegionalInventorySnapshot(
		userID,
		params.TargetRegionID,
		params.TargetMarketSystemID,
		params.TargetMarketLocationID,
		sendProgress,
	); inventory != nil {
		engine.EnrichFlipResultsWithInventory(results, inventory)
	}
	cacheMeta := s.stationCacheMetaForFlipScan(
		params,
		false,
		req.IncludeStructures && strings.TrimSpace(params.AccessToken) != "",
	)

	topProfit := 0.0
	totalProfit := 0.0
	for _, r := range results {
		kpiProfit := flipResultKPIProfit(r)
		if kpiProfit > topProfit {
			topProfit = kpiProfit
		}
		totalProfit += kpiProfit
	}
	scanTelemetry["top_profit"] = topProfit
	scanTelemetry["total_profit"] = totalProfit
	s.trackScanFinished(r, "radius", len(results), durationMs, scanTelemetry)
	scanID := s.db.InsertHistoryFull("radius", req.SystemName, len(results), topProfit, totalProfit, durationMs, req)
	go s.db.InsertFlipResults(scanID, results)
	var scanIDPtr *int64
	if scanID > 0 {
		scanIDPtr = &scanID
	}
	go s.processWatchlistAlerts(userID, userCfg, results, scanIDPtr)

	em.Emit(map[string]interface{}{
		"type":       "result",
		"data":       results,
		"count":      len(results),
		"scan_id":    scanID,
		"cache_meta": cacheMeta,
	})
}

func (s *Server) handleScanMultiRegion(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	userCfg := s.loadConfigForUser(userID)

	var req scanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}

	params, err := s.parseScanParams(req)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if req.IncludeStructures && s.sessions != nil {
		if token, tokenErr := s.sessions.EnsureValidTokenForUser(s.sso, userID); tokenErr == nil {
			params.AccessToken = token
		}
	}
	scanTelemetry := scanRequestTelemetryProps(req)
	s.trackScanStarted(r, "region", scanTelemetry)

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "streaming not supported")
		return
	}
	// One locked writer: scan workers report progress concurrently, and an
	// unlocked Fprintf+Flush from two goroutines corrupts the response.
	em := newNdjsonEmitter(w, flusher, r.Context())
	defer em.Done()
	sendProgress := em.Progress

	s.mu.RLock()
	scanner := s.scanner.Load()
	s.mu.RUnlock()

	log.Printf("[API] ScanMultiRegion starting: system=%d, cargo=%.0f, buyR=%d, sellR=%d, include_structures=%t, has_token=%t",
		params.CurrentSystemID,
		params.CargoCapacity,
		params.BuyRadius,
		params.SellRadius,
		req.IncludeStructures,
		strings.TrimSpace(params.AccessToken) != "",
	)

	startTime := time.Now()

	results, err := scanner.ScanMultiRegion(params, sendProgress)
	if err != nil {
		log.Printf("[API] ScanMultiRegion error: %v", err)
		s.trackScanFailed(r, "region", err, scanTelemetry)
		line, _ := json.Marshal(map[string]string{"type": "error", "message": err.Error()})
		em.WriteLine(line)
		return
	}

	durationMs := time.Since(startTime).Milliseconds()
	log.Printf("[API] ScanMultiRegion complete: %d results in %dms", len(results), durationMs)

	// Resolve structure names if user enabled the toggle
	if req.IncludeStructures {
		results = s.enrichStructureNames(userID, results)
	} else {
		results = filterFlipResultsExcludeStructures(results)
	}
	results = filterFlipResultsMarketDisabled(results)
	if inventory := s.loadRegionalInventorySnapshot(
		userID,
		params.TargetRegionID,
		params.TargetMarketSystemID,
		params.TargetMarketLocationID,
		sendProgress,
	); inventory != nil {
		engine.EnrichFlipResultsWithInventory(results, inventory)
	}
	cacheMeta := s.stationCacheMetaForFlipScan(
		params,
		true,
		req.IncludeStructures && strings.TrimSpace(params.AccessToken) != "",
	)

	topProfit := 0.0
	totalProfit := 0.0
	for _, r := range results {
		kpiProfit := flipResultKPIProfit(r)
		if kpiProfit > topProfit {
			topProfit = kpiProfit
		}
		totalProfit += kpiProfit
	}
	scanTelemetry["top_profit"] = topProfit
	scanTelemetry["total_profit"] = totalProfit
	s.trackScanFinished(r, "region", len(results), durationMs, scanTelemetry)
	scanID := s.db.InsertHistoryFull("region", req.SystemName, len(results), topProfit, totalProfit, durationMs, req)
	go s.db.InsertFlipResults(scanID, results)
	var scanIDPtr *int64
	if scanID > 0 {
		scanIDPtr = &scanID
	}
	go s.processWatchlistAlerts(userID, userCfg, results, scanIDPtr)

	line, marshalErr := json.Marshal(map[string]interface{}{
		"type":       "result",
		"data":       results,
		"count":      len(results),
		"scan_id":    scanID,
		"cache_meta": cacheMeta,
	})
	if marshalErr != nil {
		log.Printf("[API] ScanMultiRegion JSON marshal error: %v", marshalErr)
		errLine, _ := json.Marshal(map[string]string{"type": "error", "message": "JSON: " + marshalErr.Error()})
		em.WriteLine(errLine)
		return
	}
	em.WriteLine(line)
}

func (s *Server) handleScanRegionalDay(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	userCfg := s.loadConfigForUser(userID)

	var req scanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}

	params, err := s.parseScanParams(req)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if req.IncludeStructures && s.sessions != nil {
		if token, tokenErr := s.sessions.EnsureValidTokenForUser(s.sso, userID); tokenErr == nil {
			params.AccessToken = token
		}
	}
	if params.TargetMarketSystemID <= 0 {
		writeError(w, 400, "target_market_system is required for regional day trader scan")
		return
	}
	scanTelemetry := scanRequestTelemetryProps(req)
	s.trackScanStarted(r, "regional_day", scanTelemetry)

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "streaming not supported")
		return
	}

	// One locked writer: scan workers report progress concurrently, and an
	// unlocked Fprintf+Flush from two goroutines corrupts the response.
	em := newNdjsonEmitter(w, flusher, r.Context())
	defer em.Done()
	sendProgress := em.Progress

	s.mu.RLock()
	scanner := s.scanner.Load()
	s.mu.RUnlock()

	log.Printf("[API] ScanRegionalDay starting: system=%d, cargo=%.0f, buyR=%d, targetRegion=%d, period=%d, include_structures=%t, has_token=%t",
		params.CurrentSystemID,
		params.CargoCapacity,
		params.BuyRadius,
		params.TargetRegionID,
		params.AvgPricePeriod,
		req.IncludeStructures,
		strings.TrimSpace(params.AccessToken) != "",
	)

	startTime := time.Now()

	scanParams := params
	if params.RegionalDiagnosticMode {
		scanParams.MinMargin = 0
		scanParams.MaxInvestment = 0
		scanParams.MinDailyVolume = 0
	}
	results, err := scanner.ScanMultiRegion(scanParams, sendProgress)
	if err != nil {
		log.Printf("[API] ScanRegionalDay error: %v", err)
		s.trackScanFailed(r, "regional_day", err, scanTelemetry)
		line, _ := json.Marshal(map[string]string{"type": "error", "message": err.Error()})
		em.WriteLine(line)
		return
	}

	// Resolve structure names if user enabled the toggle
	if req.IncludeStructures {
		results = s.enrichStructureNames(userID, results)
	} else {
		results = filterFlipResultsExcludeStructures(results)
	}
	results = filterFlipResultsMarketDisabled(results)

	inventory := s.loadRegionalInventorySnapshot(
		userID,
		params.TargetRegionID,
		params.TargetMarketSystemID,
		params.TargetMarketLocationID,
		sendProgress,
	)
	hubs, totalItems, targetRegionName, periodDays := scanner.BuildRegionalDayTrader(params, results, inventory, sendProgress)
	dayRows := engine.FlattenRegionalDayHubs(hubs)

	durationMs := time.Since(startTime).Milliseconds()
	log.Printf("[API] ScanRegionalDay complete: hubs=%d items=%d rows=%d raw=%d in %dms",
		len(hubs), totalItems, len(dayRows), len(results), durationMs)

	cacheMeta := s.stationCacheMetaForFlipScan(
		params,
		true,
		req.IncludeStructures && strings.TrimSpace(params.AccessToken) != "",
	)

	topProfit := 0.0
	totalProfit := 0.0
	for _, row := range dayRows {
		kpiProfit := row.DayPeriodProfit
		if kpiProfit == 0 {
			kpiProfit = row.RealProfit
		}
		if kpiProfit == 0 {
			kpiProfit = row.TotalProfit
		}
		if kpiProfit > topProfit {
			topProfit = kpiProfit
		}
		totalProfit += kpiProfit
	}
	if len(dayRows) == 0 {
		for _, r := range results {
			kpiProfit := flipResultKPIProfit(r)
			if kpiProfit > topProfit {
				topProfit = kpiProfit
			}
			totalProfit += kpiProfit
		}
	}
	historyCount := len(dayRows)
	if historyCount == 0 {
		historyCount = len(results)
	}
	scanTelemetry["top_profit"] = topProfit
	scanTelemetry["total_profit"] = totalProfit
	scanTelemetry["target_region_name"] = targetRegionName
	scanTelemetry["period_days"] = periodDays
	scanTelemetry["hub_count"] = len(hubs)
	scanTelemetry["item_count"] = totalItems
	s.trackScanFinished(r, "regional_day", historyCount, durationMs, scanTelemetry)
	scanID := s.db.InsertHistoryFull("region", req.SystemName, historyCount, topProfit, totalProfit, durationMs, req)
	if scanID > 0 && len(dayRows) > 0 {
		go s.db.InsertRegionalDayResults(scanID, dayRows)
	}
	var scanIDPtr *int64
	if scanID > 0 {
		scanIDPtr = &scanID
	}
	alertRows := results
	if len(dayRows) > 0 {
		alertRows = dayRows
	}
	go s.processWatchlistAlerts(userID, userCfg, alertRows, scanIDPtr)

	line, marshalErr := json.Marshal(map[string]interface{}{
		"type":               "result",
		"data":               dayRows,
		"count":              len(dayRows),
		"scan_id":            scanID,
		"cache_meta":         cacheMeta,
		"target_region_name": targetRegionName,
		"period_days":        periodDays,
	})
	if marshalErr != nil {
		log.Printf("[API] ScanRegionalDay JSON marshal error: %v", marshalErr)
		errLine, _ := json.Marshal(map[string]string{"type": "error", "message": "JSON: " + marshalErr.Error()})
		em.WriteLine(errLine)
		return
	}
	em.WriteLine(line)
}

func (s *Server) loadRegionalInventorySnapshot(
	userID string,
	targetRegionID int32,
	targetMarketSystemID int32,
	targetMarketLocationID int64,
	progress func(string),
) *engine.RegionalInventorySnapshot {
	if s.sessions == nil || s.esi == nil || s.sso == nil {
		return nil
	}
	sessions := s.sessions.ListForUser(userID)
	if len(sessions) == 0 {
		return nil
	}
	if progress != nil {
		progress("Loading inventory and active orders...")
	}

	snapshot := &engine.RegionalInventorySnapshot{
		AssetsByType:     make(map[int32]int64),
		ActiveBuyByType:  make(map[int32]int64),
		ActiveSellByType: make(map[int32]int64),
	}
	charactersUsed := 0

	for _, sess := range sessions {
		token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if err != nil {
			continue
		}

		gotAny := false

		orders, orderErr := s.esi.GetCharacterOrders(sess.CharacterID, token)
		if orderErr == nil {
			for _, o := range orders {
				if o.TypeID <= 0 || o.VolumeRemain <= 0 {
					continue
				}
				if targetMarketLocationID > 0 && o.LocationID != targetMarketLocationID {
					continue
				}
				if targetRegionID > 0 && o.RegionID != targetRegionID {
					continue
				}
				if targetMarketSystemID > 0 && targetMarketLocationID == 0 {
					if !s.matchesSystemByLocationID(o.LocationID, targetMarketSystemID) {
						continue
					}
				}
				if o.IsBuyOrder {
					snapshot.ActiveBuyByType[o.TypeID] += int64(o.VolumeRemain)
				} else {
					snapshot.ActiveSellByType[o.TypeID] += int64(o.VolumeRemain)
				}
			}
			gotAny = true
		}

		assets, assetsErr := s.esi.GetCharacterAssets(sess.CharacterID, token)
		if assetsErr == nil {
			assetByItemID := make(map[int64]esi.CharacterAsset, len(assets))
			for _, a := range assets {
				if a.ItemID > 0 {
					assetByItemID[a.ItemID] = a
				}
			}
			for _, a := range assets {
				if a.TypeID <= 0 || a.IsBlueprintCopy {
					continue
				}
				qty := a.Quantity
				if qty <= 0 {
					if a.IsSingleton {
						qty = 1
					} else {
						continue
					}
				}
				rootLocationID := resolveAssetRootLocationID(a.LocationID, assetByItemID)
				if !s.assetLocationMatchesTargetScope(
					rootLocationID,
					targetRegionID,
					targetMarketSystemID,
					targetMarketLocationID,
				) {
					continue
				}
				snapshot.AssetsByType[a.TypeID] += qty
			}
			gotAny = true
		}

		if gotAny {
			charactersUsed++
		}
	}

	if len(snapshot.AssetsByType) == 0 && len(snapshot.ActiveBuyByType) == 0 && len(snapshot.ActiveSellByType) == 0 {
		return nil
	}
	if progress != nil {
		progress(fmt.Sprintf(
			"Inventory synced: %d characters, %d asset types, %d active buy types, %d active sell types",
			charactersUsed,
			len(snapshot.AssetsByType),
			len(snapshot.ActiveBuyByType),
			len(snapshot.ActiveSellByType),
		))
	}
	return snapshot
}

func resolveAssetRootLocationID(locationID int64, byItemID map[int64]esi.CharacterAsset) int64 {
	if locationID <= 0 || len(byItemID) == 0 {
		return locationID
	}
	current := locationID
	seen := make(map[int64]bool, 8)
	for current > 0 && !seen[current] {
		seen[current] = true
		parent, ok := byItemID[current]
		if !ok {
			break
		}
		if parent.LocationID > 0 {
			current = parent.LocationID
		} else {
			break
		}
	}
	return current
}

func (s *Server) assetLocationMatchesTargetScope(
	locationID int64,
	targetRegionID int32,
	targetMarketSystemID int32,
	targetMarketLocationID int64,
) bool {
	if targetMarketLocationID > 0 {
		return locationID == targetMarketLocationID
	}
	if targetMarketSystemID > 0 {
		return s.matchesSystemByLocationID(locationID, targetMarketSystemID)
	}
	if targetRegionID > 0 {
		return s.matchesRegionByLocationID(locationID, targetRegionID)
	}
	return true
}

func (s *Server) matchesSystemByLocationID(locationID int64, systemID int32) bool {
	if locationID <= 0 || systemID <= 0 {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.sdeData.Load() == nil {
		return false
	}
	if st, ok := s.sdeData.Load().Stations[locationID]; ok {
		return st.SystemID == systemID
	}
	if s.esi != nil {
		if sid, ok := s.esi.StructureSystemID(locationID); ok {
			return sid == systemID
		}
	}
	return false
}

func (s *Server) matchesRegionByLocationID(locationID int64, regionID int32) bool {
	if locationID <= 0 || regionID <= 0 {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.sdeData.Load() == nil {
		return false
	}
	if st, ok := s.sdeData.Load().Stations[locationID]; ok {
		if sys, okSys := s.sdeData.Load().Systems[st.SystemID]; okSys {
			return sys.RegionID == regionID
		}
		return false
	}
	if s.esi != nil {
		if sid, ok := s.esi.StructureSystemID(locationID); ok {
			if sys, okSys := s.sdeData.Load().Systems[sid]; okSys {
				return sys.RegionID == regionID
			}
		}
	}
	return false
}

func (s *Server) handleScanContracts(w http.ResponseWriter, r *http.Request) {
	var req scanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}

	params, err := s.parseScanParams(req)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	scanTelemetry := scanRequestTelemetryProps(req)
	s.trackScanStarted(r, "contracts", scanTelemetry)

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "streaming not supported")
		return
	}
	s.mu.RLock()
	scanner := s.scanner.Load()
	s.mu.RUnlock()

	log.Printf("[API] ScanContracts starting: system=%d, buyR=%d, margin=%.1f, tax=%.1f",
		params.CurrentSystemID, params.BuyRadius, params.MinMargin, params.SalesTaxPercent)

	ctx := r.Context()
	startTime := time.Now()

	// One locked writer: contract workers report progress concurrently, and
	// some outlive the handler when the scan is cancelled.
	em := newNdjsonEmitter(w, flusher, ctx)
	defer em.Done()
	results, err := scanner.ScanContractsWithContext(ctx, params, em.Progress)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			log.Printf("[API] ScanContracts canceled: %v", err)
			return
		}
		log.Printf("[API] ScanContracts error: %v", err)
		s.trackScanFailed(r, "contracts", err, scanTelemetry)
		line, _ := json.Marshal(map[string]string{"type": "error", "message": err.Error()})
		em.WriteLine(line)
		return
	}
	if ctx.Err() != nil {
		return
	}

	durationMs := time.Since(startTime).Milliseconds()
	results = s.filterContractResultsMarketDisabled(results)
	log.Printf("[API] ScanContracts complete: %d results in %dms", len(results), durationMs)
	regionIDs := s.regionScopeForContractScan(params)
	cacheMeta := s.stationCacheMetaForRegions(regionIDs)

	topProfit := 0.0
	totalProfit := 0.0
	for _, r := range results {
		kpiProfit := contractResultKPIProfit(r)
		if kpiProfit > topProfit {
			topProfit = kpiProfit
		}
		totalProfit += kpiProfit
	}
	scanTelemetry["top_profit"] = topProfit
	scanTelemetry["total_profit"] = totalProfit
	s.trackScanFinished(r, "contracts", len(results), durationMs, scanTelemetry)
	scanID := s.db.InsertHistoryFull("contracts", req.SystemName, len(results), topProfit, totalProfit, durationMs, req)
	if ctx.Err() == nil {
		go s.db.InsertContractResults(scanID, results)
	}

	line, marshalErr := json.Marshal(map[string]interface{}{
		"type":       "result",
		"data":       results,
		"count":      len(results),
		"scan_id":    scanID,
		"cache_meta": cacheMeta,
	})
	if marshalErr != nil {
		log.Printf("[API] ScanContracts JSON marshal error: %v", marshalErr)
		errLine, _ := json.Marshal(map[string]string{"type": "error", "message": "JSON: " + marshalErr.Error()})
		em.WriteLine(errLine)
		return
	}
	if ctx.Err() != nil {
		return
	}
	em.WriteLine(line)
}

func (s *Server) handleRouteFind(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	var req struct {
		SystemName           string  `json:"system_name"`
		IgnoredSystemIDs     []int32 `json:"ignored_system_ids"`
		TargetSystemName     string  `json:"target_system_name"`
		CargoCapacity        float64 `json:"cargo_capacity"`
		RouteCargoCapacity   float64 `json:"route_cargo_capacity"`
		RouteShipProfile     string  `json:"route_ship_profile"`
		RouteMinutesPerJump  float64 `json:"route_minutes_per_jump"`
		RouteDockMinutes     float64 `json:"route_dock_minutes"`
		RouteSafetyDelayPct  float64 `json:"route_safety_delay_percent"`
		RouteMode            string  `json:"route_mode"`
		MinMargin            float64 `json:"min_margin"`
		MinISKPerJump        float64 `json:"min_isk_per_jump"`
		SalesTaxPercent      float64 `json:"sales_tax_percent"`
		BrokerFeePercent     float64 `json:"broker_fee_percent"`
		SplitTradeFees       bool    `json:"split_trade_fees"`
		BuyBrokerFeePercent  float64 `json:"buy_broker_fee_percent"`
		SellBrokerFeePercent float64 `json:"sell_broker_fee_percent"`
		BuySalesTaxPercent   float64 `json:"buy_sales_tax_percent"`
		SellSalesTaxPercent  float64 `json:"sell_sales_tax_percent"`
		MinHops              int     `json:"min_hops"`
		MaxHops              int     `json:"max_hops"`
		MinRouteSecurity     float64 `json:"min_route_security"` // 0 = all; 0.45 = highsec only; 0.7 = min 0.7
		AllowEmptyHops       bool    `json:"allow_empty_hops"`
		IncludeStructures    bool    `json:"include_structures"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}
	req.SystemName = strings.TrimSpace(req.SystemName)
	req.TargetSystemName = strings.TrimSpace(req.TargetSystemName)
	req.RouteShipProfile = strings.TrimSpace(req.RouteShipProfile)
	req.RouteMode = engine.NormalizeRouteMode(req.RouteMode)
	if req.MinISKPerJump < 0 {
		req.MinISKPerJump = 0
	}
	if req.MinHops < 1 {
		req.MinHops = 2
	}
	if req.MaxHops < req.MinHops {
		req.MaxHops = req.MinHops + 2
	}
	if req.MaxHops > 25 {
		req.MaxHops = 25
	}

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "streaming not supported")
		return
	}
	// One locked writer: scan workers report progress concurrently, and an
	// unlocked Fprintf+Flush from two goroutines corrupts the response.
	em := newNdjsonEmitter(w, flusher, r.Context())
	defer em.Done()
	sendProgress := em.Progress

	s.mu.RLock()
	scanner := s.scanner.Load()
	var systems map[int32]*sde.SolarSystem
	if s.sdeData.Load() != nil {
		systems = s.sdeData.Load().Systems
	}
	ignoredSystemIDs := normalizeIgnoredSystemIDs(systems, req.IgnoredSystemIDs)
	s.mu.RUnlock()

	params := engine.RouteParams{
		SystemName:              req.SystemName,
		IgnoredSystemIDs:        ignoredSystemIDs,
		TargetSystemName:        req.TargetSystemName,
		CargoCapacity:           req.CargoCapacity,
		RouteCargoCapacity:      req.RouteCargoCapacity,
		RouteShipProfile:        req.RouteShipProfile,
		RouteMinutesPerJump:     req.RouteMinutesPerJump,
		RouteDockMinutes:        req.RouteDockMinutes,
		RouteSafetyDelayPercent: req.RouteSafetyDelayPct,
		RouteMode:               req.RouteMode,
		MinMargin:               req.MinMargin,
		MinISKPerJump:           req.MinISKPerJump,
		SalesTaxPercent:         req.SalesTaxPercent,
		BrokerFeePercent:        req.BrokerFeePercent,
		SplitTradeFees:          req.SplitTradeFees,
		BuyBrokerFeePercent:     req.BuyBrokerFeePercent,
		SellBrokerFeePercent:    req.SellBrokerFeePercent,
		BuySalesTaxPercent:      req.BuySalesTaxPercent,
		SellSalesTaxPercent:     req.SellSalesTaxPercent,
		MinHops:                 req.MinHops,
		MaxHops:                 req.MaxHops,
		MinRouteSecurity:        req.MinRouteSecurity,
		AllowEmptyHops:          req.AllowEmptyHops,
		IncludeStructures:       req.IncludeStructures,
	}

	log.Printf(
		"[API] RouteFind: system=%s target=%s mode=%s cargo=%.0f margin=%.1f minISK/jump=%.1f empty=%t hops=%d-%d",
		req.SystemName,
		req.TargetSystemName,
		req.RouteMode,
		req.CargoCapacity,
		req.MinMargin,
		req.MinISKPerJump,
		req.AllowEmptyHops,
		req.MinHops,
		req.MaxHops,
	)
	routeTelemetry := map[string]interface{}{
		"scan_module":   "route",
		"system_name":   req.SystemName,
		"target_system": req.TargetSystemName,
		"route_mode":    req.RouteMode,
		"filters":       req,
	}
	s.trackScanStarted(r, "route", routeTelemetry)

	startTime := time.Now()
	results, err := scanner.FindRoutes(params, sendProgress)
	if err != nil {
		log.Printf("[API] RouteFind error: %v", err)
		s.trackScanFailed(r, "route", err, routeTelemetry)
		line, _ := json.Marshal(map[string]string{"type": "error", "message": err.Error()})
		em.WriteLine(line)
		return
	}

	durationMs := time.Since(startTime).Milliseconds()
	log.Printf("[API] RouteFind complete: %d routes in %dms", len(results), durationMs)

	rawCount := len(results)

	// Resolve structure names if user enabled the toggle
	if req.IncludeStructures {
		results = s.enrichRouteStructureNames(userID, results)
	} else {
		results = filterRouteResultsExcludeStructures(results)
	}
	results = filterRouteResultsMarketDisabled(results)
	results = s.enrichRouteHaulingRisk(results, req.SystemName, req.TargetSystemName, req.MinRouteSecurity, sendProgress)
	engine.EnrichRouteExecutionEstimatesWithProfile(results, engine.RouteExecutionProfileFromParams(params))
	engine.SortRouteResultsByMode(results, req.RouteMode)
	if len(results) != rawCount {
		log.Printf("[API] RouteFind post-filter: raw=%d final=%d (include_structures=%t)", rawCount, len(results), req.IncludeStructures)
		line, _ := json.Marshal(map[string]string{
			"type":    "progress",
			"message": fmt.Sprintf("Filtered routes: %d/%d remain", len(results), rawCount),
		})
		em.WriteLine(line)
	}

	var topProfit, totalProfit float64
	for _, r := range results {
		if r.TotalProfit > topProfit {
			topProfit = r.TotalProfit
		}
		totalProfit += r.TotalProfit
	}
	routeTelemetry["top_profit"] = topProfit
	routeTelemetry["total_profit"] = totalProfit
	routeTelemetry["raw_count"] = rawCount
	s.trackScanFinished(r, "route", len(results), durationMs, routeTelemetry)

	scanID := s.db.InsertHistoryFull("route", req.SystemName, len(results), topProfit, totalProfit, durationMs, req)
	go s.db.InsertRouteResults(scanID, results)

	line, marshalErr := json.Marshal(map[string]interface{}{"type": "result", "data": results, "count": len(results), "scan_id": scanID})
	if marshalErr != nil {
		log.Printf("[API] RouteFind JSON marshal error: %v", marshalErr)
		errLine, _ := json.Marshal(map[string]string{"type": "error", "message": "JSON: " + marshalErr.Error()})
		em.WriteLine(errLine)
		return
	}
	em.WriteLine(line)
}

// --- Watchlist ---

func (s *Server) handleGetWatchlist(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	items := s.db.GetWatchlistForUser(userID)
	filtered := make([]config.WatchlistItem, 0, len(items))
	for _, it := range items {
		if engine.IsMarketDisabledTypeID(it.TypeID) {
			continue
		}
		filtered = append(filtered, it)
	}
	writeJSON(w, filtered)
}

func (s *Server) handleAddWatchlist(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	var item config.WatchlistItem
	if err := json.NewDecoder(r.Body).Decode(&item); err != nil {
		writeError(w, 400, "invalid json")
		return
	}

	// Validate type_id against SDE
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData != nil {
		if _, ok := sdeData.Types[item.TypeID]; !ok {
			writeError(w, 400, fmt.Sprintf("unknown type_id %d", item.TypeID))
			return
		}
		// Use canonical SDE name if client didn't provide one
		if item.TypeName == "" {
			item.TypeName = sdeData.Types[item.TypeID].Name
		}
	}

	if item.AlertMetric == "" {
		item.AlertMetric = "margin_percent"
	}
	if item.AlertThreshold <= 0 && item.AlertMinMargin > 0 {
		item.AlertThreshold = item.AlertMinMargin
	}
	if engine.IsMarketDisabledTypeID(item.TypeID) {
		writeError(w, 400, "type_id is market-disabled")
		return
	}
	if item.AlertThreshold > 0 && !item.AlertEnabled {
		item.AlertEnabled = true
	}

	item.AddedAt = time.Now().Format(time.RFC3339)
	inserted := s.db.AddWatchlistItemForUser(userID, item)

	type addResponse struct {
		Items    []config.WatchlistItem `json:"items"`
		Inserted bool                   `json:"inserted"`
	}
	items := s.db.GetWatchlistForUser(userID)
	filtered := make([]config.WatchlistItem, 0, len(items))
	for _, it := range items {
		if engine.IsMarketDisabledTypeID(it.TypeID) {
			continue
		}
		filtered = append(filtered, it)
	}
	writeJSON(w, addResponse{
		Items:    filtered,
		Inserted: inserted,
	})
}

func (s *Server) handleDeleteWatchlist(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	idStr := r.PathValue("typeID")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		writeError(w, 400, "invalid type_id")
		return
	}
	s.db.DeleteWatchlistItemForUser(userID, int32(id))
	items := s.db.GetWatchlistForUser(userID)
	filtered := make([]config.WatchlistItem, 0, len(items))
	for _, it := range items {
		if engine.IsMarketDisabledTypeID(it.TypeID) {
			continue
		}
		filtered = append(filtered, it)
	}
	writeJSON(w, filtered)
}

func (s *Server) handleUpdateWatchlist(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	idStr := r.PathValue("typeID")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		writeError(w, 400, "invalid type_id")
		return
	}
	var body struct {
		AlertMinMargin float64 `json:"alert_min_margin"`
		AlertEnabled   bool    `json:"alert_enabled"`
		AlertMetric    string  `json:"alert_metric"`
		AlertThreshold float64 `json:"alert_threshold"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, 400, "invalid json")
		return
	}

	switch body.AlertMetric {
	case "", "margin_percent", "total_profit", "profit_per_unit", "daily_volume":
		// ok
	default:
		writeError(w, 400, "invalid alert_metric")
		return
	}
	if body.AlertThreshold < 0 {
		writeError(w, 400, "alert_threshold must be >= 0")
		return
	}

	alertMetric := body.AlertMetric
	if alertMetric == "" {
		alertMetric = "margin_percent"
	}
	alertThreshold := body.AlertThreshold
	alertEnabled := body.AlertEnabled

	// Backward-compatible behavior for old clients sending only alert_min_margin.
	if alertThreshold <= 0 && body.AlertMinMargin > 0 {
		alertMetric = "margin_percent"
		alertThreshold = body.AlertMinMargin
		alertEnabled = true
	}

	s.db.UpdateWatchlistItemForUser(userID, int32(id), body.AlertMinMargin, alertEnabled, alertMetric, alertThreshold)
	items := s.db.GetWatchlistForUser(userID)
	filtered := make([]config.WatchlistItem, 0, len(items))
	for _, it := range items {
		if engine.IsMarketDisabledTypeID(it.TypeID) {
			continue
		}
		filtered = append(filtered, it)
	}
	writeJSON(w, filtered)
}

func (s *Server) handleGetAlertHistory(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	// Optional filter by type_id
	typeIDStr := r.URL.Query().Get("type_id")
	var typeID int32
	if typeIDStr != "" {
		id, err := strconv.Atoi(typeIDStr)
		if err != nil {
			writeError(w, 400, "invalid type_id")
			return
		}
		typeID = int32(id)
	}

	// Optional limit
	limitStr := r.URL.Query().Get("limit")
	limit := 100 // default
	if limitStr != "" {
		l, err := strconv.Atoi(limitStr)
		if err != nil || l < 0 {
			writeError(w, 400, "invalid limit")
			return
		}
		if l > 0 {
			limit = l
		}
	}

	// Optional offset
	offsetStr := r.URL.Query().Get("offset")
	offset := 0
	if offsetStr != "" {
		o, err := strconv.Atoi(offsetStr)
		if err != nil || o < 0 {
			writeError(w, 400, "invalid offset")
			return
		}
		offset = o
	}

	history, err := s.db.GetAlertHistoryPageForUser(userID, typeID, limit, offset)
	if err != nil {
		log.Printf("[API] Failed to get alert history: %v", err)
		writeError(w, 500, "failed to retrieve alert history")
		return
	}

	writeJSON(w, history)
}

// --- Station Trading ---

func (s *Server) handleScanStation(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	userCfg := s.loadConfigForUser(userID)

	var req struct {
		StationID            int64   `json:"station_id"`  // 0 = all stations
		RegionID             int32   `json:"region_id"`   // required
		SystemName           string  `json:"system_name"` // for radius-based scan
		IgnoredSystemIDs     []int32 `json:"ignored_system_ids"`
		Radius               int     `json:"radius"` // 0 = single system
		MinMargin            float64 `json:"min_margin"`
		SalesTaxPercent      float64 `json:"sales_tax_percent"`
		BrokerFee            float64 `json:"broker_fee"`
		CTSProfile           string  `json:"cts_profile"`
		SplitTradeFees       bool    `json:"split_trade_fees"`
		BuyBrokerFeePercent  float64 `json:"buy_broker_fee_percent"`
		SellBrokerFeePercent float64 `json:"sell_broker_fee_percent"`
		BuySalesTaxPercent   float64 `json:"buy_sales_tax_percent"`
		SellSalesTaxPercent  float64 `json:"sell_sales_tax_percent"`
		MinDailyVolume       int64   `json:"min_daily_volume"`
		// EVE Guru Profit Filters
		MinItemProfit   float64 `json:"min_item_profit"`
		MinDailyProfit  float64 `json:"min_daily_profit"`
		MinExpectedPnL  float64 `json:"min_expected_pnl"`
		MinDemandPerDay float64 `json:"min_demand_per_day"` // legacy alias for min_s2b_per_day
		MinS2BPerDay    float64 `json:"min_s2b_per_day"`
		MinBfSPerDay    float64 `json:"min_bfs_per_day"`
		// Risk Profile
		AvgPricePeriod     int     `json:"avg_price_period"`
		MinPeriodROI       float64 `json:"min_period_roi"`
		BvSRatioMin        float64 `json:"bvs_ratio_min"`
		BvSRatioMax        float64 `json:"bvs_ratio_max"`
		MaxPVI             float64 `json:"max_pvi"`
		MaxSDS             int     `json:"max_sds"`
		LimitBuyToPriceLow bool    `json:"limit_buy_to_price_low"`
		FlagExtremePrices  bool    `json:"flag_extreme_prices"`
		// Player structures
		IncludeStructures bool    `json:"include_structures"`
		StructureIDs      []int64 `json:"structure_ids"`
		// ExcludeCosmetics drops SKINs and Apparel before scoring.
		ExcludeCosmetics bool `json:"exclude_cosmetics"`
		// IgnoredCategoryIDs drops any type in these SDE categories before scoring.
		IgnoredCategoryIDs []int32 `json:"ignored_category_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "streaming not supported")
		return
	}

	s.mu.RLock()
	scanner := s.scanner.Load()
	s.mu.RUnlock()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	// One locked writer: the station scan reports progress from worker
	// goroutines, and an unlocked Fprintf+Flush from two of them corrupts
	// the response. A disconnected client cancels r.Context(), and so ctx.
	em := newNdjsonEmitter(w, flusher, ctx)
	defer em.Done()
	const streamAlive = true
	progressFn := em.Progress

	// Build StationIDs and RegionIDs based on request params
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()

	stationIDs := make(map[int64]bool)
	regionIDs := make(map[int32]bool)
	allowedSystemsByRegion := make(map[int32]map[int32]bool)
	ignoredSystems := ignoredSystemSet(sdeData.Systems, req.IgnoredSystemIDs)
	historyLabel := ""
	radiusMode := req.Radius > 0 && req.SystemName != ""
	singleStationMode := !radiusMode && req.StationID > 0
	allStationsMode := !radiusMode && !singleStationMode
	var runtimeMarketSystemID int32
	var runtimeMarketLocationID int64

	if radiusMode {
		// Radius-based scan: find all systems within radius, collect their stations
		systemID, ok := sdeData.SystemByName[strings.ToLower(req.SystemName)]
		if !ok {
			writeError(w, 400, "unknown system")
			return
		}
		runtimeMarketSystemID = systemID
		systems := sdeData.Universe.SystemsWithinRadius(systemID, req.Radius)
		for ignoredID := range ignoredSystems {
			delete(systems, ignoredID)
		}
		for _, st := range sdeData.Stations {
			if _, inRange := systems[st.SystemID]; inRange {
				stationIDs[st.ID] = true
			}
		}
		for sysID := range systems {
			if sys, ok2 := sdeData.Systems[sysID]; ok2 {
				regionIDs[sys.RegionID] = true
				sysSet, exists := allowedSystemsByRegion[sys.RegionID]
				if !exists {
					sysSet = make(map[int32]bool)
					allowedSystemsByRegion[sys.RegionID] = sysSet
				}
				sysSet[sysID] = true
			}
		}
		historyLabel = fmt.Sprintf("%s +%d jumps", req.SystemName, req.Radius)
	} else if singleStationMode {
		// Single station (NPC or structure)
		if st, ok := sdeData.Stations[req.StationID]; !(ok && ignoredSystems[st.SystemID]) {
			stationIDs[req.StationID] = true
		}
		runtimeMarketLocationID = req.StationID
		regionIDs[req.RegionID] = true
		historyLabel = fmt.Sprintf("Station %d", req.StationID)
	} else {
		// All stations in region
		regionIDs[req.RegionID] = true
		historyLabel = fmt.Sprintf("Region %d (all)", req.RegionID)
	}

	// Merge explicit player structure IDs when scan mode is station-scoped.
	if req.IncludeStructures && len(req.StructureIDs) > 0 && !allStationsMode {
		for _, sid := range req.StructureIDs {
			stationIDs[sid] = true
		}
	}

	log.Printf("[API] ScanStation starting: stations=%d, regions=%d, margin=%.1f, tax=%.1f, broker=%.1f, cts_profile=%s",
		len(stationIDs), len(regionIDs), req.MinMargin, req.SalesTaxPercent, req.BrokerFee, strings.TrimSpace(req.CTSProfile))
	scanTelemetry := stationScanTelemetryProps(req, historyLabel)
	s.trackScanStarted(r, "station", scanTelemetry)

	// Get auth token if available (for structure name resolution)
	accessToken := ""
	if req.IncludeStructures && s.sessions != nil {
		if token, err := s.sessions.EnsureValidTokenForUser(s.sso, userID); err == nil {
			accessToken = token
		}
	}

	startTime := time.Now()

	// Build the region-average reference map used by Discount Score.
	// ESI's /markets/prices AveragePrice is preferred; SDE BasePrice
	// fills gaps so thin-market items still score against *something*
	// (SDE prices are notional so we tag the source for the UI badge).
	// The endpoint is global and 10-min-cached in the ESI layer — one
	// call covers every region in this scan.
	regionAvgByType := make(map[int32]float64)
	regionAvgSourceByType := make(map[int32]string)
	if prices, err := s.esi.FetchMarketPrices(); err == nil {
		for _, p := range prices {
			if p.AveragePrice > 0 {
				regionAvgByType[p.TypeID] = p.AveragePrice
				regionAvgSourceByType[p.TypeID] = "esi"
			}
		}
	} else {
		log.Printf("[API] ScanStation FetchMarketPrices failed: %v (falling back on SDE base prices only)", err)
	}
	for typeID, t := range sdeData.Types {
		if _, ok := regionAvgByType[typeID]; !ok && t.BasePrice > 0 {
			regionAvgByType[typeID] = t.BasePrice
			regionAvgSourceByType[typeID] = "sde"
		}
	}

	// Scan each region and merge results
	var allResults []engine.StationTrade
	for regionID := range regionIDs {
		if ctx.Err() != nil || !streamAlive {
			return
		}
		params := engine.StationTradeParams{
			StationIDs:            stationIDs,
			AllowedSystems:        allowedSystemsByRegion[regionID],
			IgnoredSystems:        ignoredSystems,
			RegionID:              regionID,
			MinMargin:             req.MinMargin,
			SalesTaxPercent:       req.SalesTaxPercent,
			BrokerFee:             req.BrokerFee,
			CTSProfile:            req.CTSProfile,
			SplitTradeFees:        req.SplitTradeFees,
			BuyBrokerFeePercent:   req.BuyBrokerFeePercent,
			SellBrokerFeePercent:  req.SellBrokerFeePercent,
			BuySalesTaxPercent:    req.BuySalesTaxPercent,
			SellSalesTaxPercent:   req.SellSalesTaxPercent,
			RegionAvgByType:       regionAvgByType,
			RegionAvgSourceByType: regionAvgSourceByType,
			MinDailyVolume:        req.MinDailyVolume,
			MinItemProfit:         req.MinItemProfit,
			MinDailyProfit:        req.MinDailyProfit,
			MinExpectedPnL:        req.MinExpectedPnL,
			MinDemandPerDay:       req.MinDemandPerDay,
			MinS2BPerDay:          req.MinS2BPerDay,
			MinBfSPerDay:          req.MinBfSPerDay,
			AvgPricePeriod:        req.AvgPricePeriod,
			MinPeriodROI:          req.MinPeriodROI,
			BvSRatioMin:           req.BvSRatioMin,
			BvSRatioMax:           req.BvSRatioMax,
			MaxPVI:                req.MaxPVI,
			MaxSDS:                req.MaxSDS,
			LimitBuyToPriceLow:    req.LimitBuyToPriceLow,
			FlagExtremePrices:     req.FlagExtremePrices,
			AccessToken:           accessToken,
			IncludeStructures:     req.IncludeStructures,
			ExcludeCosmetics:      req.ExcludeCosmetics,
			IgnoredCategories:     ignoredCategorySet(req.IgnoredCategoryIDs),
			Ctx:                   ctx,
		}
		// In all-stations mode keep StationIDs nil so the engine evaluates full region scope.
		if allStationsMode {
			params.StationIDs = nil
		}

		results, err := scanner.ScanStationTrades(params, progressFn)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || !streamAlive {
				return
			}
			log.Printf("[API] ScanStation error (region %d): %v", regionID, err)
			s.trackScanFailed(r, "station", err, scanTelemetry)
			line, _ := json.Marshal(map[string]string{"type": "error", "message": err.Error()})
			em.WriteLine(line)
			return
		}
		if ctx.Err() != nil || !streamAlive {
			return
		}
		allResults = append(allResults, results...)
	}
	if ctx.Err() != nil || !streamAlive {
		return
	}

	durationMs := time.Since(startTime).Milliseconds()
	log.Printf("[API] ScanStation complete: %d results in %dms", len(allResults), durationMs)
	cacheMeta := s.stationCacheMetaForRegions(regionIDs)

	// Filter out player structures if toggle is OFF
	// (structure names are already resolved inside ScanStationTrades)
	if !req.IncludeStructures {
		allResults = filterStationTradesExcludeStructures(allResults)
	}
	allResults = filterStationTradesMarketDisabled(allResults)
	if inventory := s.loadRegionalInventorySnapshot(
		userID,
		req.RegionID,
		runtimeMarketSystemID,
		runtimeMarketLocationID,
		progressFn,
	); inventory != nil {
		engine.EnrichStationTradesWithInventory(allResults, inventory)
	}

	// Calculate totals
	topProfit := 0.0
	totalProfit := 0.0
	for _, r := range allResults {
		p := stationTradeKPIProfit(r)
		if p > topProfit {
			topProfit = p
		}
		totalProfit += p
	}
	scanTelemetry["top_profit"] = topProfit
	scanTelemetry["total_profit"] = totalProfit
	s.trackScanFinished(r, "station", len(allResults), durationMs, scanTelemetry)

	// Save to history with full params
	scanID := s.db.InsertHistoryFull("station", historyLabel, len(allResults), topProfit, totalProfit, durationMs, req)
	if scanID > 0 {
		go s.db.InsertStationResults(scanID, allResults)
	}
	var scanIDPtr *int64
	if scanID > 0 {
		scanIDPtr = &scanID
	}
	go s.processWatchlistAlerts(userID, userCfg, allResults, scanIDPtr)

	line, marshalErr := json.Marshal(map[string]interface{}{
		"type":       "result",
		"data":       allResults,
		"count":      len(allResults),
		"scan_id":    scanID,
		"cache_meta": cacheMeta,
	})
	if marshalErr != nil {
		log.Printf("[API] ScanStation JSON marshal error: %v", marshalErr)
		errLine, _ := json.Marshal(map[string]string{"type": "error", "message": "JSON: " + marshalErr.Error()})
		em.WriteLine(errLine)
		return
	}
	em.WriteLine(line)
}

func (s *Server) handleGetStations(w http.ResponseWriter, r *http.Request) {
	type stationInfo struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		SystemID    int32  `json:"system_id"`
		RegionID    int32  `json:"region_id"`
		IsStructure bool   `json:"is_structure,omitempty"`
	}
	type stationsResponse struct {
		Stations []stationInfo `json:"stations"`
		RegionID int32         `json:"region_id"`
		SystemID int32         `json:"system_id"`
	}

	systemName := strings.TrimSpace(r.URL.Query().Get("system"))
	if systemName == "" || !s.isReady() {
		writeJSON(w, stationsResponse{Stations: []stationInfo{}})
		return
	}

	s.mu.RLock()
	systemID, ok := s.sdeData.Load().SystemByName[strings.ToLower(systemName)]
	stations := s.sdeData.Load().Stations
	s.mu.RUnlock()

	if !ok {
		writeJSON(w, stationsResponse{Stations: []stationInfo{}})
		return
	}
	if len(stations) == 0 {
		// If station map isn't available yet, avoid false "no NPC stations" hints in UI.
		writeJSON(w, stationsResponse{Stations: []stationInfo{}})
		return
	}

	regionID := int32(0)
	if sys, ok2 := s.sdeData.Load().Systems[systemID]; ok2 {
		regionID = sys.RegionID
	}

	// Collect NPC station IDs for this system
	var stationIDs []int64
	for _, st := range stations {
		if st.SystemID == systemID {
			stationIDs = append(stationIDs, st.ID)
		}
	}

	// Prefetch station names from ESI (uses cache)
	idMap := make(map[int64]bool, len(stationIDs))
	for _, id := range stationIDs {
		idMap[id] = true
	}
	s.esi.PrefetchStationNames(idMap)

	result := make([]stationInfo, 0, len(stationIDs))
	for _, id := range stationIDs {
		result = append(result, stationInfo{
			ID:       id,
			Name:     s.esi.StationName(id),
			SystemID: systemID,
			RegionID: regionID,
		})
	}

	writeJSON(w, stationsResponse{
		Stations: result,
		RegionID: regionID,
		SystemID: systemID,
	})
}

func (s *Server) handleAuthStructures(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, false)
	if err != nil {
		if strings.Contains(err.Error(), "not logged in") {
			writeError(w, 401, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}
	sess := selectedSessions[0]

	token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
	if err != nil {
		writeError(w, 401, err.Error())
		return
	}

	systemIDStr := r.URL.Query().Get("system_id")
	regionIDStr := r.URL.Query().Get("region_id")
	if systemIDStr == "" || regionIDStr == "" {
		writeJSON(w, []interface{}{})
		return
	}

	systemID64, err1 := strconv.ParseInt(systemIDStr, 10, 32)
	regionID64, err2 := strconv.ParseInt(regionIDStr, 10, 32)
	if err1 != nil || err2 != nil {
		writeJSON(w, []interface{}{})
		return
	}
	systemID := int32(systemID64)
	regionID := int32(regionID64)

	type stationInfo struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		SystemID    int32  `json:"system_id"`
		RegionID    int32  `json:"region_id"`
		IsStructure bool   `json:"is_structure,omitempty"`
		TypeID      int32  `json:"type_id,omitempty"`
	}

	structureByID := make(map[int64]stationInfo)

	// Pull the region-scope structure list up front. Caches the region
	// order book internally so this is the biggest ESI payload in the
	// flow, but only issued once per request regardless of how many
	// characters we have.
	structures, err := s.esi.FetchSystemStructures(systemID, regionID, token)
	if err != nil {
		log.Printf("[API] FetchSystemStructures error: %v", err)
	} else {
		for _, st := range structures {
			if st.SystemID == systemID {
				typeID, _ := s.esi.StructureTypeID(st.ID)
				if typeID == 0 {
					if _, _, detailsErr := s.esi.StructureDetails(st.ID, token); detailsErr == nil {
						if t, has := s.esi.StructureTypeID(st.ID); has {
							typeID = t
						}
					}
				}
				structureByID[st.ID] = stationInfo{
					ID:          st.ID,
					Name:        st.Name,
					SystemID:    st.SystemID,
					RegionID:    st.RegionID,
					IsStructure: true,
					TypeID:      typeID,
				}
			}
		}
	}

	// Fan out the per-character discovery step across sessions. Prior
	// version looped selectedSessions serially and, worse, called
	// addStructure() per asset LocationID — which meant the structure
	// name/type/system caches were probed once per asset instead of once
	// per unique structure. A logged-in trader with ~800 assets across 3
	// characters was doing tens of thousands of cache lookups + inline
	// synchronous StructureDetails calls per request.
	//
	// New shape:
	//   1. Fan out per-session discovery calls (orders / assets /
	//      industry jobs) with a bounded worker pool. Each worker
	//      contributes to a shared candidate-set of LocationIDs — no
	//      structure resolution happens yet.
	//   2. Dedupe the candidate set into unique player-structure IDs.
	//   3. Resolve unknowns concurrently.
	// The end result is O(unique structures) resolution work regardless
	// of how many assets/orders/jobs reference each structure.
	type discovered struct {
		id    int64
		token string // token from the session that discovered the ID — used for the inline resolve
	}
	// Pre-fetch tokens serially (cheap; hits the vault) so we can hand
	// each worker a valid token without racing on EnsureValidToken.
	type sessTok struct {
		charID int64
		token  string
	}
	sessionTokens := make([]sessTok, 0, len(selectedSessions))
	for _, scopedSess := range selectedSessions {
		var scopedToken string
		if scopedSess.CharacterID == sess.CharacterID {
			scopedToken = token
		} else {
			refreshed, refreshErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, scopedSess.CharacterID)
			if refreshErr != nil {
				continue
			}
			scopedToken = refreshed
		}
		sessionTokens = append(sessionTokens, sessTok{charID: scopedSess.CharacterID, token: scopedToken})
	}

	discCh := make(chan discovered, 4096)
	var wg sync.WaitGroup
	for _, st := range sessionTokens {
		wg.Add(1)
		go func(st sessTok) {
			defer wg.Done()
			// Three ESI calls per session — fan them out in nested
			// goroutines so we don't wait orders → assets → jobs
			// serially per character. Each contributes to discCh.
			var inner sync.WaitGroup
			inner.Add(3)
			go func() {
				defer inner.Done()
				if orders, err := s.esi.GetCharacterOrders(st.charID, st.token); err == nil {
					for _, o := range orders {
						if o.RegionID != 0 && o.RegionID != regionID {
							continue
						}
						discCh <- discovered{id: o.LocationID, token: st.token}
					}
				}
			}()
			go func() {
				defer inner.Done()
				if assets, err := s.esi.GetCharacterAssets(st.charID, st.token); err == nil {
					for _, a := range assets {
						discCh <- discovered{id: a.LocationID, token: st.token}
					}
				}
			}()
			go func() {
				defer inner.Done()
				if jobs, err := s.esi.GetCharacterIndustryJobs(st.charID, st.token, false); err == nil {
					for _, job := range jobs {
						discCh <- discovered{id: job.FacilityID, token: st.token}
						discCh <- discovered{id: job.StationID, token: st.token}
						discCh <- discovered{id: job.BlueprintLocationID, token: st.token}
						discCh <- discovered{id: job.OutputLocationID, token: st.token}
					}
				}
			}()
			inner.Wait()
		}(st)
	}
	go func() {
		wg.Wait()
		close(discCh)
	}()

	// Dedupe on the way in — the same LocationID typically shows up
	// hundreds of times (asset stacks in one hangar). Also drop non-
	// player-structure IDs early so resolution work is bounded to the
	// unique candidate set.
	candidateTokens := make(map[int64]string)
	for d := range discCh {
		if d.id <= 0 || !isPlayerStructure(d.id) {
			continue
		}
		if _, seen := candidateTokens[d.id]; !seen {
			candidateTokens[d.id] = d.token
		}
	}

	// Resolve unknowns concurrently. For any structure the region-scope
	// FetchSystemStructures step already resolved, this is a cache hit;
	// the work here is just for structures the user has access to that
	// the region market listing doesn't expose (e.g. private structures
	// with no listings).
	type resolvedStructure struct {
		info stationInfo
		keep bool
	}
	resolveCh := make(chan resolvedStructure, len(candidateTokens))
	resolveSem := make(chan struct{}, 8) // bounded concurrency to keep ESI happy
	var resolveWG sync.WaitGroup
	for id, tok := range candidateTokens {
		resolveWG.Add(1)
		resolveSem <- struct{}{}
		go func(id int64, tok string) {
			defer resolveWG.Done()
			defer func() { <-resolveSem }()
			name := s.esi.StructureName(id, tok)
			structureSystemID, ok := s.esi.StructureSystemID(id)
			typeID, _ := s.esi.StructureTypeID(id)
			if !ok || typeID == 0 {
				if resolvedName, resolvedSystemID, detailsErr := s.esi.StructureDetails(id, tok); detailsErr == nil {
					if resolvedName != "" {
						name = resolvedName
					}
					if resolvedSystemID > 0 {
						structureSystemID = resolvedSystemID
						ok = true
					}
					if t, has := s.esi.StructureTypeID(id); has {
						typeID = t
					}
				}
			}
			if !ok {
				resolveCh <- resolvedStructure{keep: false}
				return
			}
			if structureSystemID > 0 && structureSystemID != systemID {
				resolveCh <- resolvedStructure{keep: false}
				return
			}
			resolveCh <- resolvedStructure{
				info: stationInfo{
					ID:          id,
					Name:        name,
					SystemID:    structureSystemID,
					RegionID:    regionID,
					IsStructure: true,
					TypeID:      typeID,
				},
				keep: true,
			}
		}(id, tok)
	}
	go func() {
		resolveWG.Wait()
		close(resolveCh)
	}()
	for rs := range resolveCh {
		if rs.keep {
			// Prefer entries already populated by FetchSystemStructures
			// (they carry richer names from the public list) — only
			// overwrite when not already present.
			if _, seen := structureByID[rs.info.ID]; !seen {
				structureByID[rs.info.ID] = rs.info
			}
		}
	}

	result := make([]stationInfo, 0, len(structureByID))
	skipped := 0
	for _, st := range structureByID {
		// Skip structures with placeholder names (no access or not in EVERef)
		if st.Name == "" || strings.HasPrefix(st.Name, "Structure ") || strings.HasPrefix(st.Name, "Location ") {
			skipped++
			continue
		}
		result = append(result, st)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	if skipped > 0 {
		log.Printf("[API] Filtered out %d inaccessible structures from dropdown", skipped)
	}
	writeJSON(w, result)
}

func filterExecutionPlanOrders(orders []esi.MarketOrder, typeID int32, systemID int32, locationID int64) []esi.MarketOrder {
	filtered := make([]esi.MarketOrder, 0, len(orders))
	for _, o := range orders {
		if o.TypeID != typeID {
			continue
		}
		if locationID != 0 {
			if o.LocationID != locationID {
				continue
			}
		} else if systemID != 0 && o.SystemID != systemID {
			continue
		}
		filtered = append(filtered, o)
	}
	return filtered
}

type executionPlanAPIRequest struct {
	TypeID                int32   `json:"type_id"`
	RegionID              int32   `json:"region_id"`
	SystemID              int32   `json:"system_id"`
	LocationID            int64   `json:"location_id"` // 0 = whole region
	Quantity              int32   `json:"quantity"`
	IsBuy                 bool    `json:"is_buy"`
	ImpactDays            int     `json:"impact_days"` // 0 = use engine default (e.g. 30)
	IncludeQuote          bool    `json:"include_quote"`
	Quote                 bool    `json:"quote"`
	BuyRegionID           int32   `json:"buy_region_id"`
	BuySystemID           int32   `json:"buy_system_id"`
	BuyLocationID         int64   `json:"buy_location_id"`
	SellRegionID          int32   `json:"sell_region_id"`
	SellSystemID          int32   `json:"sell_system_id"`
	SellLocationID        int64   `json:"sell_location_id"`
	PackagedVolumeM3      float64 `json:"packaged_volume_m3"`
	ShippingCostPerM3Jump float64 `json:"shipping_cost_per_m3_jump"`
	ShippingJumps         int     `json:"shipping_jumps"`
	SplitTradeFees        bool    `json:"split_trade_fees"`
	BrokerFeePercent      float64 `json:"broker_fee_percent"`
	SalesTaxPercent       float64 `json:"sales_tax_percent"`
	BuyBrokerFeePercent   float64 `json:"buy_broker_fee_percent"`
	SellBrokerFeePercent  float64 `json:"sell_broker_fee_percent"`
	BuySalesTaxPercent    float64 `json:"buy_sales_tax_percent"`
	SellSalesTaxPercent   float64 `json:"sell_sales_tax_percent"`
}

var (
	executionFetchRegionOrders = func(c *esi.Client, regionID int32, orderType string) ([]esi.MarketOrder, error) {
		return c.FetchRegionOrders(regionID, orderType)
	}
	executionFetchStructureOrders = func(ctx context.Context, c *esi.Client, structureID int64, accessToken string) ([]esi.MarketOrder, error) {
		return c.FetchStructureOrdersContext(ctx, structureID, accessToken)
	}
	executionOrderCacheWindow = func(c *esi.Client, regionIDs []int32, orderType string) esi.OrderCacheWindow {
		return c.OrderCacheWindow(regionIDs, orderType)
	}
)

func (s *Server) fetchExecutionOrders(r *http.Request, regionID int32, locationID int64, orderType string) ([]esi.MarketOrder, error) {
	if locationID != 0 && isPlayerStructure(locationID) {
		userID := userIDFromRequest(r)
		if userID == "" || s.sessions == nil || s.sso == nil {
			return nil, errors.New("player structure market data requires authenticated character access")
		}
		characterID, allScope, err := parseAuthScope(r)
		if err != nil {
			return nil, err
		}
		selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, false)
		if err != nil || len(selectedSessions) == 0 {
			return nil, errors.New("player structure market data requires an authenticated character")
		}
		token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, selectedSessions[0].CharacterID)
		if err != nil {
			log.Printf("[API] execution EnsureValidTokenForUserCharacter: %v", err)
			return nil, errors.New("failed to refresh character token")
		}
		orders, err := executionFetchStructureOrders(r.Context(), s.esi, locationID, token)
		if err != nil {
			log.Printf("[API] execution FetchStructureOrders(%d): %v", locationID, err)
			return nil, errors.New("failed to fetch structure market orders")
		}
		return orders, nil
	}
	orders, err := executionFetchRegionOrders(s.esi, regionID, orderType)
	if err != nil {
		log.Printf("[API] execution FetchRegionOrders(%d,%s): %v", regionID, orderType, err)
		return nil, errors.New("failed to fetch market orders")
	}
	return orders, nil
}

func (s *Server) packagedVolumeForExecution(typeID int32, fallback float64) float64 {
	if fallback < 0 {
		fallback = 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.sdeData.Load() == nil || s.sdeData.Load().Types == nil {
		return fallback
	}
	item, ok := s.sdeData.Load().Types[typeID]
	if !ok || item == nil || item.Volume <= 0 {
		return fallback
	}
	return item.Volume
}

func cacheAgeSeconds(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	age := int64(time.Since(t).Seconds())
	if age < 0 {
		return 0
	}
	return age
}

func requestBoolQuery(r *http.Request, key string) bool {
	if r == nil {
		return false
	}
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return false
	}
	value, err := strconv.ParseBool(raw)
	return err == nil && value
}

func (s *Server) executionQuoteCacheInfo(buyRegionID, sellRegionID int32, buyLocationID, sellLocationID int64) (*engine.ExecutionQuoteCacheInfo, []string) {
	if s == nil || s.esi == nil {
		return nil, nil
	}
	info := &engine.ExecutionQuoteCacheInfo{}
	var warnings []string
	if buyRegionID > 0 && !isPlayerStructure(buyLocationID) {
		window := executionOrderCacheWindow(s.esi, []int32{buyRegionID}, "sell")
		info.BuyAgeSeconds = cacheAgeSeconds(window.LastRefreshAt)
		info.BuyTTLSeconds = window.MinTTLSeconds
		if window.Stale {
			info.Stale = true
			warnings = append(warnings, "buy_order_cache_stale")
		}
		if window.Entries == 0 {
			warnings = append(warnings, "buy_order_cache_meta_unavailable")
		}
	}
	if sellRegionID > 0 && !isPlayerStructure(sellLocationID) {
		window := executionOrderCacheWindow(s.esi, []int32{sellRegionID}, "buy")
		info.SellAgeSeconds = cacheAgeSeconds(window.LastRefreshAt)
		info.SellTTLSeconds = window.MinTTLSeconds
		if window.Stale {
			info.Stale = true
			warnings = append(warnings, "sell_order_cache_stale")
		}
		if window.Entries == 0 {
			warnings = append(warnings, "sell_order_cache_meta_unavailable")
		}
	}
	if (buyLocationID != 0 && isPlayerStructure(buyLocationID)) || (sellLocationID != 0 && isPlayerStructure(sellLocationID)) {
		warnings = append(warnings, "structure_market_cache_age_unavailable")
	}
	if info.BuyAgeSeconds > int64(15*time.Minute/time.Second) || info.SellAgeSeconds > int64(15*time.Minute/time.Second) {
		warnings = append(warnings, "market_cache_age_high")
	}
	if info.BuyTTLSeconds > 0 || info.SellTTLSeconds > 0 {
		warnings = append(warnings, "esi_market_orders_may_be_cached")
	}
	return info, warnings
}

func (s *Server) buildExecutionQuote(r *http.Request, req executionPlanAPIRequest) (engine.ExecutionQuote, error) {
	buyRegionID := req.BuyRegionID
	if buyRegionID == 0 {
		buyRegionID = req.RegionID
	}
	buySystemID := req.BuySystemID
	if buySystemID == 0 {
		buySystemID = req.SystemID
	}
	buyLocationID := req.BuyLocationID
	if buyLocationID == 0 {
		buyLocationID = req.LocationID
	}
	sellRegionID := req.SellRegionID
	if sellRegionID == 0 {
		sellRegionID = req.RegionID
	}
	sellSystemID := req.SellSystemID
	if sellSystemID == 0 {
		sellSystemID = req.SystemID
	}
	sellLocationID := req.SellLocationID

	if req.TypeID == 0 || req.Quantity <= 0 || buyRegionID == 0 || sellRegionID == 0 {
		return engine.ExecutionQuote{}, errors.New("type_id, quantity, buy_region_id and sell_region_id required")
	}

	buyOrders, err := s.fetchExecutionOrders(r, buyRegionID, buyLocationID, "sell")
	if err != nil {
		return engine.ExecutionQuote{}, err
	}
	sellOrders, err := s.fetchExecutionOrders(r, sellRegionID, sellLocationID, "buy")
	if err != nil {
		return engine.ExecutionQuote{}, err
	}

	buyFiltered := filterExecutionPlanOrders(buyOrders, req.TypeID, buySystemID, buyLocationID)
	sellFiltered := filterExecutionPlanOrders(sellOrders, req.TypeID, sellSystemID, sellLocationID)
	cacheInfo, warnings := s.executionQuoteCacheInfo(buyRegionID, sellRegionID, buyLocationID, sellLocationID)
	packagedVolume := s.packagedVolumeForExecution(req.TypeID, req.PackagedVolumeM3)
	quote := engine.ComputeExecutionQuote(engine.ExecutionQuoteInput{
		TypeID:                req.TypeID,
		RequestedQty:          req.Quantity,
		BuyRegionID:           buyRegionID,
		BuySystemID:           buySystemID,
		BuyLocationID:         buyLocationID,
		SellRegionID:          sellRegionID,
		SellSystemID:          sellSystemID,
		SellLocationID:        sellLocationID,
		BuyOrders:             buyFiltered,
		SellOrders:            sellFiltered,
		PackagedVolumeM3:      packagedVolume,
		ShippingCostPerM3Jump: req.ShippingCostPerM3Jump,
		ShippingJumps:         req.ShippingJumps,
		Fees: engine.ExecutionQuoteFeeInputs{
			SplitTradeFees:       req.SplitTradeFees,
			BrokerFeePercent:     req.BrokerFeePercent,
			SalesTaxPercent:      req.SalesTaxPercent,
			BuyBrokerFeePercent:  req.BuyBrokerFeePercent,
			SellBrokerFeePercent: req.SellBrokerFeePercent,
			BuySalesTaxPercent:   req.BuySalesTaxPercent,
			SellSalesTaxPercent:  req.SellSalesTaxPercent,
		},
		Warnings: warnings,
	})
	quote.Cache = cacheInfo
	return quote, nil
}

func (s *Server) handleExecutionPlan(w http.ResponseWriter, r *http.Request) {
	var req executionPlanAPIRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if req.RegionID == 0 || req.TypeID == 0 || req.Quantity <= 0 {
		writeError(w, 400, "region_id, type_id and positive quantity required")
		return
	}

	// For buy we need sell orders (we walk the ask side); for sell we need buy orders (bid side)
	orderType := "sell"
	if !req.IsBuy {
		orderType = "buy"
	}
	orders, err := s.fetchExecutionOrders(r, req.RegionID, req.LocationID, orderType)
	if err != nil {
		status := 502
		msg := err.Error()
		if strings.Contains(msg, "authenticated") || strings.Contains(msg, "refresh character token") {
			status = 401
		} else if strings.Contains(msg, "character_id") || strings.Contains(msg, "scope") {
			status = 400
		}
		writeError(w, status, msg)
		return
	}

	filtered := filterExecutionPlanOrders(orders, req.TypeID, req.SystemID, req.LocationID)

	result := engine.ComputeExecutionPlan(filtered, req.Quantity, req.IsBuy)
	includeQuote := req.IncludeQuote || req.Quote || requestBoolQuery(r, "quote") || requestBoolQuery(r, "include_quote")
	if includeQuote {
		quote, err := s.buildExecutionQuote(r, req)
		if err != nil {
			status := 502
			msg := err.Error()
			if strings.Contains(msg, "authenticated") || strings.Contains(msg, "refresh character token") {
				status = 401
			} else if strings.Contains(msg, "required") || strings.Contains(msg, "scope") {
				status = 400
			}
			writeError(w, status, msg)
			return
		}
		result.Quote = &quote
	}

	// When market history is available, add impact calibration (Amihud, σ, TWAP slices)
	if s.db != nil {
		history, ok := s.db.GetMarketHistory(req.RegionID, req.TypeID)
		if !ok {
			entries, err := s.esi.FetchMarketHistory(req.RegionID, req.TypeID)
			if err == nil && len(entries) > 0 {
				s.db.SetMarketHistory(req.RegionID, req.TypeID, entries)
				history = entries
			}
		}
		if len(history) >= 5 {
			impactDays := req.ImpactDays
			if impactDays <= 0 {
				impactDays = engine.DefaultImpactDays
			}
			if impactDays > 365 {
				impactDays = 365
			}
			params := engine.CalibrateImpact(history, impactDays)
			if params.Valid {
				// Use best price from execution plan as reference for ISK conversion
				refPrice := result.BestPrice
				est := engine.EstimateImpact(params, float64(req.Quantity), refPrice)
				result.Impact = &est
			}
		}
	}

	writeJSON(w, result)
}

// --- Scan History ---

func (s *Server) handleGetHistory(w http.ResponseWriter, r *http.Request) {
	limitStr := r.URL.Query().Get("limit")
	limit := 50
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
			limit = l
		}
	}
	writeJSON(w, s.db.GetHistory(limit))
}

func (s *Server) handleGetHistoryByID(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, 400, "invalid id")
		return
	}
	record := s.db.GetHistoryByID(id)
	if record == nil {
		writeError(w, 404, "not found")
		return
	}
	writeJSON(w, record)
}

func (s *Server) regionalDayParamsFromHistory(record *db.ScanRecord) (engine.ScanParams, bool) {
	if record == nil || len(record.Params) == 0 {
		return engine.ScanParams{}, false
	}

	var req scanRequest
	if err := json.Unmarshal(record.Params, &req); err != nil {
		return engine.ScanParams{}, false
	}

	targetMarketSystem := strings.TrimSpace(req.TargetMarketSystem)
	// Region scans without destination market system are classic multi-region scans.
	// Do not reinterpret them as regional day-trader rows.
	if targetMarketSystem == "" {
		return engine.ScanParams{}, false
	}

	params := engine.ScanParams{
		IgnoredSystemIDs:       req.IgnoredSystemIDs,
		CargoCapacity:          req.CargoCapacity,
		BuyRadius:              req.BuyRadius,
		SellRadius:             req.SellRadius,
		MinMargin:              req.MinMargin,
		SalesTaxPercent:        req.SalesTaxPercent,
		BrokerFeePercent:       req.BrokerFeePercent,
		SplitTradeFees:         req.SplitTradeFees,
		BuyBrokerFeePercent:    req.BuyBrokerFeePercent,
		SellBrokerFeePercent:   req.SellBrokerFeePercent,
		BuySalesTaxPercent:     req.BuySalesTaxPercent,
		SellSalesTaxPercent:    req.SellSalesTaxPercent,
		MinDailyVolume:         req.MinDailyVolume,
		MaxInvestment:          req.MaxInvestment,
		MinItemProfit:          req.MinItemProfit,
		MinPeriodROI:           req.MinPeriodROI,
		MaxDOS:                 req.MaxDOS,
		MinDemandPerDay:        req.MinDemandPerDay,
		PurchaseDemandDays:     req.PurchaseDemandDays,
		MinS2BPerDay:           req.MinS2BPerDay,
		MinBfSPerDay:           req.MinBfSPerDay,
		MinS2BBfSRatio:         req.MinS2BBfSRatio,
		MaxS2BBfSRatio:         req.MaxS2BBfSRatio,
		AvgPricePeriod:         req.AvgPricePeriod,
		ShippingCostPerM3Jump:  req.ShippingCostPerM3Jump,
		MinRouteSecurity:       req.MinRouteSecurity,
		TargetMarketLocationID: req.TargetMarketLocationID,
		CategoryIDs:            req.CategoryIDs,
		SellOrderMode:          req.SellOrderMode,
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.sdeData.Load() == nil {
		return params, true
	}
	params.IgnoredSystemIDs = normalizeIgnoredSystemIDs(s.sdeData.Load().Systems, req.IgnoredSystemIDs)

	if rid, ok := s.sdeData.Load().RegionByName[strings.ToLower(strings.TrimSpace(req.TargetRegion))]; ok && rid > 0 {
		params.TargetRegionID = rid
	}
	if sid, ok := s.sdeData.Load().SystemByName[strings.ToLower(targetMarketSystem)]; ok && sid > 0 {
		params.TargetMarketSystemID = sid
		if sys, okSys := s.sdeData.Load().Systems[sid]; okSys && sys.RegionID > 0 {
			params.TargetRegionID = sys.RegionID
		}
	}

	return params, true
}

func (s *Server) rebuildRegionalHistoryRows(record *db.ScanRecord, raw []engine.FlipResult) []engine.FlipResult {
	if record == nil || len(raw) == 0 {
		return nil
	}

	params, ok := s.regionalDayParamsFromHistory(record)
	if !ok {
		return nil
	}

	s.mu.RLock()
	scanner := s.scanner.Load()
	s.mu.RUnlock()
	if scanner == nil {
		return nil
	}

	// History replay should be deterministic and local: use cached market history
	// only, without live ESI refetches.
	offline := *scanner
	offline.ESI = nil

	hubs, _, _, _ := (&offline).BuildRegionalDayTrader(params, raw, nil, nil)
	rows := engine.FlattenRegionalDayHubs(hubs)
	if len(rows) == 0 {
		return nil
	}
	return rows
}

func (s *Server) handleGetHistoryResults(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, 400, "invalid id")
		return
	}

	record := s.db.GetHistoryByID(id)
	if record == nil {
		writeError(w, 404, "not found")
		return
	}

	var results interface{}
	switch record.Tab {
	case "station":
		results = filterStationTradesMarketDisabled(s.db.GetStationResults(id))
	case "region":
		regionRows := filterFlipResultsMarketDisabled(s.db.GetRegionalDayResults(id))
		if len(regionRows) > 0 {
			results = regionRows
		} else {
			rawRows := s.db.GetFlipResults(id)
			rebuilt := s.rebuildRegionalHistoryRows(record, rawRows)
			if len(rebuilt) > 0 {
				regionRows = filterFlipResultsMarketDisabled(rebuilt)
				if len(regionRows) > 0 {
					go s.db.InsertRegionalDayResults(id, regionRows)
					results = regionRows
					break
				}
			}
			// Backward compatibility for scans where a deterministic rebuild is not possible.
			results = filterFlipResultsMarketDisabled(rawRows)
		}
	case "contracts":
		contractResults := s.db.GetContractResults(id)
		results = s.filterContractResultsMarketDisabled(contractResults)
	case "route":
		results = filterRouteResultsMarketDisabled(s.db.GetRouteResults(id))
	default:
		results = filterFlipResultsMarketDisabled(s.db.GetFlipResults(id))
	}

	writeJSON(w, map[string]interface{}{
		"scan":    record,
		"results": results,
	})
}

func (s *Server) handleDeleteHistory(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, 400, "invalid id")
		return
	}
	if err := s.db.DeleteHistory(id); err != nil {
		writeError(w, 500, "delete failed: "+err.Error())
		return
	}
	writeJSON(w, map[string]string{"status": "deleted"})
}

func (s *Server) handleClearHistory(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OlderThanDays int `json:"older_than_days"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		req.OlderThanDays = 7 // default: clear older than 7 days
	}
	if req.OlderThanDays < 1 {
		req.OlderThanDays = 7
	}
	count, err := s.db.ClearHistory(req.OlderThanDays)
	if err != nil {
		writeError(w, 500, "clear failed: "+err.Error())
		return
	}
	writeJSON(w, map[string]interface{}{"status": "cleared", "deleted": count})
}

// --- Auth ---

type authCharacterSummary struct {
	CharacterID   int64  `json:"character_id"`
	CharacterName string `json:"character_name"`
	Active        bool   `json:"active"`
}

func parseAuthScope(r *http.Request) (characterID int64, all bool, err error) {
	scope := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("scope")))
	charParam := strings.TrimSpace(r.URL.Query().Get("character_id"))

	if scope == "all" || strings.EqualFold(charParam, "all") {
		if charParam != "" && !strings.EqualFold(charParam, "all") {
			return 0, false, fmt.Errorf("character_id and scope=all cannot be combined")
		}
		return 0, true, nil
	}

	if charParam == "" {
		return 0, false, nil
	}
	id, parseErr := strconv.ParseInt(charParam, 10, 64)
	if parseErr != nil || id <= 0 {
		return 0, false, fmt.Errorf("invalid character_id")
	}
	return id, false, nil
}

// parseCharacterIDsFilter reads `character_ids=1,2,3`: the active character
// group. It narrows what "all characters" means for the request; nil means
// no group, so all characters.
func parseCharacterIDsFilter(r *http.Request) map[int64]bool {
	if r == nil {
		return nil
	}
	raw := strings.TrimSpace(r.URL.Query().Get("character_ids"))
	if raw == "" {
		return nil
	}
	ids := map[int64]bool{}
	for _, part := range strings.Split(raw, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id > 0 {
			ids[id] = true
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return ids
}

func (s *Server) authSessionsForScope(group map[int64]bool, userID string, characterID int64, all bool, allowAll bool) ([]*auth.Session, error) {
	if s.sessions == nil {
		return nil, fmt.Errorf("not logged in")
	}
	if all {
		if !allowAll {
			return nil, fmt.Errorf("scope=all is not supported for this endpoint")
		}
		allSessions := s.sessions.ListForUser(userID)
		if len(allSessions) == 0 {
			return nil, fmt.Errorf("not logged in")
		}
		if group != nil {
			inGroup := make([]*auth.Session, 0, len(group))
			for _, sess := range allSessions {
				if group[sess.CharacterID] {
					inGroup = append(inGroup, sess)
				}
			}
			if len(inGroup) == 0 {
				return nil, fmt.Errorf("no character in the selected group is logged in")
			}
			return inGroup, nil
		}
		return allSessions, nil
	}
	if characterID > 0 {
		sess := s.sessions.GetByCharacterIDForUser(userID, characterID)
		if sess == nil {
			return nil, fmt.Errorf("character not logged in")
		}
		return []*auth.Session{sess}, nil
	}
	sess := s.sessions.GetForUser(userID)
	if sess == nil {
		return nil, fmt.Errorf("not logged in")
	}
	return []*auth.Session{sess}, nil
}

func (s *Server) requireIndustryAuthUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	userID := userIDFromRequest(r)
	if s.sessions == nil {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return "", false
	}
	if s.sessions.GetForUser(userID) == nil {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return "", false
	}
	return userID, true
}

func (s *Server) authStatusPayload(userID string) map[string]interface{} {
	s.ensureStandardVault(userID)
	revision := s.authRevisionForUser(userID)
	vaultPayload := s.securityVaultPayload(userID)
	if s.sessions == nil {
		return map[string]interface{}{
			"logged_in":                   false,
			"auth_revision":               revision,
			"security_vault":              vaultPayload,
			"security_migration_required": vaultPayload["security_migration_required"],
		}
	}
	active := s.sessions.GetForUser(userID)
	if active == nil {
		return map[string]interface{}{
			"logged_in":                   false,
			"auth_revision":               revision,
			"security_vault":              vaultPayload,
			"security_migration_required": vaultPayload["security_migration_required"],
		}
	}
	all := s.sessions.ListForUser(userID)
	characters := make([]authCharacterSummary, 0, len(all))
	for _, sess := range all {
		characters = append(characters, authCharacterSummary{
			CharacterID:   sess.CharacterID,
			CharacterName: sess.CharacterName,
			Active:        sess.Active,
		})
	}
	return map[string]interface{}{
		"logged_in":      true,
		"character_id":   active.CharacterID,
		"character_name": active.CharacterName,
		"characters":     characters,
		"auth_revision":  revision,
		"security_vault": vaultPayload,
	}
}

func (s *Server) writeAuthStatus(w http.ResponseWriter, userID string) {
	writeJSON(w, s.authStatusPayload(userID))
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if s.sso == nil {
		s.trackAuthEvent(r, "auth_callback_failed", nil, "sso_not_configured", map[string]interface{}{"stage": "login"})
		writeError(w, 500, "SSO not configured")
		return
	}
	state := auth.GenerateState()
	desktop := r.URL.Query().Get("desktop") == "1"
	userID := userIDFromRequest(r)
	s.trackAuthEvent(r, "auth_started", nil, "", map[string]interface{}{"desktop": desktop, "mode": strings.TrimSpace(r.URL.Query().Get("mode"))})
	if s.sessions != nil && s.sessions.Vault() != nil && s.sessions.Vault().TableReady() {
		s.ensureStandardVault(userID)
		vaultStatus := s.sessions.Vault().StatusForUser(userID)
		if !vaultStatus.Configured {
			s.trackAuthEvent(r, "auth_callback_failed", nil, "vault_setup_failed", map[string]interface{}{"stage": "login"})
			writeError(w, http.StatusInternalServerError, "security vault setup failed")
			return
		}
		if vaultStatus.Locked && !s.isHostedDeployment() {
			s.trackAuthEvent(r, "auth_callback_failed", nil, "vault_locked", map[string]interface{}{"stage": "login"})
			writeError(w, http.StatusLocked, "private security vault locked")
			return
		}
	}

	s.ssoStatesMu.Lock()
	// Purge expired states
	now := time.Now()
	for k, v := range s.ssoStates {
		if now.After(v.ExpiresAt) {
			delete(s.ssoStates, k)
		}
	}
	s.ssoStates[state] = ssoStateEntry{
		ExpiresAt: now.Add(10 * time.Minute),
		Desktop:   desktop,
		UserID:    userID,
	}
	s.ssoStatesMu.Unlock()
	authURL := s.sso.BuildAuthURL(state)
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("mode")), "json") {
		writeJSON(w, map[string]string{"url": authURL})
		return
	}

	http.Redirect(w, r, authURL, http.StatusTemporaryRedirect)
}

func (s *Server) handleAuthCallback(w http.ResponseWriter, r *http.Request) {
	if s.sso == nil {
		s.trackAuthEvent(r, "auth_callback_failed", nil, "sso_not_configured", map[string]interface{}{"stage": "callback"})
		writeError(w, 500, "SSO not configured")
		return
	}

	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")

	s.ssoStatesMu.Lock()
	entry, ok := s.ssoStates[state]
	if ok {
		delete(s.ssoStates, state) // consume: one-time use
	}
	s.ssoStatesMu.Unlock()

	if state == "" || !ok || time.Now().After(entry.ExpiresAt) {
		s.trackAuthEvent(r, "auth_callback_failed", nil, "invalid_state", map[string]interface{}{"stage": "callback"})
		writeError(w, 400, "invalid or expired state parameter")
		return
	}

	// Exchange code for tokens
	tok, err := s.sso.ExchangeCode(code)
	if err != nil {
		log.Printf("[AUTH] Exchange error: %v", err)
		s.trackAuthEvent(r, "auth_callback_failed", nil, "token_exchange_failed", map[string]interface{}{"stage": "exchange"})
		writeError(w, 500, "token exchange failed")
		return
	}

	// Verify token to get character info
	info, err := auth.VerifyToken(tok.AccessToken)
	if err != nil {
		log.Printf("[AUTH] Verify error: %v", err)
		s.trackAuthEvent(r, "auth_callback_failed", nil, "token_verify_failed", map[string]interface{}{"stage": "verify"})
		writeError(w, 500, "token verify failed")
		return
	}

	// A login that confirms an MCP token mints the token and stops: it does
	// not sign the character in or change the active session.
	if entry.MintTokenName != "" {
		s.finishMintTokenConfirmation(w, entry, info.CharacterID, info.CharacterName)
		return
	}

	// Save session
	userID := strings.TrimSpace(entry.UserID)
	if !isValidUserID(userID) {
		userID = userIDFromRequest(r)
	}
	// user_id is a browser cookie, not an EVE identity. Without this, a second
	// browser logging into a character that already lives under a different
	// user_id -- a laptop logging into the same account a desktop already
	// uses -- forks into a second, empty account: none of the first browser's
	// holding rules, industry projects or config would be there, and the two
	// would never converge on their own. Checked before the session is saved,
	// so nothing is ever written under the fresh id to begin with; the home
	// id, once adopted, is what every future login and request from this
	// browser carries.
	if s.sessions != nil {
		if homeUserID, found := s.sessions.FindUserIDForCharacter(info.CharacterID); found && homeUserID != userID {
			userID = homeUserID
		}
	}
	userID = s.setUserIDCookie(w, r, userID)
	sess := &auth.Session{
		CharacterID:   info.CharacterID,
		CharacterName: info.CharacterName,
		AccessToken:   tok.AccessToken,
		RefreshToken:  tok.RefreshToken,
		ExpiresAt:     time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second),
	}
	if err := s.sessions.SaveAndActivateForUser(userID, sess); err != nil {
		log.Printf("[AUTH] Save session error: %v", err)
		characterID := info.CharacterID
		s.trackAuthEvent(r, "auth_callback_failed", &characterID, "save_session_failed", map[string]interface{}{"stage": "save"})
		writeError(w, 500, "save session failed")
		return
	}
	s.bumpAuthRevision(userID)
	characterID := info.CharacterID
	s.trackAuthEventForUser(r, userID, "auth_callback_success", &characterID, "", map[string]interface{}{
		"desktop":        entry.Desktop,
		"character_name": info.CharacterName,
	})
	s.trackUserSnapshotForUser(r, userID, "auth_session", &characterID, map[string]interface{}{
		"character_id":   info.CharacterID,
		"character_name": info.CharacterName,
		"desktop":        entry.Desktop,
	})

	log.Printf("[AUTH] Logged in as %s (ID: %d)", info.CharacterName, info.CharacterID)

	// Check whether the login was initiated from the desktop app.
	if !entry.Desktop {
		// Web browser: redirect back to the frontend (original behaviour).
		http.Redirect(w, r, "/", http.StatusTemporaryRedirect)
		return
	}

	// Desktop: show a styled success page in the system browser.
	// The desktop app detects login via polling /api/auth/status.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en">
<head><meta charset="utf-8"><title>EVE Flipper - Login</title>
<style>
*{margin:0;padding:0;box-sizing:border-box}
body{background:#0d1117;color:#c9d1d9;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Helvetica,Arial,sans-serif;
display:flex;align-items:center;justify-content:center;min-height:100vh}
.card{text-align:center;padding:3rem 4rem;border:1px solid #30363d;border-radius:12px;background:#161b22}
.avatar{width:64px;height:64px;border-radius:8px;margin-bottom:1rem}
h1{font-size:1.5rem;color:#58a6ff;margin-bottom:.5rem}
p{color:#8b949e;margin-bottom:.25rem}
.hint{margin-top:1.5rem;font-size:.85rem;color:#484f58}
</style></head>
<body><div class="card">
<img class="avatar" src="https://images.evetech.net/characters/%d/portrait?size=128" alt="">
<h1>%s</h1>
<p>Login successful!</p>
<p class="hint">You can close this tab and return to EVE Flipper.</p>
</div>
<script>setTimeout(function(){window.close()},4000)</script>
</body></html>`, info.CharacterID, html.EscapeString(info.CharacterName))
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	s.writeAuthStatus(w, userID)
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	var characterID *int64
	if s.sessions != nil {
		if sess := s.sessions.GetForUser(userID); sess != nil && sess.CharacterID > 0 {
			id := sess.CharacterID
			characterID = &id
		}
	}
	if s.sessions != nil {
		s.sessions.DeleteForUser(userID)
	}
	s.bumpAuthRevision(userID)
	s.clearWalletTxnCache()
	log.Println("[AUTH] Logged out")
	s.trackAuthEvent(r, "logout", characterID, "", nil)
	s.writeAuthStatus(w, userID)
}

func (s *Server) handleAuthCharacterSelect(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.sessions == nil {
		writeError(w, 401, "not logged in")
		return
	}
	var req struct {
		CharacterID int64 `json:"character_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if req.CharacterID <= 0 {
		writeError(w, 400, "character_id is required")
		return
	}
	if err := s.sessions.SetActiveForUser(userID, req.CharacterID); err != nil {
		writeError(w, 404, err.Error())
		return
	}
	s.bumpAuthRevision(userID)
	s.clearWalletTxnCache()
	s.writeAuthStatus(w, userID)
}

func (s *Server) handleAuthCharacterDelete(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.sessions == nil {
		writeError(w, 401, "not logged in")
		return
	}
	characterID, err := strconv.ParseInt(r.PathValue("characterID"), 10, 64)
	if err != nil || characterID <= 0 {
		writeError(w, 400, "invalid characterID")
		return
	}
	if err := s.sessions.DeleteByCharacterIDForUser(userID, characterID); err != nil {
		writeError(w, 500, "delete failed: "+err.Error())
		return
	}
	s.bumpAuthRevision(userID)
	s.clearWalletTxnCache()
	s.writeAuthStatus(w, userID)
}

func (s *Server) handleAuthCharacter(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	type charInfo struct {
		CharacterID   int64                        `json:"character_id"`
		CharacterName string                       `json:"character_name"`
		Wallet        float64                      `json:"wallet"`
		Orders        []esi.CharacterOrder         `json:"orders"`
		OrderHistory  []esi.HistoricalOrder        `json:"order_history"`
		Transactions  []esi.WalletTransaction      `json:"transactions"`
		Assets        []esi.CharacterAsset         `json:"assets"`
		IndustryJobs  []esi.CharacterIndustryJob   `json:"industry_jobs"`
		Skills        *esi.SkillSheet              `json:"skills"`
		Risk          *engine.PortfolioRiskSummary `json:"risk,omitempty"`
	}

	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	// `owner` wins when present: it is the only param that can name a
	// corporation. Clients send both, so older callers are unaffected.
	owner, hasOwner, ownerErr := parseOwnerScope(r)
	if ownerErr != nil {
		writeError(w, 400, ownerErr.Error())
		return
	}
	if hasOwner {
		characterID, allScope = 0, false
		if owner.AllCharacters {
			allScope = true
		} else if len(owner.Characters) == 1 {
			characterID = owner.Characters[0]
		}
	}

	var selectedSessions []*auth.Session
	if hasOwner && !owner.hasChars() {
		// Corporation-only: nothing to fetch per character, but the request
		// still has to be authenticated to read that user's archive.
		if s.sessions == nil || s.sessions.GetForUser(userID) == nil {
			writeError(w, 401, "not logged in")
			return
		}
	} else {
		selectedSessions, err = s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, true)
		if err != nil {
			if strings.Contains(err.Error(), "not logged in") {
				writeError(w, 401, err.Error())
			} else {
				writeError(w, 400, err.Error())
			}
			return
		}
	}

	fetchOne := func(sess *auth.Session) (*charInfo, error) {
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			return nil, tokenErr
		}

		result := &charInfo{
			CharacterID:   sess.CharacterID,
			CharacterName: sess.CharacterName,
			Orders:        []esi.CharacterOrder{},
			OrderHistory:  []esi.HistoricalOrder{},
			Transactions:  []esi.WalletTransaction{},
			Assets:        []esi.CharacterAsset{},
			IndustryJobs:  []esi.CharacterIndustryJob{},
		}

		// Fetch all character data in parallel for faster popup loading.
		var wgChar sync.WaitGroup
		var muChar sync.Mutex

		wgChar.Add(7)

		go func() {
			defer wgChar.Done()
			if balance, fetchErr := s.esi.GetWalletBalance(sess.CharacterID, token); fetchErr == nil {
				if s.db != nil {
					if archiveErr := s.db.UpdateWalletArchiveBalance(userID, sess.CharacterID, balance); archiveErr != nil {
						log.Printf("[AUTH] Wallet balance archive error (%s): %v", sess.CharacterName, archiveErr)
					}
				}
				muChar.Lock()
				result.Wallet = balance
				muChar.Unlock()
			} else {
				log.Printf("[AUTH] Wallet error (%s): %v", sess.CharacterName, fetchErr)
			}
		}()

		go func() {
			defer wgChar.Done()
			if orders, fetchErr := s.esi.GetCharacterOrders(sess.CharacterID, token); fetchErr == nil {
				muChar.Lock()
				result.Orders = orders
				muChar.Unlock()
			} else {
				log.Printf("[AUTH] Orders error (%s): %v", sess.CharacterName, fetchErr)
			}
		}()

		go func() {
			defer wgChar.Done()
			if history, fetchErr := s.esi.GetOrderHistory(sess.CharacterID, token); fetchErr == nil {
				muChar.Lock()
				result.OrderHistory = history
				muChar.Unlock()
			} else {
				log.Printf("[AUTH] Order history error (%s): %v", sess.CharacterName, fetchErr)
			}
		}()

		go func() {
			defer wgChar.Done()
			if txns, fetchErr := s.esi.GetWalletTransactions(sess.CharacterID, token); fetchErr == nil {
				s.enrichWalletTransactionTypeNames(txns)
				if s.db != nil {
					if _, archiveErr := s.db.UpsertWalletTransactionsForUser(userID, sess.CharacterID, txns); archiveErr != nil {
						log.Printf("[AUTH] Transactions archive error (%s): %v", sess.CharacterName, archiveErr)
					}
				}
				muChar.Lock()
				result.Transactions = txns
				muChar.Unlock()
			} else {
				log.Printf("[AUTH] Transactions error (%s): %v", sess.CharacterName, fetchErr)
			}
		}()

		go func() {
			defer wgChar.Done()
			if assets, fetchErr := s.esi.GetCharacterAssets(sess.CharacterID, token); fetchErr == nil {
				muChar.Lock()
				result.Assets = assets
				muChar.Unlock()
			} else {
				log.Printf("[AUTH] Assets error (%s): %v", sess.CharacterName, fetchErr)
			}
		}()

		go func() {
			defer wgChar.Done()
			if jobs, fetchErr := s.esi.GetCharacterIndustryJobs(sess.CharacterID, token, false); fetchErr == nil {
				muChar.Lock()
				result.IndustryJobs = jobs
				muChar.Unlock()
			} else {
				log.Printf("[AUTH] Industry jobs error (%s): %v", sess.CharacterName, fetchErr)
			}
		}()

		go func() {
			defer wgChar.Done()
			if skills, fetchErr := s.esi.GetSkills(sess.CharacterID, token); fetchErr == nil {
				if s.db != nil {
					if archiveErr := s.db.UpdateCharacterTotalSPForUser(userID, sess.CharacterID, skills.TotalSP); archiveErr != nil {
						log.Printf("[AUTH] Skills archive error (%s): %v", sess.CharacterName, archiveErr)
					}
				}
				muChar.Lock()
				result.Skills = skills
				muChar.Unlock()
			} else {
				log.Printf("[AUTH] Skills error (%s): %v", sess.CharacterName, fetchErr)
			}
		}()

		wgChar.Wait()
		return result, nil
	}

	collected := make([]*charInfo, 0, len(selectedSessions))
	for _, sess := range selectedSessions {
		info, fetchErr := fetchOne(sess)
		if fetchErr != nil {
			log.Printf("[AUTH] Failed to fetch character (%s): %v", sess.CharacterName, fetchErr)
			if !allScope {
				writeError(w, 401, fetchErr.Error())
				return
			}
			continue
		}
		collected = append(collected, info)
	}
	if len(collected) == 0 && len(selectedSessions) > 0 {
		writeError(w, 401, "failed to fetch character data")
		return
	}

	var result charInfo
	if allScope || len(collected) != 1 {
		result = charInfo{
			CharacterID:   0,
			CharacterName: "All Characters",
			Orders:        []esi.CharacterOrder{},
			OrderHistory:  []esi.HistoricalOrder{},
			Transactions:  []esi.WalletTransaction{},
			Assets:        []esi.CharacterAsset{},
			IndustryJobs:  []esi.CharacterIndustryJob{},
		}
		for _, part := range collected {
			result.Wallet += part.Wallet
			result.Orders = append(result.Orders, part.Orders...)
			result.OrderHistory = append(result.OrderHistory, part.OrderHistory...)
			result.Transactions = append(result.Transactions, part.Transactions...)
			result.Assets = append(result.Assets, part.Assets...)
			result.IndustryJobs = append(result.IndustryJobs, part.IndustryJobs...)
		}
		if hasOwner {
			result.CharacterName = owner.displayName()
		}
	} else {
		result = *collected[0]
	}
	if s.db != nil {
		var archivedTxns []esi.WalletTransaction
		var archiveErr error
		if hasOwner {
			archivedTxns, archiveErr = s.db.ListArchivedWalletTransactionsForScope(
				userID, s.walletScopeFilterForOwner(userID, owner, selectedSessions), time.Time{}, 100000)
		} else {
			archivedTxns, archiveErr = s.db.ListArchivedWalletTransactions(
				userID, characterIDsForSessions(selectedSessions), time.Time{}, 100000)
		}
		// The live fetch above has already been upserted into the archive, so
		// the archive is a superset whenever it returned anything at all — and
		// for an owner scope it is the only source that covers corp wallets.
		if archiveErr == nil && len(archivedTxns) > 0 && (hasOwner || len(archivedTxns) > len(result.Transactions)) {
			s.enrichWalletTransactionTypeNames(archivedTxns)
			result.Transactions = archivedTxns
		} else if archiveErr != nil {
			log.Printf("[AUTH] Character transactions archive read error: %v", archiveErr)
		}
		if hasOwner {
			stampOwnerNames(result.Transactions, s.ownerNamesForUser(userID))
		}
	}

	// Enrich orders with type/location names
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()

	if sdeData != nil {
		// Collect all location IDs for prefetch
		locationIDs := make(map[int64]bool)
		for _, o := range result.Orders {
			locationIDs[o.LocationID] = true
		}
		for _, o := range result.OrderHistory {
			locationIDs[o.LocationID] = true
		}
		for _, t := range result.Transactions {
			locationIDs[t.LocationID] = true
		}
		for _, a := range result.Assets {
			locationIDs[a.LocationID] = true
		}
		for _, j := range result.IndustryJobs {
			if j.FacilityID > 0 {
				locationIDs[j.FacilityID] = true
			}
			if j.StationID > 0 {
				locationIDs[j.StationID] = true
			}
			if j.BlueprintLocationID > 0 {
				locationIDs[j.BlueprintLocationID] = true
			}
			if j.OutputLocationID > 0 {
				locationIDs[j.OutputLocationID] = true
			}
		}
		s.esi.PrefetchStationNames(locationIDs)

		// Enrich active orders
		for i := range result.Orders {
			if t, ok := sdeData.Types[result.Orders[i].TypeID]; ok {
				result.Orders[i].TypeName = t.Name
			}
			result.Orders[i].LocationName = s.esi.StationName(result.Orders[i].LocationID)
		}

		// Enrich order history
		for i := range result.OrderHistory {
			if t, ok := sdeData.Types[result.OrderHistory[i].TypeID]; ok {
				result.OrderHistory[i].TypeName = t.Name
			}
			result.OrderHistory[i].LocationName = s.esi.StationName(result.OrderHistory[i].LocationID)
		}

		// Enrich transactions
		for i := range result.Transactions {
			if t, ok := sdeData.Types[result.Transactions[i].TypeID]; ok {
				result.Transactions[i].TypeName = t.Name
			}
			result.Transactions[i].LocationName = s.esi.StationName(result.Transactions[i].LocationID)
		}

		for i := range result.Assets {
			if t, ok := sdeData.Types[result.Assets[i].TypeID]; ok {
				result.Assets[i].TypeName = t.Name
			}
			result.Assets[i].LocationName = s.esi.StationName(result.Assets[i].LocationID)
		}

		for i := range result.IndustryJobs {
			if t, ok := sdeData.Types[result.IndustryJobs[i].ProductTypeID]; ok {
				result.IndustryJobs[i].ProductTypeName = t.Name
			}
			if t, ok := sdeData.Types[result.IndustryJobs[i].BlueprintTypeID]; ok {
				result.IndustryJobs[i].BlueprintTypeName = t.Name
			}
			if result.IndustryJobs[i].FacilityID > 0 {
				result.IndustryJobs[i].FacilityName = s.esi.StationName(result.IndustryJobs[i].FacilityID)
			} else if result.IndustryJobs[i].StationID > 0 {
				result.IndustryJobs[i].FacilityName = s.esi.StationName(result.IndustryJobs[i].StationID)
			}
		}
	}

	sort.Slice(result.IndustryJobs, func(i, j int) bool {
		return result.IndustryJobs[i].EndDate < result.IndustryJobs[j].EndDate
	})

	// Compute portfolio risk summary from recent wallet transactions.
	if len(result.Transactions) > 0 {
		if risk := engine.ComputePortfolioRiskFromTransactions(result.Transactions); risk != nil {
			result.Risk = risk
		}
	}

	var snapshotCharacterID *int64
	if result.CharacterID > 0 {
		id := result.CharacterID
		snapshotCharacterID = &id
	}
	s.trackUserSnapshot(r, "auth_character", snapshotCharacterID, map[string]interface{}{
		"character_id":   result.CharacterID,
		"character_name": result.CharacterName,
		"wallet_balance": result.Wallet,
		"orders":         result.Orders,
		"order_history":  result.OrderHistory,
		"transactions":   result.Transactions,
		"assets":         result.Assets,
		"industry_jobs":  result.IndustryJobs,
		"skills":         result.Skills,
		"risk":           result.Risk,
	})

	writeJSON(w, result)
}

func (s *Server) handleAuthLocation(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, false)
	if err != nil {
		if strings.Contains(err.Error(), "not logged in") {
			writeError(w, 401, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}
	sess := selectedSessions[0]

	token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
	if err != nil {
		writeError(w, 401, err.Error())
		return
	}

	loc, err := s.esi.GetCharacterLocation(sess.CharacterID, token)
	if err != nil {
		writeError(w, 500, "failed to get location: "+err.Error())
		return
	}

	// Resolve system name from SDE
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()

	result := struct {
		SolarSystemID   int32  `json:"solar_system_id"`
		SolarSystemName string `json:"solar_system_name"`
		StationID       int64  `json:"station_id,omitempty"`
		StationName     string `json:"station_name,omitempty"`
	}{
		SolarSystemID: loc.SolarSystemID,
	}

	if sdeData != nil {
		if sys, ok := sdeData.Systems[loc.SolarSystemID]; ok {
			result.SolarSystemName = sys.Name
		}
	}

	// Get station name if docked
	if loc.StationID != 0 {
		result.StationID = loc.StationID
		result.StationName = s.esi.StationName(loc.StationID)
	} else if loc.StructureID != 0 {
		result.StationID = loc.StructureID
		result.StationName = s.esi.StationName(loc.StructureID)
	}

	writeJSON(w, result)
}

func (s *Server) handleAuthUndercuts(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, true)
	if err != nil {
		if strings.Contains(err.Error(), "not logged in") {
			writeError(w, 401, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}

	// Fetch active orders for the selected scope.
	var orders []esi.CharacterOrder
	for _, sess := range selectedSessions {
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			log.Printf("[AUTH] Undercuts token error (%s): %v", sess.CharacterName, tokenErr)
			if !allScope {
				writeError(w, 401, tokenErr.Error())
				return
			}
			continue
		}
		charOrders, fetchErr := s.esi.GetCharacterOrders(sess.CharacterID, token)
		if fetchErr != nil {
			log.Printf("[AUTH] Undercuts orders error (%s): %v", sess.CharacterName, fetchErr)
			if !allScope {
				writeError(w, 500, "failed to fetch orders: "+fetchErr.Error())
				return
			}
			continue
		}
		orders = append(orders, charOrders...)
	}

	if len(orders) == 0 {
		writeJSON(w, []engine.UndercutStatus{})
		return
	}

	// Collect unique (region, type) pairs.
	type regionType struct {
		regionID int32
		typeID   int32
	}
	pairs := make(map[regionType]bool)
	for _, o := range orders {
		pairs[regionType{o.RegionID, o.TypeID}] = true
	}

	// Fetch regional orders for each unique type (concurrently, with semaphore).
	// Limit concurrency to 10 to avoid ESI rate-limit issues.
	type fetchResult struct {
		orders []esi.MarketOrder
		err    error
	}
	results := make(map[regionType]fetchResult)
	var mu sync.Mutex
	var wg sync.WaitGroup
	undercutSem := make(chan struct{}, 10) // limit to 10 concurrent ESI requests

	for pair := range pairs {
		wg.Add(1)
		go func(rt regionType) {
			defer wg.Done()
			undercutSem <- struct{}{}
			ro, fetchErr := s.esi.FetchRegionOrdersByTypeContext(r.Context(), rt.regionID, rt.typeID)
			<-undercutSem
			mu.Lock()
			results[rt] = fetchResult{ro, fetchErr}
			mu.Unlock()
		}(pair)
	}
	wg.Wait()

	// Flatten all regional orders into one slice.
	var allRegional []esi.MarketOrder
	for _, fr := range results {
		if fr.err == nil {
			allRegional = append(allRegional, fr.orders...)
		}
	}

	// Optional broker fee query param enables the relist-cost fields on
	// each UndercutStatus. Default 0 = no fee analysis (pre-P2.7 shape).
	brokerFeePct := 0.0
	if v := strings.TrimSpace(r.URL.Query().Get("broker_fee_percent")); v != "" {
		if parsed, parseErr := strconv.ParseFloat(v, 64); parseErr == nil {
			brokerFeePct = clampFloat64(parsed, 0, 100)
		}
	}
	undercuts := engine.AnalyzeUndercutsWithRelistFee(orders, allRegional, brokerFeePct)
	writeJSON(w, undercuts)
}

func (s *Server) handleAuthGetStationTradeStates(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.db == nil {
		writeJSON(w, map[string]interface{}{
			"tab":    "station",
			"states": []db.TradeState{},
		})
		return
	}

	tab := strings.TrimSpace(r.URL.Query().Get("tab"))
	if tab == "" {
		tab = "station"
	}
	currentRevision := int64(0)
	if v := strings.TrimSpace(r.URL.Query().Get("current_revision")); v != "" {
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, 400, "invalid current_revision")
			return
		}
		currentRevision = parsed
	}
	pruned := int64(0)
	if currentRevision > 0 {
		n, err := s.db.DeleteExpiredDoneTradeStatesForUser(userID, tab, currentRevision)
		if err != nil {
			writeError(w, 500, "failed to prune expired trade states")
			return
		}
		pruned = n
	}

	states, err := s.db.ListTradeStatesForUser(userID, tab)
	if err != nil {
		writeError(w, 500, "failed to list trade states")
		return
	}
	if states == nil {
		states = []db.TradeState{}
	}
	writeJSON(w, map[string]interface{}{
		"tab":    tab,
		"pruned": pruned,
		"states": states,
	})
}

func (s *Server) handleAuthSetStationTradeState(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	var req struct {
		Tab           string `json:"tab"`
		TypeID        int32  `json:"type_id"`
		StationID     int64  `json:"station_id"`
		RegionID      int32  `json:"region_id"`
		Mode          string `json:"mode"`
		UntilRevision int64  `json:"until_revision"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != db.TradeStateModeDone && mode != db.TradeStateModeIgnored {
		writeError(w, 400, "mode must be done or ignored")
		return
	}
	if req.TypeID <= 0 || req.StationID <= 0 {
		writeError(w, 400, "type_id and station_id are required")
		return
	}
	if mode == db.TradeStateModeDone && req.UntilRevision <= 0 {
		req.UntilRevision = time.Now().UTC().Unix()
	}
	if mode == db.TradeStateModeIgnored {
		req.UntilRevision = 0
	}

	err := s.db.UpsertTradeStateForUser(userID, db.TradeState{
		Tab:           req.Tab,
		TypeID:        req.TypeID,
		StationID:     req.StationID,
		RegionID:      req.RegionID,
		Mode:          mode,
		UntilRevision: req.UntilRevision,
	})
	if err != nil {
		writeError(w, 500, "failed to save trade state")
		return
	}
	writeJSON(w, map[string]interface{}{
		"ok": true,
	})
}

func (s *Server) handleAuthDeleteStationTradeStates(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	var req struct {
		Tab  string             `json:"tab"`
		Keys []db.TradeStateKey `json:"keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if len(req.Keys) == 0 {
		writeJSON(w, map[string]interface{}{
			"ok":      true,
			"deleted": 0,
		})
		return
	}

	if err := s.db.DeleteTradeStatesForUser(userID, req.Tab, req.Keys); err != nil {
		writeError(w, 500, "failed to delete trade states")
		return
	}
	writeJSON(w, map[string]interface{}{
		"ok":      true,
		"deleted": len(req.Keys),
	})
}

func (s *Server) handleAuthClearStationTradeStates(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	var req struct {
		Tab  string `json:"tab"`
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "" && mode != db.TradeStateModeDone && mode != db.TradeStateModeIgnored {
		writeError(w, 400, "mode must be empty, done, or ignored")
		return
	}
	deleted, err := s.db.ClearTradeStatesForUser(userID, req.Tab, mode)
	if err != nil {
		writeError(w, 500, "failed to clear trade states")
		return
	}
	writeJSON(w, map[string]interface{}{
		"ok":      true,
		"deleted": deleted,
	})
}

func (s *Server) handleAuthListIndustryProjects(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	status := strings.TrimSpace(r.URL.Query().Get("status"))
	limit := 100
	if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil || parsed <= 0 {
			writeError(w, 400, "invalid limit")
			return
		}
		limit = parsed
	}

	projects, err := s.db.ListIndustryProjectsForUser(userID, status, limit)
	if err != nil {
		writeError(w, 500, "failed to list industry projects")
		return
	}
	if projects == nil {
		projects = []db.IndustryProject{}
	}
	writeJSON(w, map[string]interface{}{
		"projects": projects,
		"count":    len(projects),
	})
}

func (s *Server) handleAuthCreateIndustryProject(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	var req struct {
		Name     string      `json:"name"`
		Status   string      `json:"status"`
		Strategy string      `json:"strategy"`
		Notes    string      `json:"notes"`
		Params   interface{} `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, 400, "name is required")
		return
	}

	project, err := s.db.CreateIndustryProjectForUser(userID, db.IndustryProjectCreateInput{
		Name:     req.Name,
		Status:   req.Status,
		Strategy: req.Strategy,
		Notes:    req.Notes,
		Params:   req.Params,
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "name is required") {
			writeError(w, 400, err.Error())
			return
		}
		writeError(w, 500, "failed to create industry project")
		return
	}
	writeJSON(w, map[string]interface{}{
		"ok":      true,
		"project": project,
	})
}

func (s *Server) handleAuthIndustryProjectSnapshot(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	projectIDStr := strings.TrimSpace(r.PathValue("projectID"))
	projectID, err := strconv.ParseInt(projectIDStr, 10, 64)
	if err != nil || projectID <= 0 {
		writeError(w, 400, "invalid project id")
		return
	}

	snapshot, err := s.db.GetIndustryProjectSnapshotForUser(userID, projectID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || strings.Contains(strings.ToLower(err.Error()), "project not found") {
			writeError(w, 404, "industry project not found")
			return
		}
		writeError(w, 500, "failed to get industry project snapshot")
		return
	}
	s.stampMaterialDiffVolumes(snapshot.MaterialDiff)
	writeJSON(w, snapshot)
}

// stampMaterialDiffVolumes fills in per-unit packaged volume from the SDE.
// Volume is static reference data rather than project state, so it is
// resolved at read time instead of being persisted with the plan.
func (s *Server) stampMaterialDiffVolumes(diffs []db.IndustryMaterialDiff) {
	for i := range diffs {
		diffs[i].UnitVolume = s.packagedVolumeForExecution(diffs[i].TypeID, 0)
	}
}

func (s *Server) handleAuthDeleteIndustryProject(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}
	projectID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("projectID")), 10, 64)
	if err != nil || projectID <= 0 {
		writeError(w, 400, "invalid project id")
		return
	}
	if err := s.db.DeleteIndustryProjectForUser(userID, projectID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "project not found")
			return
		}
		writeError(w, 500, "failed to delete industry project")
		return
	}
	writeJSON(w, map[string]interface{}{
		"ok":      true,
		"deleted": true,
	})
}

func (s *Server) handleAuthUpdateIndustryProjectStatus(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}
	projectID, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("projectID")), 10, 64)
	if err != nil || projectID <= 0 {
		writeError(w, 400, "invalid project id")
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, 400, "invalid json")
			return
		}
	}
	if err := s.db.UpdateIndustryProjectStatusForUser(userID, projectID, req.Status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "project not found")
			return
		}
		writeError(w, 400, err.Error())
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true})
}

func (s *Server) handleAuthPreviewIndustryProjectPlan(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	projectIDStr := strings.TrimSpace(r.PathValue("projectID"))
	projectID, err := strconv.ParseInt(projectIDStr, 10, 64)
	if err != nil || projectID <= 0 {
		writeError(w, 400, "invalid project id")
		return
	}

	var patch db.IndustryPlanPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, 400, "invalid json")
		return
	}

	preview, err := s.db.PreviewIndustryPlanForUser(userID, projectID, patch)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || strings.Contains(strings.ToLower(err.Error()), "project not found") {
			writeError(w, 404, "industry project not found")
			return
		}
		writeError(w, 500, "failed to preview industry plan")
		return
	}
	writeJSON(w, preview)
}

func (s *Server) handleAuthPlanIndustryProject(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	projectIDStr := strings.TrimSpace(r.PathValue("projectID"))
	projectID, err := strconv.ParseInt(projectIDStr, 10, 64)
	if err != nil || projectID <= 0 {
		writeError(w, 400, "invalid project id")
		return
	}

	var patch db.IndustryPlanPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	summary, err := s.db.ApplyIndustryPlanForUser(userID, projectID, patch)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || strings.Contains(strings.ToLower(err.Error()), "project not found") {
			writeError(w, 404, "industry project not found")
			return
		}
		writeError(w, 500, "failed to apply industry plan")
		return
	}
	writeJSON(w, map[string]interface{}{
		"ok":      true,
		"summary": summary,
	})
}

func (s *Server) handleAuthRebalanceIndustryProjectMaterials(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	projectIDStr := strings.TrimSpace(r.PathValue("projectID"))
	projectID, err := strconv.ParseInt(projectIDStr, 10, 64)
	if err != nil || projectID <= 0 {
		writeError(w, 400, "invalid project id")
		return
	}

	var req struct {
		Scope          string  `json:"scope"`
		CharacterID    int64   `json:"character_id"`
		LookbackDays   int     `json:"lookback_days"`
		Strategy       string  `json:"strategy"`
		WarehouseScope string  `json:"warehouse_scope"`
		LocationIDs    []int64 `json:"location_ids"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, 400, "invalid json")
			return
		}
	}

	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope == "" {
		scope = "single"
	}
	if scope != "single" && scope != "all" {
		writeError(w, 400, "scope must be single or all")
		return
	}
	allScope := scope == "all"
	if allScope && req.CharacterID > 0 {
		writeError(w, 400, "character_id and scope=all cannot be combined")
		return
	}

	selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, req.CharacterID, allScope, true)
	if err != nil {
		if strings.Contains(err.Error(), "not logged in") {
			writeError(w, 401, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}

	lookbackDays := req.LookbackDays
	if lookbackDays <= 0 {
		lookbackDays = 180
	}
	if lookbackDays > 365 {
		lookbackDays = 365
	}

	strategy := strings.ToLower(strings.TrimSpace(req.Strategy))
	if strategy == "" {
		strategy = "preserve"
	}
	if strategy != "preserve" && strategy != "buy" && strategy != "build" {
		writeError(w, 400, "strategy must be preserve, buy, or build")
		return
	}

	warehouseScope := strings.ToLower(strings.TrimSpace(req.WarehouseScope))
	if warehouseScope == "" {
		warehouseScope = "location_first"
	}
	if warehouseScope != "global" && warehouseScope != "location_first" && warehouseScope != "strict_location" {
		writeError(w, 400, "warehouse_scope must be global, location_first, or strict_location")
		return
	}

	locationFilter := make(map[int64]struct{}, len(req.LocationIDs))
	for _, locationID := range req.LocationIDs {
		if locationID <= 0 {
			continue
		}
		locationFilter[locationID] = struct{}{}
	}

	fetchTxns := func(sess *auth.Session) ([]esi.WalletTransaction, error) {
		if cached, ok := s.getWalletTxnCache(sess.CharacterID); ok {
			s.enrichWalletTransactionTypeNames(cached)
			return cached, nil
		}
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			return nil, tokenErr
		}
		freshTxns, fetchErr := s.esi.GetWalletTransactions(sess.CharacterID, token)
		if fetchErr != nil {
			return nil, fetchErr
		}
		s.enrichWalletTransactionTypeNames(freshTxns)
		if s.db != nil {
			if _, archiveErr := s.db.UpsertWalletTransactionsForUser(userID, sess.CharacterID, freshTxns); archiveErr != nil {
				log.Printf("[AUTH] Industry material rebalance transaction archive error (%s): %v", sess.CharacterName, archiveErr)
			}
		}
		s.setWalletTxnCache(sess.CharacterID, freshTxns)
		return freshTxns, nil
	}

	var txns []esi.WalletTransaction
	for _, sess := range selectedSessions {
		part, fetchErr := fetchTxns(sess)
		if fetchErr != nil {
			log.Printf("[AUTH] Industry material rebalance txns error (%s): %v", sess.CharacterName, fetchErr)
			if !allScope {
				writeError(w, 500, "failed to fetch transactions: "+fetchErr.Error())
				return
			}
			continue
		}
		txns = append(txns, part...)
	}
	if s.db != nil {
		if archivedTxns, archiveErr := s.db.ListArchivedWalletTransactions(userID, characterIDsForSessions(selectedSessions), time.Time{}, 100000); archiveErr == nil && len(archivedTxns) > len(txns) {
			s.enrichWalletTransactionTypeNames(archivedTxns)
			txns = archivedTxns
		} else if archiveErr != nil {
			log.Printf("[AUTH] Industry material rebalance transaction archive read error: %v", archiveErr)
		}
	}
	if len(txns) == 0 && len(selectedSessions) > 0 {
		if allScope {
			writeError(w, 500, "failed to fetch transactions for selected characters")
		} else {
			writeError(w, 500, "failed to fetch transactions")
		}
		return
	}

	openPositions := make([]engine.OpenPosition, 0)
	if pnl := engine.ComputePortfolioPnL(txns, lookbackDays); pnl != nil && len(pnl.OpenPositions) > 0 {
		openPositions = pnl.OpenPositions
	}

	stockByType := make(map[int32]int64, len(openPositions))
	stockByTypeLocation := make(map[int32]map[int64]int64, len(openPositions))
	stockLocations := make(map[int64]struct{}, 32)
	var stockUnits int64
	positionsUsed := 0
	for _, pos := range openPositions {
		if pos.Quantity <= 0 {
			continue
		}
		if len(locationFilter) > 0 {
			if _, ok := locationFilter[pos.LocationID]; !ok {
				continue
			}
		}
		stockByType[pos.TypeID] += pos.Quantity
		if pos.LocationID > 0 {
			byLocation := stockByTypeLocation[pos.TypeID]
			if byLocation == nil {
				byLocation = make(map[int64]int64, 4)
				stockByTypeLocation[pos.TypeID] = byLocation
			}
			byLocation[pos.LocationID] += pos.Quantity
			stockLocations[pos.LocationID] = struct{}{}
		}
		stockUnits += pos.Quantity
		positionsUsed++
	}

	materials, err := s.db.RebalanceIndustryProjectMaterialsFromStockForUser(
		userID,
		projectID,
		stockByType,
		stockByTypeLocation,
		warehouseScope,
		strategy,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "industry project not found")
			return
		}
		writeError(w, 500, "failed to rebalance industry materials")
		return
	}

	var availableQty int64
	var missingQty int64
	for _, row := range materials {
		availableQty += row.AvailableQty
		covered := row.AvailableQty + row.BuyQty + row.BuildQty
		missing := row.RequiredQty - covered
		if missing > 0 {
			missingQty += missing
		}
	}

	writeJSON(w, map[string]interface{}{
		"ok":        true,
		"materials": materials,
		"summary": map[string]interface{}{
			"project_id":            projectID,
			"updated":               len(materials),
			"scope":                 scope,
			"lookback_days":         lookbackDays,
			"strategy":              strategy,
			"warehouse_scope":       warehouseScope,
			"transactions":          len(txns),
			"positions_total":       len(openPositions),
			"positions_used":        positionsUsed,
			"stock_types":           len(stockByType),
			"stock_locations":       len(stockLocations),
			"stock_units":           stockUnits,
			"allocated_available":   availableQty,
			"remaining_missing_qty": missingQty,
			"location_filter_count": len(locationFilter),
		},
	})
}

// recalcRemainingCompute is the raw result of the recalc's material walk.
// Kept as a plain struct rather than a map return so tests can assert on
// counters without threading four returns through every call site.
type recalcRemainingCompute struct {
	requiredByType map[int32]int64
	// producedByType is what the project's own unfinished jobs will yield.
	// A component built in-project is a build obligation, not a purchase, so
	// this is what keeps it off the procurement list.
	producedByType map[int32]int64
	typeNames      map[int32]string
	unfinishedJobs int
	skippedJobs    int
}

// computeRecalcRemainingRequirements walks unfinished jobs in a project
// snapshot and returns the aggregated required-material totals plus job
// counters. Pure — no HTTP, no DB, no ESI — so the extraction lets tests
// exercise the interesting logic (job-status filter, BP resolution, ME
// application, aggregation across jobs) without the asset-fetch and
// authentication scaffolding around it.
//
// includedStatuses is applied case-insensitively after TrimSpace on the
// job's Status field, matching normalizeIndustryJobStatus semantics.
// Jobs whose linked task is missing, whose runs are non-positive with no
// task target_runs fallback, or whose product has no resolvable blueprint
// count against skippedJobs and don't contribute materials — intentional,
// so a partial snapshot returns partial answers rather than 500ing.
func computeRecalcRemainingRequirements(
	snapshot db.IndustryProjectSnapshot,
	sdeData *sde.Data,
	includedStatuses []string,
) recalcRemainingCompute {
	out := recalcRemainingCompute{
		requiredByType: make(map[int32]int64),
		producedByType: make(map[int32]int64),
		typeNames:      make(map[int32]string),
	}
	if sdeData == nil || sdeData.Industry == nil {
		return out
	}

	tasksByID := make(map[int64]*db.IndustryTask, len(snapshot.Tasks))
	for i := range snapshot.Tasks {
		t := &snapshot.Tasks[i]
		tasksByID[t.ID] = t
	}

	statusIncluded := make(map[string]struct{}, len(includedStatuses))
	for _, s := range includedStatuses {
		statusIncluded[strings.ToLower(strings.TrimSpace(s))] = struct{}{}
	}

	for i := range snapshot.Jobs {
		job := &snapshot.Jobs[i]
		if _, ok := statusIncluded[strings.ToLower(strings.TrimSpace(job.Status))]; !ok {
			continue
		}
		task, taskOK := tasksByID[job.TaskID]
		if !taskOK || task == nil {
			out.skippedJobs++
			continue
		}

		// Runs preference: job.Runs (post-install actuals) → task.TargetRuns
		// (planning intent). Clamp to at least 1 so a mis-recorded 0-run job
		// still contributes its blueprint's per-run material floor rather
		// than silently disappearing from the recalc.
		runs := job.Runs
		if runs <= 0 {
			runs = task.TargetRuns
		}
		if runs <= 0 {
			out.skippedJobs++
			continue
		}

		activity := strings.TrimSpace(job.Activity)
		if activity == "" {
			activity = strings.TrimSpace(task.Activity)
		}
		if activity == "" {
			out.skippedJobs++
			continue
		}

		// Parse constraints for ME and preferred blueprint_type_id.
		// The plan patch stores blueprint_type_id on the task's constraints,
		// so it's the reliable way to disambiguate an invention task's T1
		// source BP from the manufacturing task's T2 BP (both would map to
		// the same product otherwise).
		var (
			constraintME       int32
			constraintBpTypeID int32
		)
		if len(task.Constraints) > 0 {
			var raw map[string]interface{}
			if jsonErr := json.Unmarshal(task.Constraints, &raw); jsonErr == nil {
				if v, ok := raw["me"]; ok {
					if f, ok := v.(float64); ok {
						constraintME = int32(f)
					}
				}
				if v, ok := raw["blueprint_type_id"]; ok {
					if f, ok := v.(float64); ok {
						constraintBpTypeID = int32(f)
					}
				}
			}
		}

		// Locate the blueprint. Prefer the constraints-recorded ID so the
		// activity + BP pair is exactly what the plan intends. Fall back
		// to product-→-BP lookup (which resolves to the manufacturing
		// producer) for older plans without the constraint.
		var bp *sde.Blueprint
		if constraintBpTypeID > 0 {
			if b, ok := sdeData.Industry.Blueprints[constraintBpTypeID]; ok {
				bp = b
			}
		}
		if bp == nil {
			if b, ok := sdeData.Industry.GetBlueprintForProduct(task.ProductTypeID); ok {
				bp = b
			}
		}
		if bp == nil {
			out.skippedJobs++
			continue
		}

		// v1 doesn't persist per-task structure/rig context, so
		// structureBonus=0 and rigMEReduction=0. Under-counts material
		// reduction slightly for Raitaru/Azbel/Sotiyo builders; the
		// missing_qty is a "safe upper bound on what to still procure",
		// which is the direction we'd rather err in.
		mats := engine.CalculateActivityMaterialsExported(bp, activity, runs, constraintME, 0, 0)
		out.unfinishedJobs++

		// Credit this job's output. Only manufacturing and reactions produce
		// things that appear in another job's material bill; copy, invention
		// and research yield blueprints, which are never BOM lines, so
		// counting them here could only ever cancel out a requirement that
		// does not exist.
		switch strings.ToLower(activity) {
		case "manufacturing", "reaction":
			if perRun, _ := engine.BlueprintOutputPerRunExported(bp, task.ProductTypeID, activity); perRun > 0 {
				out.producedByType[task.ProductTypeID] += int64(perRun) * int64(runs)
				if _, seen := out.typeNames[task.ProductTypeID]; !seen {
					if t, ok := sdeData.Types[task.ProductTypeID]; ok {
						out.typeNames[task.ProductTypeID] = strings.TrimSpace(t.Name)
					}
				}
			}
		}

		for _, mat := range mats {
			if mat.TypeID <= 0 || mat.Quantity <= 0 {
				continue
			}
			out.requiredByType[mat.TypeID] += int64(mat.Quantity)
			if _, seen := out.typeNames[mat.TypeID]; !seen {
				if t, ok := sdeData.Types[mat.TypeID]; ok {
					out.typeNames[mat.TypeID] = strings.TrimSpace(t.Name)
				}
			}
		}
	}
	return out
}

// assembleRecalcRemainingDiffs turns the recalc walk's three tallies into the
// sorted diff rows the modal renders.
//
// The order the credits are applied in is the whole point. A component the
// project builds itself is covered by its own job, so the build credit comes
// off the requirement BEFORE stock and before anything is called missing.
// Without that, a T2 plan reports every intermediate as something to go buy —
// it is never in the hangar, because the plan is what creates it — and the
// modal's multibuy paste asks you to buy the components you are about to
// manufacture. Where the project builds only part of what it needs, the
// remainder still falls through to stock and then to the buy list.
//
// Pure so the credit order is testable without the asset fetch and auth
// scaffolding around it.
func assembleRecalcRemainingDiffs(
	requiredByType map[int32]int64,
	producedByType map[int32]int64,
	assetsByType map[int32]int64,
	typeNames map[int32]string,
) []db.IndustryMaterialDiff {
	diffs := make([]db.IndustryMaterialDiff, 0, len(requiredByType))
	for typeID, required := range requiredByType {
		build := producedByType[typeID]
		if build > required {
			build = required
		}
		if build < 0 {
			build = 0
		}
		// What the hangar or the market still has to supply.
		toSource := required - build
		available := assetsByType[typeID]
		if available > toSource {
			available = toSource
		}
		if available < 0 {
			available = 0
		}
		missing := toSource - available
		if missing < 0 {
			missing = 0
		}
		diffs = append(diffs, db.IndustryMaterialDiff{
			TypeID:       typeID,
			TypeName:     typeNames[typeID],
			RequiredQty:  required,
			AvailableQty: available,
			BuyQty:       missing,
			BuildQty:     build,
			MissingQty:   missing,
		})
	}
	sort.SliceStable(diffs, func(i, j int) bool {
		if diffs[i].MissingQty != diffs[j].MissingQty {
			return diffs[i].MissingQty > diffs[j].MissingQty
		}
		if diffs[i].RequiredQty != diffs[j].RequiredQty {
			return diffs[i].RequiredQty > diffs[j].RequiredQty
		}
		return diffs[i].TypeID < diffs[j].TypeID
	})
	return diffs
}

// handleAuthRecalcRemainingIndustryProjectMaterials recomputes material
// needs from scratch across a project's UNFINISHED jobs and compares against
// live asset counts. Non-destructive — the persisted plan is unchanged; this
// is a spot-check for "what do I still need to buy for the jobs I have left
// to run?" that avoids the mid-project drift the stored required_qty misses
// (side jobs, moves, contracts silently draining shared materials).
//
// Job-status filter: planned + queued always contribute. active + paused
// only when include_active_jobs is on — for active jobs the materials are
// already committed inside EVE, so the default excludes them to keep the
// number a "still to procure" total.
//
// The asset-fetching block mirrors handleAuthIndustryCoverage (personal
// GetCharacterAssets plus optional GetCorporationAssets gated on the role
// check). We intentionally inline the pattern instead of extracting a
// helper — with two callers, duplication is cheaper than a leaky abstraction
// across the two similarly-but-not-identically-shaped call sites.
// Consolidate when a third caller lands.
func (s *Server) handleAuthRecalcRemainingIndustryProjectMaterials(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}
	if s.esi == nil || s.sessions == nil || s.sso == nil {
		writeError(w, 503, "character ESI unavailable")
		return
	}

	projectIDStr := strings.TrimSpace(r.PathValue("projectID"))
	projectID, err := strconv.ParseInt(projectIDStr, 10, 64)
	if err != nil || projectID <= 0 {
		writeError(w, 400, "invalid project id")
		return
	}

	var req struct {
		IncludeCorpAssets bool `json:"include_corp_assets"`
		IncludeActiveJobs bool `json:"include_active_jobs"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, 400, "invalid json")
			return
		}
	}

	snapshot, err := s.db.GetIndustryProjectSnapshotForUser(userID, projectID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "project not found")
			return
		}
		writeError(w, 500, err.Error())
		return
	}

	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData == nil || sdeData.Industry == nil {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	// Status inclusion set.
	includedStatuses := []string{db.IndustryJobStatusPlanned, db.IndustryJobStatusQueued}
	if req.IncludeActiveJobs {
		includedStatuses = append(includedStatuses, db.IndustryJobStatusActive, db.IndustryJobStatusPaused)
	}

	compute := computeRecalcRemainingRequirements(snapshot, sdeData, includedStatuses)
	requiredByType := compute.requiredByType
	producedByType := compute.producedByType
	typeNames := compute.typeNames
	unfinishedJobs := compute.unfinishedJobs
	skippedJobs := compute.skippedJobs

	// Nothing to recalc → return an empty view rather than 400. The UI
	// shows "no unfinished jobs — nothing to procure" for this case.
	if len(requiredByType) == 0 {
		writeJSON(w, map[string]interface{}{
			"ok":        true,
			"materials": []db.IndustryMaterialDiff{},
			"summary": map[string]interface{}{
				"unfinished_jobs":     unfinishedJobs,
				"skipped_jobs":        skippedJobs,
				"included_statuses":   includedStatuses,
				"assets_scanned":      0,
				"corp_assets_scanned": 0,
			},
		})
		return
	}

	neededTypes := make(map[int32]struct{}, len(requiredByType))
	for t := range requiredByType {
		neededTypes[t] = struct{}{}
	}

	// Asset scan — mirror handleAuthIndustryCoverage. See that handler for
	// the annotated version of the personal/corp gate; keeping the two in
	// sync when either changes is on the caller. See design comment above.
	extraWarnings := make([]string, 0, 4)
	appendWarningOnce := func(msg string) {
		msg = strings.TrimSpace(msg)
		if msg == "" {
			return
		}
		for _, existing := range extraWarnings {
			if existing == msg {
				return
			}
		}
		extraWarnings = append(extraWarnings, msg)
	}

	selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, 0, true, true)
	if err != nil {
		if strings.Contains(err.Error(), "not logged in") {
			writeError(w, 401, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}

	assetsByType := make(map[int32]int64, len(neededTypes))
	assetsScanned := 0
	for _, sess := range selectedSessions {
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			continue
		}
		assets, assetErr := s.esi.GetCharacterAssets(sess.CharacterID, token)
		if assetErr != nil {
			log.Printf("[AUTH] Industry recalc assets error (%s): %v", sess.CharacterName, assetErr)
			appendWarningOnce("assets unavailable for some characters; recalc coverage may be incomplete")
			continue
		}
		assetByItemID := make(map[int64]esi.CharacterAsset, len(assets))
		for _, asset := range assets {
			if asset.ItemID > 0 {
				assetByItemID[asset.ItemID] = asset
			}
		}
		assetsScanned += len(assets)
		for _, asset := range assets {
			if asset.TypeID <= 0 {
				continue
			}
			if _, needed := neededTypes[asset.TypeID]; !needed {
				continue
			}
			if asset.IsBlueprintCopy || asset.Quantity <= -2 {
				continue
			}
			// Personal asset scan doesn't apply a location filter — the
			// recalc is at project level and materials could sit at any
			// station on the way to the build system.
			_ = resolveAssetRootLocationID(asset.LocationID, assetByItemID)
			qty := asset.Quantity
			if qty <= 0 {
				if asset.IsSingleton {
					qty = 1
				} else {
					continue
				}
			}
			assetsByType[asset.TypeID] += qty
		}
	}

	corpAssetsScanned := 0
	if req.IncludeCorpAssets {
		seenCorps := make(map[int32]struct{})
		var corpForbiddenWarnAdded, corpRoleWarnAdded bool
		for _, sess := range selectedSessions {
			token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
			if tokenErr != nil {
				continue
			}
			corpID, corpErr := s.esi.GetCharacterCorporationID(sess.CharacterID)
			if corpErr != nil || corpID <= 0 {
				continue
			}
			if _, done := seenCorps[corpID]; done {
				continue
			}
			roles, rolesErr := s.esi.GetCharacterRoles(sess.CharacterID, token)
			if rolesErr != nil {
				continue
			}
			if roles == nil || !hasStockpileCorpAssetRole(roles.Roles) {
				if !corpRoleWarnAdded {
					appendWarningOnce("corp assets skipped: no authenticated character in this corp holds Director / Accountant / Junior_Accountant / Trader / Auditor")
					corpRoleWarnAdded = true
				}
				continue
			}
			corpAssets, assetsErr := s.esi.GetCorporationAssets(corpID, token)
			if assetsErr != nil {
				msg := strings.ToLower(assetsErr.Error())
				if strings.Contains(msg, "403") || strings.Contains(msg, "scope") {
					if !corpForbiddenWarnAdded {
						appendWarningOnce("corp assets skipped: missing esi-assets.read_corporation_assets.v1 (re-authenticate)")
						corpForbiddenWarnAdded = true
					}
					continue
				}
				log.Printf("[AUTH] Industry recalc corp assets error (corp %d via %s): %v", corpID, sess.CharacterName, assetsErr)
				continue
			}
			seenCorps[corpID] = struct{}{}
			corpAssetsScanned += len(corpAssets)
			for _, asset := range corpAssets {
				if asset.TypeID <= 0 {
					continue
				}
				if _, needed := neededTypes[asset.TypeID]; !needed {
					continue
				}
				if asset.IsBlueprintCopy || asset.Quantity <= -2 {
					continue
				}
				qty := asset.Quantity
				if qty <= 0 {
					if asset.IsSingleton {
						qty = 1
					} else {
						continue
					}
				}
				assetsByType[asset.TypeID] += qty
			}
		}
	}

	diffs := assembleRecalcRemainingDiffs(requiredByType, producedByType, assetsByType, typeNames)

	resp := map[string]interface{}{
		"ok":        true,
		"materials": diffs,
		"summary": map[string]interface{}{
			"unfinished_jobs":     unfinishedJobs,
			"skipped_jobs":        skippedJobs,
			"included_statuses":   includedStatuses,
			"assets_scanned":      assetsScanned,
			"corp_assets_scanned": corpAssetsScanned,
		},
	}
	if len(extraWarnings) > 0 {
		resp["warnings"] = extraWarnings
	}
	writeJSON(w, resp)
}

func (s *Server) handleAuthIndustryCoverage(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.esi == nil || s.sessions == nil || s.sso == nil {
		writeError(w, 503, "character ESI unavailable")
		return
	}

	var req struct {
		Scope                 string                                 `json:"scope"`
		CharacterID           int64                                  `json:"character_id"`
		LocationIDs           []int64                                `json:"location_ids"`
		DefaultBPCRuns        int64                                  `json:"default_bpc_runs"`
		Materials             []engine.IndustryCoverageMaterialNeed  `json:"materials"`
		Blueprints            []engine.IndustryCoverageBlueprintNeed `json:"blueprints"`
		IncludeCorpBlueprints bool                                   `json:"include_corp_blueprints"`
		// IncludeCorpAssets, when true, augments the personal-asset scan
		// with GetCorporationAssets for each corp any authenticated
		// character in-scope holds Director / Accountant / Junior_Accountant
		// / Trader / Auditor role in. Same corp is fetched once even if
		// multiple characters could reach it. Silently degrades to
		// personal-only when the scope is missing or the role check fails
		// — those cases append a warning instead of erroring.
		IncludeCorpAssets bool `json:"include_corp_assets"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, 400, "invalid json")
			return
		}
	}
	if len(req.Materials) == 0 && len(req.Blueprints) == 0 {
		writeError(w, 400, "materials or blueprints are required")
		return
	}
	if len(req.Materials) > 2000 || len(req.Blueprints) > 500 {
		writeError(w, 400, "coverage request is too large")
		return
	}

	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope == "" {
		scope = "single"
	}
	if scope != "single" && scope != "all" {
		writeError(w, 400, "scope must be single or all")
		return
	}
	allScope := scope == "all"
	if allScope && req.CharacterID > 0 {
		writeError(w, 400, "character_id and scope=all cannot be combined")
		return
	}
	defaultBPCRuns := req.DefaultBPCRuns
	if defaultBPCRuns <= 0 {
		defaultBPCRuns = 1
	}
	if defaultBPCRuns > 1000 {
		defaultBPCRuns = 1000
	}

	selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, req.CharacterID, allScope, true)
	if err != nil {
		if strings.Contains(err.Error(), "not logged in") {
			writeError(w, 401, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}

	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData != nil {
		for i := range req.Materials {
			if req.Materials[i].TypeName == "" {
				if t, ok := sdeData.Types[req.Materials[i].TypeID]; ok {
					req.Materials[i].TypeName = strings.TrimSpace(t.Name)
				}
			}
		}
		for i := range req.Blueprints {
			if req.Blueprints[i].BlueprintName == "" {
				if t, ok := sdeData.Types[req.Blueprints[i].BlueprintTypeID]; ok {
					req.Blueprints[i].BlueprintName = strings.TrimSpace(t.Name)
				}
			}
		}
	}

	neededMaterials := make(map[int32]struct{}, len(req.Materials))
	for _, need := range req.Materials {
		if need.TypeID > 0 && need.RequiredQty > 0 {
			neededMaterials[need.TypeID] = struct{}{}
		}
	}
	neededBlueprints := make(map[int32]struct{}, len(req.Blueprints))
	for _, need := range req.Blueprints {
		if need.BlueprintTypeID > 0 {
			neededBlueprints[need.BlueprintTypeID] = struct{}{}
		}
	}
	locationFilter := make(map[int64]struct{}, len(req.LocationIDs))
	for _, locationID := range req.LocationIDs {
		if locationID > 0 {
			locationFilter[locationID] = struct{}{}
		}
	}
	locationAllowed := func(locationID int64) bool {
		if len(locationFilter) == 0 {
			return true
		}
		_, ok := locationFilter[locationID]
		return ok
	}

	assetsByType := make(map[int32]int64, len(neededMaterials))
	blueprintStock := make([]engine.IndustryCoverageBlueprintStock, 0, len(neededBlueprints))
	extraWarnings := make([]string, 0, 4)
	appendWarningOnce := func(msg string) {
		msg = strings.TrimSpace(msg)
		if msg == "" {
			return
		}
		for _, existing := range extraWarnings {
			if existing == msg {
				return
			}
		}
		extraWarnings = append(extraWarnings, msg)
	}

	charactersUsed := 0
	assetsScanned := 0
	blueprintRowsScanned := 0
	blueprintsEndpointCharacters := 0
	assetsFallbackCharacters := 0

	for _, sess := range selectedSessions {
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			log.Printf("[AUTH] Industry coverage token error (%s): %v", sess.CharacterName, tokenErr)
			if !allScope {
				writeError(w, 401, tokenErr.Error())
				return
			}
			continue
		}

		gotAny := false
		assets, assetErr := s.esi.GetCharacterAssets(sess.CharacterID, token)
		assetByItemID := map[int64]esi.CharacterAsset{}
		if assetErr == nil {
			gotAny = true
			assetsScanned += len(assets)
			assetByItemID = make(map[int64]esi.CharacterAsset, len(assets))
			for _, asset := range assets {
				if asset.ItemID > 0 {
					assetByItemID[asset.ItemID] = asset
				}
			}
			for _, asset := range assets {
				if asset.TypeID <= 0 {
					continue
				}
				if _, needed := neededMaterials[asset.TypeID]; !needed {
					continue
				}
				if asset.IsBlueprintCopy || asset.Quantity <= -2 {
					continue
				}
				rootLocationID := resolveAssetRootLocationID(asset.LocationID, assetByItemID)
				if !locationAllowed(rootLocationID) {
					continue
				}
				qty := asset.Quantity
				if qty <= 0 {
					if asset.IsSingleton {
						qty = 1
					} else {
						continue
					}
				}
				assetsByType[asset.TypeID] += qty
			}
		} else {
			log.Printf("[AUTH] Industry coverage assets error (%s): %v", sess.CharacterName, assetErr)
			if len(neededMaterials) > 0 && !allScope {
				writeError(w, 500, "failed to fetch character assets: "+assetErr.Error())
				return
			}
			appendWarningOnce("assets unavailable for some characters; material coverage may be incomplete")
		}

		if len(neededBlueprints) > 0 {
			charBlueprints, bpErr := s.esi.GetCharacterBlueprints(sess.CharacterID, token)
			if bpErr == nil {
				gotAny = true
				blueprintsEndpointCharacters++
				blueprintRowsScanned += len(charBlueprints)
				for _, bp := range charBlueprints {
					if bp.TypeID <= 0 {
						continue
					}
					if _, needed := neededBlueprints[bp.TypeID]; !needed {
						continue
					}
					rootLocationID := resolveAssetRootLocationID(bp.LocationID, assetByItemID)
					if !locationAllowed(rootLocationID) {
						continue
					}
					qty := bp.Quantity
					if qty <= 0 {
						qty = 1
					}
					isBPO := bp.Runs < 0
					availableRuns := int64(0)
					if !isBPO {
						runsPerCopy := bp.Runs
						if runsPerCopy <= 0 {
							runsPerCopy = defaultBPCRuns
						}
						availableRuns = runsPerCopy * qty
					}
					blueprintStock = append(blueprintStock, engine.IndustryCoverageBlueprintStock{
						BlueprintTypeID: bp.TypeID,
						BlueprintName:   industryCoverageTypeName(sdeData, bp.TypeID),
						Quantity:        qty,
						IsBPO:           isBPO,
						AvailableRuns:   availableRuns,
						ME:              bp.MaterialEfficiency,
						TE:              bp.TimeEfficiency,
					})
				}
			} else {
				log.Printf("[AUTH] Industry coverage blueprints error (%s): %v", sess.CharacterName, bpErr)
				if assetErr != nil {
					if !allScope {
						writeError(w, 500, "failed to fetch blueprints/assets: "+bpErr.Error())
						return
					}
					appendWarningOnce("blueprints unavailable for some characters")
					if gotAny {
						charactersUsed++
					}
					continue
				}
				gotAny = true
				assetsFallbackCharacters++
				appendWarningOnce("blueprints endpoint unavailable for some characters; assets fallback used (ME/TE/runs are estimated)")
				for _, asset := range assets {
					if asset.TypeID <= 0 {
						continue
					}
					if _, needed := neededBlueprints[asset.TypeID]; !needed {
						continue
					}
					rootLocationID := resolveAssetRootLocationID(asset.LocationID, assetByItemID)
					if !locationAllowed(rootLocationID) {
						continue
					}
					isBPO := true
					if asset.IsBlueprintCopy || asset.Quantity <= -2 {
						isBPO = false
					}
					qty := asset.Quantity
					if qty <= 0 {
						qty = 1
					}
					availableRuns := int64(0)
					if !isBPO {
						availableRuns = qty * defaultBPCRuns
					}
					blueprintStock = append(blueprintStock, engine.IndustryCoverageBlueprintStock{
						BlueprintTypeID: asset.TypeID,
						BlueprintName:   industryCoverageTypeName(sdeData, asset.TypeID),
						Quantity:        qty,
						IsBPO:           isBPO,
						AvailableRuns:   availableRuns,
					})
				}
			}
		}

		if gotAny {
			charactersUsed++
		}
	}

	if len(selectedSessions) > 0 && charactersUsed == 0 {
		if allScope {
			writeError(w, 500, "failed to fetch assets/blueprints for selected characters")
		} else {
			writeError(w, 500, "failed to fetch assets/blueprints")
		}
		return
	}

	// Corp-hangar assets. Same pattern as corp blueprints below — walk the
	// authenticated sessions, gate by an asset-reading corp role
	// (Director / Accountant / Junior_Accountant / Trader / Auditor), fetch
	// once per unique corp, aggregate into assetsByType alongside personal
	// assets. Silently no-ops when the caller didn't opt in; degrades to a
	// warning (rather than erroring) when the corp scope or role is missing
	// so a single corp misconfiguration doesn't blank out personal coverage.
	corpAssetsScanned := 0
	corpsScannedAssets := 0
	if req.IncludeCorpAssets && len(neededMaterials) > 0 {
		seenCorps := make(map[int32]struct{})
		var corpForbiddenWarnAdded, corpRoleWarnAdded bool
		for _, sess := range selectedSessions {
			token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
			if tokenErr != nil {
				continue
			}
			corpID, corpErr := s.esi.GetCharacterCorporationID(sess.CharacterID)
			if corpErr != nil || corpID <= 0 {
				continue
			}
			if _, done := seenCorps[corpID]; done {
				continue
			}
			roles, rolesErr := s.esi.GetCharacterRoles(sess.CharacterID, token)
			if rolesErr != nil {
				continue
			}
			if roles == nil || !hasStockpileCorpAssetRole(roles.Roles) {
				if !corpRoleWarnAdded {
					appendWarningOnce("corp assets skipped: no authenticated character in this corp holds Director / Accountant / Junior_Accountant / Trader / Auditor")
					corpRoleWarnAdded = true
				}
				continue
			}
			corpAssets, assetsErr := s.esi.GetCorporationAssets(corpID, token)
			if assetsErr != nil {
				msg := strings.ToLower(assetsErr.Error())
				if strings.Contains(msg, "403") || strings.Contains(msg, "scope") {
					if !corpForbiddenWarnAdded {
						appendWarningOnce("corp assets skipped: missing esi-assets.read_corporation_assets.v1 (re-authenticate)")
						corpForbiddenWarnAdded = true
					}
					continue
				}
				log.Printf("[AUTH] Industry coverage corp assets error (corp %d via %s): %v", corpID, sess.CharacterName, assetsErr)
				continue
			}
			seenCorps[corpID] = struct{}{}
			corpsScannedAssets++
			corpAssetsScanned += len(corpAssets)
			for _, asset := range corpAssets {
				if asset.TypeID <= 0 {
					continue
				}
				if _, needed := neededMaterials[asset.TypeID]; !needed {
					continue
				}
				if asset.IsBlueprintCopy || asset.Quantity <= -2 {
					continue
				}
				// Corp assets don't share an item-map with the personal
				// pass — resolveAssetRootLocationID would only find
				// containers we already saw in this character's personal
				// assets. For most stock (station hangar), LocationID is
				// already the station itself, so gating on the raw
				// LocationID works. Location filter is empty in the
				// scanner flow anyway.
				if !locationAllowed(asset.LocationID) {
					continue
				}
				qty := asset.Quantity
				if qty <= 0 {
					if asset.IsSingleton {
						qty = 1
					} else {
						continue
					}
				}
				assetsByType[asset.TypeID] += qty
			}
		}
	}

	corpsScanned := 0
	corpBPRows := 0
	if req.IncludeCorpBlueprints && len(neededBlueprints) > 0 {
		seenCorps := make(map[int32]struct{})
		corpForbiddenWarnAdded := false
		for _, sess := range selectedSessions {
			token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
			if tokenErr != nil {
				continue
			}
			corpID, corpErr := s.esi.GetCharacterCorporationID(sess.CharacterID)
			if corpErr != nil || corpID <= 0 {
				continue
			}
			if _, done := seenCorps[corpID]; done {
				continue
			}
			roles, rolesErr := s.esi.GetCharacterRoles(sess.CharacterID, token)
			if rolesErr != nil {
				continue
			}
			hasDirector := false
			if roles != nil {
				for _, r := range roles.Roles {
					if strings.EqualFold(r, "Director") {
						hasDirector = true
						break
					}
				}
			}
			if !hasDirector {
				continue
			}
			corpBPs, corpErr2 := s.esi.GetCorporationBlueprints(corpID, token)
			if corpErr2 != nil {
				log.Printf("[AUTH] corp blueprints fetch failed (corp %d): %v", corpID, corpErr2)
				msg := strings.ToLower(corpErr2.Error())
				if strings.Contains(msg, "403") && !corpForbiddenWarnAdded {
					appendWarningOnce("corp blueprints skipped: missing scope or insufficient corp role (re-authenticate to grant esi-corporations.read_blueprints.v1)")
					corpForbiddenWarnAdded = true
				}
				continue
			}
			seenCorps[corpID] = struct{}{}
			corpsScanned++
			for _, bp := range corpBPs {
				if bp.TypeID <= 0 {
					continue
				}
				if _, needed := neededBlueprints[bp.TypeID]; !needed {
					continue
				}
				if !locationAllowed(bp.LocationID) {
					continue
				}
				qty := bp.Quantity
				if qty <= 0 {
					qty = 1
				}
				isBPO := bp.Runs < 0
				availableRuns := int64(0)
				if !isBPO {
					runsPerCopy := bp.Runs
					if runsPerCopy <= 0 {
						runsPerCopy = defaultBPCRuns
					}
					availableRuns = runsPerCopy * qty
				}
				blueprintStock = append(blueprintStock, engine.IndustryCoverageBlueprintStock{
					BlueprintTypeID: bp.TypeID,
					BlueprintName:   industryCoverageTypeName(sdeData, bp.TypeID),
					Quantity:        qty,
					IsBPO:           isBPO,
					AvailableRuns:   availableRuns,
					ME:              bp.MaterialEfficiency,
					TE:              bp.TimeEfficiency,
				})
				corpBPRows++
			}
		}
	}

	coverage := engine.ComputeIndustryCoverage(req.Materials, req.Blueprints, assetsByType, blueprintStock)
	for i := range coverage.Materials {
		coverage.Materials[i].UnitVolume = s.packagedVolumeForExecution(coverage.Materials[i].TypeID, 0)
	}
	for _, msg := range extraWarnings {
		coverage.Warnings = append(coverage.Warnings, msg)
	}

	writeJSON(w, map[string]interface{}{
		"ok":       true,
		"coverage": coverage,
		"summary": map[string]interface{}{
			"scope":                          scope,
			"characters":                     len(selectedSessions),
			"characters_used":                charactersUsed,
			"assets_scanned":                 assetsScanned,
			"blueprint_rows_scanned":         blueprintRowsScanned,
			"blueprints_endpoint_characters": blueprintsEndpointCharacters,
			"assets_fallback_characters":     assetsFallbackCharacters,
			"default_bpc_runs":               defaultBPCRuns,
			"location_filter_count":          len(locationFilter),
			"corporations_scanned":           corpsScanned,
			"corp_blueprint_rows":            corpBPRows,
			"corp_assets_scanned":            corpAssetsScanned,
			"corps_scanned_for_assets":       corpsScannedAssets,
			"warnings":                       coverage.Warnings,
		},
	})
}

func industryCoverageTypeName(sdeData *sde.Data, typeID int32) string {
	if sdeData == nil || typeID <= 0 {
		return ""
	}
	if t, ok := sdeData.Types[typeID]; ok {
		return strings.TrimSpace(t.Name)
	}
	return ""
}

func (s *Server) handleAuthSyncIndustryProjectBlueprintPool(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	projectIDStr := strings.TrimSpace(r.PathValue("projectID"))
	projectID, err := strconv.ParseInt(projectIDStr, 10, 64)
	if err != nil || projectID <= 0 {
		writeError(w, 400, "invalid project id")
		return
	}

	var req struct {
		Scope          string  `json:"scope"`
		CharacterID    int64   `json:"character_id"`
		LocationIDs    []int64 `json:"location_ids"`
		DefaultBPCRuns int64   `json:"default_bpc_runs"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, 400, "invalid json")
			return
		}
	}

	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope == "" {
		scope = "single"
	}
	if scope != "single" && scope != "all" {
		writeError(w, 400, "scope must be single or all")
		return
	}
	allScope := scope == "all"
	if allScope && req.CharacterID > 0 {
		writeError(w, 400, "character_id and scope=all cannot be combined")
		return
	}

	defaultBPCRuns := req.DefaultBPCRuns
	if defaultBPCRuns <= 0 {
		defaultBPCRuns = 1
	}
	if defaultBPCRuns > 1000 {
		defaultBPCRuns = 1000
	}

	blueprints, extraWarnings, aggStats, err := s.aggregateOwnedBlueprints(userID, req.CharacterID, allScope, parseCharacterIDsFilter(r), req.LocationIDs, defaultBPCRuns, false)
	if err != nil {
		msg := err.Error()
		switch {
		case strings.Contains(msg, "not logged in"):
			writeError(w, 401, msg)
		case strings.Contains(msg, "industry data not ready"):
			writeError(w, 503, msg)
		case strings.Contains(msg, "character_id and scope=all"):
			writeError(w, 400, msg)
		case strings.Contains(msg, "failed to fetch blueprints"):
			writeError(w, 500, msg)
		default:
			writeError(w, 400, msg)
		}
		return
	}

	// Legacy locals so the rest of the handler (plan apply + response summary)
	// keeps reading the same way.
	charactersUsed := aggStats.CharactersUsed
	blueprintsEndpointCharacters := aggStats.BlueprintsEndpointCharacters
	assetsFallbackCharacters := aggStats.AssetsFallbackCharacters
	blueprintRowsScanned := aggStats.BlueprintRowsScanned
	assetsScanned := aggStats.AssetsScanned
	charactersSelected := aggStats.CharactersSelected
	locationFilterCount := 0
	for _, locationID := range req.LocationIDs {
		if locationID > 0 {
			locationFilterCount++
		}
	}

	planSummary, err := s.db.ApplyIndustryPlanForUser(userID, projectID, db.IndustryPlanPatch{
		ReplaceBlueprintPool: true,
		Blueprints:           blueprints,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || strings.Contains(strings.ToLower(err.Error()), "project not found") {
			writeError(w, 404, "industry project not found")
			return
		}
		writeError(w, 500, "failed to sync industry blueprints")
		return
	}

	combinedWarnings := make([]string, 0, len(planSummary.Warnings)+len(extraWarnings))
	seenWarnings := make(map[string]struct{}, len(planSummary.Warnings)+len(extraWarnings))
	appendWarning := func(msg string) {
		msg = strings.TrimSpace(msg)
		if msg == "" {
			return
		}
		if _, ok := seenWarnings[msg]; ok {
			return
		}
		seenWarnings[msg] = struct{}{}
		combinedWarnings = append(combinedWarnings, msg)
	}
	for _, msg := range planSummary.Warnings {
		appendWarning(msg)
	}
	for _, msg := range extraWarnings {
		appendWarning(msg)
	}

	writeJSON(w, map[string]interface{}{
		"ok": true,
		"summary": map[string]interface{}{
			"project_id":                     projectID,
			"scope":                          scope,
			"characters":                     charactersSelected,
			"characters_used":                charactersUsed,
			"blueprints_endpoint_characters": blueprintsEndpointCharacters,
			"assets_fallback_characters":     assetsFallbackCharacters,
			"blueprint_rows_scanned":         blueprintRowsScanned,
			"assets_scanned":                 assetsScanned,
			"blueprints_detected":            len(blueprints),
			"blueprints_upserted":            planSummary.BlueprintsUpsert,
			"default_bpc_runs":               defaultBPCRuns,
			"location_filter_count":          locationFilterCount,
			"warnings":                       combinedWarnings,
		},
	})
}

func (s *Server) handleAuthUpdateIndustryTaskStatus(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	var req struct {
		TaskID   int64  `json:"task_id"`
		Status   string `json:"status"`
		Priority *int   `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if req.TaskID <= 0 {
		writeError(w, 400, "task_id is required")
		return
	}

	task, err := s.db.UpdateIndustryTaskStatusForUser(userID, req.TaskID, req.Status, req.Priority)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "industry task not found")
			return
		}
		errMsg := strings.ToLower(err.Error())
		if strings.Contains(errMsg, "invalid task status") || strings.Contains(errMsg, "must be positive") {
			writeError(w, 400, err.Error())
			return
		}
		writeError(w, 500, "failed to update industry task status")
		return
	}
	writeJSON(w, map[string]interface{}{
		"ok":   true,
		"task": task,
	})
}

func (s *Server) handleAuthBulkUpdateIndustryTaskStatus(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	var req struct {
		TaskIDs  []int64 `json:"task_ids"`
		Status   string  `json:"status"`
		Priority *int    `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if len(req.TaskIDs) == 0 {
		writeError(w, 400, "task_ids are required")
		return
	}

	tasks, err := s.db.UpdateIndustryTaskStatusesForUser(userID, req.TaskIDs, req.Status, req.Priority)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "one or more industry tasks not found")
			return
		}
		errMsg := strings.ToLower(err.Error())
		if strings.Contains(errMsg, "invalid task status") ||
			strings.Contains(errMsg, "must be positive") ||
			strings.Contains(errMsg, "required") {
			writeError(w, 400, err.Error())
			return
		}
		writeError(w, 500, "failed to bulk update industry task status")
		return
	}
	writeJSON(w, map[string]interface{}{
		"ok":      true,
		"updated": len(tasks),
		"tasks":   tasks,
	})
}

func (s *Server) handleAuthUpdateIndustryTaskPriority(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	var req struct {
		TaskID   int64 `json:"task_id"`
		Priority *int  `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if req.TaskID <= 0 {
		writeError(w, 400, "task_id is required")
		return
	}
	if req.Priority == nil {
		writeError(w, 400, "priority is required")
		return
	}

	tasks, err := s.db.UpdateIndustryTaskPrioritiesForUser(userID, []int64{req.TaskID}, *req.Priority)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "industry task not found")
			return
		}
		errMsg := strings.ToLower(err.Error())
		if strings.Contains(errMsg, "must be positive") || strings.Contains(errMsg, "required") {
			writeError(w, 400, err.Error())
			return
		}
		writeError(w, 500, "failed to update industry task priority")
		return
	}
	var task interface{}
	if len(tasks) > 0 {
		task = tasks[0]
	}
	writeJSON(w, map[string]interface{}{
		"ok":   true,
		"task": task,
	})
}

func (s *Server) handleAuthBulkUpdateIndustryTaskPriority(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	var req struct {
		TaskIDs  []int64 `json:"task_ids"`
		Priority *int    `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if len(req.TaskIDs) == 0 {
		writeError(w, 400, "task_ids are required")
		return
	}
	if req.Priority == nil {
		writeError(w, 400, "priority is required")
		return
	}

	tasks, err := s.db.UpdateIndustryTaskPrioritiesForUser(userID, req.TaskIDs, *req.Priority)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "one or more industry tasks not found")
			return
		}
		errMsg := strings.ToLower(err.Error())
		if strings.Contains(errMsg, "must be positive") || strings.Contains(errMsg, "required") {
			writeError(w, 400, err.Error())
			return
		}
		writeError(w, 500, "failed to bulk update industry task priority")
		return
	}
	writeJSON(w, map[string]interface{}{
		"ok":      true,
		"updated": len(tasks),
		"tasks":   tasks,
	})
}

func (s *Server) handleAuthUpdateIndustryJobStatus(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	var req struct {
		JobID      int64  `json:"job_id"`
		Status     string `json:"status"`
		StartedAt  string `json:"started_at"`
		FinishedAt string `json:"finished_at"`
		Notes      string `json:"notes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if req.JobID <= 0 {
		writeError(w, 400, "job_id is required")
		return
	}

	job, err := s.db.UpdateIndustryJobStatusForUser(userID, req.JobID, req.Status, req.StartedAt, req.FinishedAt, req.Notes)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "industry job not found")
			return
		}
		errMsg := strings.ToLower(err.Error())
		if strings.Contains(errMsg, "invalid job status") ||
			strings.Contains(errMsg, "must be positive") ||
			strings.Contains(errMsg, "rfc3339") {
			writeError(w, 400, err.Error())
			return
		}
		writeError(w, 500, "failed to update industry job status")
		return
	}
	writeJSON(w, map[string]interface{}{
		"ok":  true,
		"job": job,
	})
}

func (s *Server) handleAuthBulkUpdateIndustryJobStatus(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	var req struct {
		JobIDs     []int64 `json:"job_ids"`
		Status     string  `json:"status"`
		StartedAt  string  `json:"started_at"`
		FinishedAt string  `json:"finished_at"`
		Notes      string  `json:"notes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if len(req.JobIDs) == 0 {
		writeError(w, 400, "job_ids are required")
		return
	}

	jobs, err := s.db.UpdateIndustryJobStatusesForUser(
		userID,
		req.JobIDs,
		req.Status,
		req.StartedAt,
		req.FinishedAt,
		req.Notes,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, 404, "one or more industry jobs not found")
			return
		}
		errMsg := strings.ToLower(err.Error())
		if strings.Contains(errMsg, "invalid job status") ||
			strings.Contains(errMsg, "must be positive") ||
			strings.Contains(errMsg, "required") ||
			strings.Contains(errMsg, "rfc3339") {
			writeError(w, 400, err.Error())
			return
		}
		writeError(w, 500, "failed to bulk update industry job status")
		return
	}

	writeJSON(w, map[string]interface{}{
		"ok":      true,
		"updated": len(jobs),
		"jobs":    jobs,
	})
}

// handleAuthIndustryOwnedBlueprints returns the user's owned blueprints
// collapsed to a product-typeID → best (ME, TE) lookup. This is what the
// analyzer's IndustryParams.OwnedBlueprints wants: given a sub-material
// during tree recursion, "what ME/TE does the user's own blueprint for
// this product have?" Without this map the analyzer's sub-node recursion
// cascades the top-level BP's ME/TE to every child, over-estimating the
// build cost of T2 components the user actually has an ME10 BPO for and
// (in the T2 rig / T2 component case that surfaced this) tipping the
// build-vs-buy decision to buy when build would have won.
//
// The Profitable Blueprints scanner already fetches + threads this on
// every scan (buildOwnedBlueprintIndex + baseParams.OwnedBlueprints in
// industry_blueprint_scan.go). The direct Analyze tab previously had no
// equivalent, so the two panels disagreed on sub-component builds even
// after the v1.8.6 pricing-region alignment. This endpoint closes that
// gap: the Analyze tab fetches it once per session and passes it into
// every /api/industry/analyze call.
//
// Aggregates across every character in the user's session (multi-char
// setups). When multiple copies of the same BP exist across characters
// or locations, keeps the copy with the highest ME (tiebreak: highest
// TE) — matches what a builder would actually queue from. Best-effort
// per-character: a character whose ESI blueprints endpoint fails is
// skipped with a warning, not a 500.
func (s *Server) handleAuthIndustryOwnedBlueprints(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.esi == nil || s.sessions == nil || s.sso == nil {
		writeError(w, 503, "character ESI unavailable")
		return
	}

	selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, 0, true, true)
	if err != nil {
		if strings.Contains(err.Error(), "not logged in") {
			writeError(w, 401, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}

	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData == nil || sdeData.Industry == nil {
		writeError(w, 503, "SDE not loaded")
		return
	}

	type ownedBP struct {
		ProductTypeID int32  `json:"product_type_id"`
		ProductName   string `json:"product_name,omitempty"`
		ME            int32  `json:"me"`
		TE            int32  `json:"te"`
		// IsBPO — user owns at least one BPO for this product. Sticks across
		// merges so a BPO + BPCs collapse into "IsBPO=true, AvailableRuns=sum
		// of BPC runs". Feeds the analyzer's copy-step emitter: IsBPO=true
		// + AvailableRuns==0 means "no BPCs available, print copies first".
		IsBPO bool `json:"is_bpo"`
		// AvailableRuns — sum of BPC runs across every copy of this product.
		// BPOs contribute 0 (unlimited runs, but each invention job needs
		// a physical BPC to consume). Zero + IsBPO=true triggers copy step.
		AvailableRuns int32 `json:"available_runs"`
	}

	// Keyed by product typeID so multiple BPs producing the same product
	// (BPO + invented BPCs, same BPO across characters) collapse to the
	// best-researched copy the user could actually queue a job with.
	byProduct := make(map[int32]ownedBP, 512)
	warnings := make([]string, 0, 4)
	appendWarningOnce := func(msg string) {
		msg = strings.TrimSpace(msg)
		if msg == "" {
			return
		}
		for _, existing := range warnings {
			if existing == msg {
				return
			}
		}
		warnings = append(warnings, msg)
	}

	charactersUsed := 0
	blueprintsScanned := 0
	for _, sess := range selectedSessions {
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			log.Printf("[AUTH] OwnedBlueprints token error (%s): %v", sess.CharacterName, tokenErr)
			appendWarningOnce("token unavailable for some characters; owned-blueprint list may be incomplete")
			continue
		}
		bps, bpErr := s.esi.GetCharacterBlueprints(sess.CharacterID, token)
		if bpErr != nil {
			log.Printf("[AUTH] OwnedBlueprints fetch error (%s): %v", sess.CharacterName, bpErr)
			appendWarningOnce("ESI blueprints endpoint unavailable for some characters")
			continue
		}
		charactersUsed++
		blueprintsScanned += len(bps)
		for _, bp := range bps {
			if bp.TypeID <= 0 {
				continue
			}
			// Runs < 0 is a BPO (unlimited); Runs == 0 is a spent BPC;
			// Runs > 0 is a BPC with copies left. All three matter here:
			// BPOs seed IsBPO=true so copy steps can fire; live BPCs
			// contribute to AvailableRuns; spent BPCs are useless and
			// dropped early.
			if bp.Runs == 0 {
				continue
			}
			isBPO := bp.Runs < 0
			runs := int32(0)
			if !isBPO {
				qty := bp.Quantity
				if qty <= 0 {
					qty = 1
				}
				runs = int32(bp.Runs * qty)
			}
			sdeBP, ok := sdeData.Industry.Blueprints[bp.TypeID]
			if !ok || sdeBP == nil {
				continue
			}
			mfg := sdeBP.Activities["manufacturing"]
			if mfg == nil || len(mfg.Products) == 0 {
				// Invention-only BPs (T1 source BPs that don't themselves
				// manufacture the T2 output) don't seed the per-product
				// map — the analyzer's manufacturing recursion is what
				// consumes it.
				continue
			}
			for _, product := range mfg.Products {
				if product.TypeID <= 0 {
					continue
				}
				candidate := ownedBP{
					ProductTypeID: product.TypeID,
					ME:            bp.MaterialEfficiency,
					TE:            bp.TimeEfficiency,
					IsBPO:         isBPO,
					AvailableRuns: runs,
				}
				if existing, has := byProduct[product.TypeID]; has {
					// Merge: sticky IsBPO, sum runs, keep best ME/TE.
					if existing.IsBPO {
						candidate.IsBPO = true
					}
					candidate.AvailableRuns += existing.AvailableRuns
					if existing.ME > candidate.ME ||
						(existing.ME == candidate.ME && existing.TE >= candidate.TE) {
						candidate.ME = existing.ME
						candidate.TE = existing.TE
					}
				}
				byProduct[product.TypeID] = candidate
			}
		}
	}

	// Also scan corp blueprints — the same seeding pass the Scanner does.
	// Characters with a Director role in their corp can read corp BP lists;
	// silent skip for chars without the role or without the scope. Without
	// this, a user whose BPOs live in a corp hangar sees empty owned-BP
	// lists (and no copy-step detection for invention pipelines).
	corpsScanned := 0
	corpBPsScanned := 0
	corpsSeen := make(map[int32]struct{})
	corpForbiddenWarned := false
	corpScopeWarned := false
	for _, sess := range selectedSessions {
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			continue
		}
		corpID, corpErr := s.esi.GetCharacterCorporationID(sess.CharacterID)
		if corpErr != nil || corpID <= 0 {
			continue
		}
		if _, done := corpsSeen[corpID]; done {
			continue
		}
		roles, rolesErr := s.esi.GetCharacterRoles(sess.CharacterID, token)
		if rolesErr != nil {
			log.Printf("[AUTH] corp blueprints: roles lookup failed (%s): %v", sess.CharacterName, rolesErr)
			msg := strings.ToLower(rolesErr.Error())
			if (strings.Contains(msg, "403") || strings.Contains(msg, "scope")) && !corpScopeWarned {
				appendWarningOnce("corp blueprints skipped: missing esi-characters.read_corporation_roles.v1 scope (re-authenticate)")
				corpScopeWarned = true
			}
			continue
		}
		hasDirector := false
		if roles != nil {
			for _, r := range roles.Roles {
				if strings.EqualFold(r, "Director") {
					hasDirector = true
					break
				}
			}
		}
		if !hasDirector {
			continue
		}
		corpBPs, corpBpErr := s.esi.GetCorporationBlueprints(corpID, token)
		if corpBpErr != nil {
			log.Printf("[AUTH] corp blueprints fetch failed (corp %d via %s): %v", corpID, sess.CharacterName, corpBpErr)
			msg := strings.ToLower(corpBpErr.Error())
			if strings.Contains(msg, "403") && !corpForbiddenWarned {
				appendWarningOnce("corp blueprints scope missing or insufficient corp role (re-authenticate to grant esi-corporations.read_blueprints.v1)")
				corpForbiddenWarned = true
			}
			continue
		}
		corpsSeen[corpID] = struct{}{}
		corpsScanned++
		corpBPsScanned += len(corpBPs)
		for _, bp := range corpBPs {
			if bp.TypeID <= 0 || bp.Runs == 0 {
				continue
			}
			isBPO := bp.Runs < 0
			runs := int32(0)
			if !isBPO {
				qty := bp.Quantity
				if qty <= 0 {
					qty = 1
				}
				runs = int32(bp.Runs * qty)
			}
			sdeBP, ok := sdeData.Industry.Blueprints[bp.TypeID]
			if !ok || sdeBP == nil {
				continue
			}
			mfg := sdeBP.Activities["manufacturing"]
			if mfg == nil || len(mfg.Products) == 0 {
				continue
			}
			for _, product := range mfg.Products {
				if product.TypeID <= 0 {
					continue
				}
				candidate := ownedBP{
					ProductTypeID: product.TypeID,
					ME:            bp.MaterialEfficiency,
					TE:            bp.TimeEfficiency,
					IsBPO:         isBPO,
					AvailableRuns: runs,
				}
				if existing, has := byProduct[product.TypeID]; has {
					if existing.IsBPO {
						candidate.IsBPO = true
					}
					candidate.AvailableRuns += existing.AvailableRuns
					if existing.ME > candidate.ME ||
						(existing.ME == candidate.ME && existing.TE >= candidate.TE) {
						candidate.ME = existing.ME
						candidate.TE = existing.TE
					}
				}
				byProduct[product.TypeID] = candidate
			}
		}
	}

	if len(selectedSessions) > 0 && charactersUsed == 0 && corpsScanned == 0 {
		writeError(w, 500, "failed to fetch blueprints for any character or corp")
		return
	}

	rows := make([]ownedBP, 0, len(byProduct))
	bpoCount := 0
	for _, entry := range byProduct {
		if t, ok := sdeData.Types[entry.ProductTypeID]; ok {
			entry.ProductName = strings.TrimSpace(t.Name)
		}
		if entry.IsBPO {
			bpoCount++
		}
		rows = append(rows, entry)
	}
	log.Printf("[OwnedBP] returning %d products (%d BPO), scanned %d personal BPs across %d chars + %d corp BPs across %d corps",
		len(rows), bpoCount, blueprintsScanned, charactersUsed, corpBPsScanned, corpsScanned)
	// Stable order for deterministic diffs / cache keys.
	sort.Slice(rows, func(i, j int) bool { return rows[i].ProductTypeID < rows[j].ProductTypeID })

	writeJSON(w, map[string]interface{}{
		"blueprints":         rows,
		"characters_used":    charactersUsed,
		"blueprints_scanned": blueprintsScanned,
		"warnings":           warnings,
	})
}

func (s *Server) handleAuthIndustryLedger(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireIndustryAuthUser(w, r)
	if !ok {
		return
	}
	if s.db == nil {
		writeError(w, 503, "database unavailable")
		return
	}

	limit := 200
	if v := strings.TrimSpace(r.URL.Query().Get("limit")); v != "" {
		parsed, err := strconv.Atoi(v)
		if err != nil || parsed <= 0 {
			writeError(w, 400, "invalid limit")
			return
		}
		limit = parsed
	}

	projectID := int64(0)
	if v := strings.TrimSpace(r.URL.Query().Get("project_id")); v != "" {
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil || parsed <= 0 {
			writeError(w, 400, "invalid project_id")
			return
		}
		projectID = parsed
	}

	ledger, err := s.db.GetIndustryLedgerForUser(userID, db.IndustryLedgerOptions{
		ProjectID: projectID,
		Status:    strings.TrimSpace(r.URL.Query().Get("status")),
		Limit:     limit,
	})
	if err != nil {
		writeError(w, 500, "failed to get industry ledger")
		return
	}
	writeJSON(w, ledger)
}

func (s *Server) handleAuthRebootStationCache(w http.ResponseWriter, r *http.Request) {
	if s.esi == nil {
		writeError(w, 503, "esi client unavailable")
		return
	}
	cleared := s.esi.ClearOrderCache()
	log.Printf("[API] Station cache reboot requested: cleared %d entries", cleared)
	writeJSON(w, map[string]interface{}{
		"ok":          true,
		"cleared":     cleared,
		"rebooted_at": time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleAuthStationCommand(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	var req struct {
		StationID            int64   `json:"station_id"` // 0 = all stations
		RegionID             int32   `json:"region_id"`
		SystemName           string  `json:"system_name"`
		IgnoredSystemIDs     []int32 `json:"ignored_system_ids"`
		Radius               int     `json:"radius"`
		MinMargin            float64 `json:"min_margin"`
		SalesTaxPercent      float64 `json:"sales_tax_percent"`
		BrokerFee            float64 `json:"broker_fee"`
		CTSProfile           string  `json:"cts_profile"`
		SplitTradeFees       bool    `json:"split_trade_fees"`
		BuyBrokerFeePercent  float64 `json:"buy_broker_fee_percent"`
		SellBrokerFeePercent float64 `json:"sell_broker_fee_percent"`
		BuySalesTaxPercent   float64 `json:"buy_sales_tax_percent"`
		SellSalesTaxPercent  float64 `json:"sell_sales_tax_percent"`
		MinDailyVolume       int64   `json:"min_daily_volume"`
		MinItemProfit        float64 `json:"min_item_profit"`
		MinDailyProfit       float64 `json:"min_daily_profit"`
		MinExpectedPnL       float64 `json:"min_expected_pnl"`
		MinDemandPerDay      float64 `json:"min_demand_per_day"` // legacy alias for min_s2b_per_day
		MinS2BPerDay         float64 `json:"min_s2b_per_day"`
		MinBfSPerDay         float64 `json:"min_bfs_per_day"`
		AvgPricePeriod       int     `json:"avg_price_period"`
		MinPeriodROI         float64 `json:"min_period_roi"`
		BvSRatioMin          float64 `json:"bvs_ratio_min"`
		BvSRatioMax          float64 `json:"bvs_ratio_max"`
		MaxPVI               float64 `json:"max_pvi"`
		MaxSDS               int     `json:"max_sds"`
		LimitBuyToPriceLow   bool    `json:"limit_buy_to_price_low"`
		FlagExtremePrices    bool    `json:"flag_extreme_prices"`
		IncludeStructures    bool    `json:"include_structures"`
		StructureIDs         []int64 `json:"structure_ids"`
		TargetETADays        float64 `json:"target_eta_days"`
		LookbackDays         int     `json:"lookback_days"`
		MaxResults           int     `json:"max_results"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}

	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, true)
	if err != nil {
		if strings.Contains(err.Error(), "not logged in") {
			writeError(w, 401, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}

	s.mu.RLock()
	scanner := s.scanner.Load()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if scanner == nil || sdeData == nil {
		writeError(w, 503, "station scanner not ready")
		return
	}

	stationIDs := make(map[int64]bool)
	regionIDs := make(map[int32]bool)
	allowedSystemsByRegion := make(map[int32]map[int32]bool)
	ignoredSystems := ignoredSystemSet(sdeData.Systems, req.IgnoredSystemIDs)
	historyLabel := ""
	radiusMode := req.Radius > 0 && req.SystemName != ""
	singleStationMode := !radiusMode && req.StationID > 0
	allStationsMode := !radiusMode && !singleStationMode

	if radiusMode {
		systemID, ok := sdeData.SystemByName[strings.ToLower(req.SystemName)]
		if !ok {
			writeError(w, 400, "unknown system")
			return
		}
		systems := sdeData.Universe.SystemsWithinRadius(systemID, req.Radius)
		for ignoredID := range ignoredSystems {
			delete(systems, ignoredID)
		}
		for _, st := range sdeData.Stations {
			if _, inRange := systems[st.SystemID]; inRange {
				stationIDs[st.ID] = true
			}
		}
		for sysID := range systems {
			if sys, ok := sdeData.Systems[sysID]; ok {
				regionIDs[sys.RegionID] = true
				sysSet, exists := allowedSystemsByRegion[sys.RegionID]
				if !exists {
					sysSet = make(map[int32]bool)
					allowedSystemsByRegion[sys.RegionID] = sysSet
				}
				sysSet[sysID] = true
			}
		}
		historyLabel = fmt.Sprintf("%s +%d jumps", req.SystemName, req.Radius)
	} else if singleStationMode {
		if st, ok := sdeData.Stations[req.StationID]; !(ok && ignoredSystems[st.SystemID]) {
			stationIDs[req.StationID] = true
		}
		regionIDs[req.RegionID] = true
		historyLabel = fmt.Sprintf("Station %d", req.StationID)
	} else {
		regionIDs[req.RegionID] = true
		historyLabel = fmt.Sprintf("Region %d (all)", req.RegionID)
	}

	if req.IncludeStructures && len(req.StructureIDs) > 0 && !allStationsMode {
		for _, sid := range req.StructureIDs {
			stationIDs[sid] = true
		}
	}

	accessToken := ""
	if req.IncludeStructures && s.sessions != nil {
		if token, tokenErr := s.sessions.EnsureValidTokenForUser(s.sso, userID); tokenErr == nil {
			accessToken = token
		}
	}

	userCfg := s.loadConfigForUser(userID)
	if !req.SplitTradeFees {
		if req.SalesTaxPercent <= 0 && userCfg != nil && userCfg.SalesTaxPercent > 0 {
			req.SalesTaxPercent = userCfg.SalesTaxPercent
		}
		if req.BrokerFee <= 0 && userCfg != nil && userCfg.BrokerFeePercent > 0 {
			req.BrokerFee = userCfg.BrokerFeePercent
		}
	}

	var scanResults []engine.StationTrade
	for regionID := range regionIDs {
		if err := r.Context().Err(); err != nil {
			writeError(w, 499, "request canceled")
			return
		}
		params := engine.StationTradeParams{
			StationIDs:           stationIDs,
			AllowedSystems:       allowedSystemsByRegion[regionID],
			IgnoredSystems:       ignoredSystems,
			RegionID:             regionID,
			MinMargin:            req.MinMargin,
			SalesTaxPercent:      req.SalesTaxPercent,
			BrokerFee:            req.BrokerFee,
			CTSProfile:           req.CTSProfile,
			SplitTradeFees:       req.SplitTradeFees,
			BuyBrokerFeePercent:  req.BuyBrokerFeePercent,
			SellBrokerFeePercent: req.SellBrokerFeePercent,
			BuySalesTaxPercent:   req.BuySalesTaxPercent,
			SellSalesTaxPercent:  req.SellSalesTaxPercent,
			MinDailyVolume:       req.MinDailyVolume,
			MinItemProfit:        req.MinItemProfit,
			MinDailyProfit:       req.MinDailyProfit,
			MinExpectedPnL:       req.MinExpectedPnL,
			MinDemandPerDay:      req.MinDemandPerDay,
			MinS2BPerDay:         req.MinS2BPerDay,
			MinBfSPerDay:         req.MinBfSPerDay,
			AvgPricePeriod:       req.AvgPricePeriod,
			MinPeriodROI:         req.MinPeriodROI,
			BvSRatioMin:          req.BvSRatioMin,
			BvSRatioMax:          req.BvSRatioMax,
			MaxPVI:               req.MaxPVI,
			MaxSDS:               req.MaxSDS,
			LimitBuyToPriceLow:   req.LimitBuyToPriceLow,
			FlagExtremePrices:    req.FlagExtremePrices,
			AccessToken:          accessToken,
			IncludeStructures:    req.IncludeStructures,
			Ctx:                  r.Context(),
		}
		if allStationsMode {
			params.StationIDs = nil
		}

		results, scanErr := scanner.ScanStationTrades(params, func(string) {})
		if scanErr != nil {
			if errors.Is(scanErr, context.Canceled) || errors.Is(scanErr, context.DeadlineExceeded) {
				writeError(w, 499, "request canceled")
				return
			}
			writeError(w, 500, scanErr.Error())
			return
		}
		scanResults = append(scanResults, results...)
	}

	if !req.IncludeStructures {
		scanResults = filterStationTradesExcludeStructures(scanResults)
	}
	scanResults = filterStationTradesMarketDisabled(scanResults)
	sort.Slice(scanResults, func(i, j int) bool {
		if scanResults[i].CTS != scanResults[j].CTS {
			return scanResults[i].CTS > scanResults[j].CTS
		}
		return scanResults[i].DailyProfit > scanResults[j].DailyProfit
	})
	if req.MaxResults > 0 && len(scanResults) > req.MaxResults {
		scanResults = scanResults[:req.MaxResults]
	}

	var activeOrders []esi.CharacterOrder
	for _, sess := range selectedSessions {
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			log.Printf("[AUTH] StationCommand token error (%s): %v", sess.CharacterName, tokenErr)
			if !allScope {
				writeError(w, 401, tokenErr.Error())
				return
			}
			continue
		}
		charOrders, fetchErr := s.esi.GetCharacterOrders(sess.CharacterID, token)
		if fetchErr != nil {
			log.Printf("[AUTH] StationCommand orders error (%s): %v", sess.CharacterName, fetchErr)
			if !allScope {
				writeError(w, 500, "failed to fetch orders: "+fetchErr.Error())
				return
			}
			continue
		}
		activeOrders = append(activeOrders, charOrders...)
	}

	if len(activeOrders) > 0 {
		locationIDs := make(map[int64]bool, len(activeOrders))
		for _, o := range activeOrders {
			locationIDs[o.LocationID] = true
		}
		s.esi.PrefetchStationNames(locationIDs)
		for i := range activeOrders {
			if t, ok := sdeData.Types[activeOrders[i].TypeID]; ok {
				activeOrders[i].TypeName = t.Name
			}
			activeOrders[i].LocationName = s.esi.StationName(activeOrders[i].LocationID)
		}
	}

	type regionType struct {
		regionID int32
		typeID   int32
	}
	pairs := make(map[regionType]bool)
	for _, o := range activeOrders {
		pairs[regionType{regionID: o.RegionID, typeID: o.TypeID}] = true
	}

	type fetchResult struct {
		orders []esi.MarketOrder
		err    error
	}
	bookByPair := make(map[regionType]fetchResult)
	var booksMu sync.Mutex
	var booksWG sync.WaitGroup
	booksSem := make(chan struct{}, 10)

	for pair := range pairs {
		booksWG.Add(1)
		go func(rt regionType) {
			defer booksWG.Done()
			booksSem <- struct{}{}
			ro, fetchErr := s.esi.FetchRegionOrdersByTypeContext(r.Context(), rt.regionID, rt.typeID)
			<-booksSem
			booksMu.Lock()
			bookByPair[rt] = fetchResult{orders: ro, err: fetchErr}
			booksMu.Unlock()
		}(pair)
	}
	booksWG.Wait()

	var allRegional []esi.MarketOrder
	for _, fr := range bookByPair {
		if fr.err == nil {
			allRegional = append(allRegional, fr.orders...)
		}
	}

	salesTax := req.SalesTaxPercent
	if salesTax <= 0 {
		if userCfg != nil && userCfg.SalesTaxPercent > 0 {
			salesTax = userCfg.SalesTaxPercent
		} else {
			salesTax = baseSalesTaxPercent
		}
	}
	brokerFee := req.BrokerFee
	if brokerFee <= 0 {
		if userCfg != nil && userCfg.BrokerFeePercent > 0 {
			brokerFee = userCfg.BrokerFeePercent
		} else {
			brokerFee = 1.0
		}
	}
	targetETADays := req.TargetETADays
	if targetETADays <= 0 {
		targetETADays = 3.0
	}
	orderDesk := engine.ComputeOrderDesk(activeOrders, allRegional, nil, nil, engine.OrderDeskOptions{
		SalesTaxPercent:  salesTax,
		BrokerFeePercent: brokerFee,
		TargetETADays:    targetETADays,
		WarnExpiryDays:   2,
	})

	lookbackDays := req.LookbackDays
	if lookbackDays <= 0 {
		lookbackDays = 180
	}
	if lookbackDays > 365 {
		lookbackDays = 365
	}

	var txns []esi.WalletTransaction
	for _, sess := range selectedSessions {
		if !allScope {
			if cached, ok := s.getWalletTxnCache(sess.CharacterID); ok {
				s.enrichWalletTransactionTypeNames(cached)
				txns = append(txns, cached...)
				continue
			}
		}
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			log.Printf("[AUTH] StationCommand tx token error (%s): %v", sess.CharacterName, tokenErr)
			if !allScope {
				writeError(w, 401, tokenErr.Error())
				return
			}
			continue
		}
		freshTxns, fetchErr := s.esi.GetWalletTransactions(sess.CharacterID, token)
		if fetchErr != nil {
			log.Printf("[AUTH] StationCommand tx fetch error (%s): %v", sess.CharacterName, fetchErr)
			if !allScope {
				writeError(w, 500, "failed to fetch wallet transactions: "+fetchErr.Error())
				return
			}
			continue
		}
		s.enrichWalletTransactionTypeNames(freshTxns)
		if s.db != nil {
			if _, archiveErr := s.db.UpsertWalletTransactionsForUser(userID, sess.CharacterID, freshTxns); archiveErr != nil {
				log.Printf("[AUTH] StationCommand transaction archive error (%s): %v", sess.CharacterName, archiveErr)
			}
		}
		if !allScope {
			s.setWalletTxnCache(sess.CharacterID, freshTxns)
		}
		txns = append(txns, freshTxns...)
	}
	if s.db != nil {
		if archivedTxns, archiveErr := s.db.ListArchivedWalletTransactions(userID, characterIDsForSessions(selectedSessions), time.Time{}, 100000); archiveErr == nil && len(archivedTxns) > len(txns) {
			s.enrichWalletTransactionTypeNames(archivedTxns)
			txns = archivedTxns
		} else if archiveErr != nil {
			log.Printf("[AUTH] StationCommand transaction archive read error: %v", archiveErr)
		}
	}

	openPositions := make([]engine.OpenPosition, 0)
	if pnl := engine.ComputePortfolioPnL(txns, lookbackDays); pnl != nil && len(pnl.OpenPositions) > 0 {
		openPositions = pnl.OpenPositions
	}
	// Broker fee threaded so per-order suggestions can compute fee-aware
	// relist economics — matches the AnalyzeUndercutsWithRelistFee model
	// used by the character-popup Order Desk.
	brokerFeeForCommand := req.BrokerFee
	if req.SplitTradeFees {
		brokerFeeForCommand = req.SellBrokerFeePercent
		if brokerFeeForCommand <= 0 {
			brokerFeeForCommand = req.BuyBrokerFeePercent
		}
	}
	command := engine.BuildStationCommand(scanResults, activeOrders, openPositions, brokerFeeForCommand)

	var openQtyTotal int64
	for _, pos := range openPositions {
		openQtyTotal += pos.Quantity
	}

	response := struct {
		GeneratedAt string                      `json:"generated_at"`
		Scope       string                      `json:"scope"`
		ScanScope   string                      `json:"scan_scope"`
		RegionCount int                         `json:"region_count"`
		ResultCount int                         `json:"result_count"`
		CacheMeta   stationCacheMeta            `json:"cache_meta"`
		Command     engine.StationCommandResult `json:"command"`
		OrderDesk   engine.OrderDeskResponse    `json:"order_desk"`
		Inventory   struct {
			OpenPositions int   `json:"open_positions"`
			OpenQuantity  int64 `json:"open_quantity"`
			Transactions  int   `json:"transactions"`
		} `json:"inventory"`
	}{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Scope: func() string {
			if allScope {
				return "all"
			}
			return "single"
		}(),
		ScanScope:   historyLabel,
		RegionCount: len(regionIDs),
		ResultCount: len(scanResults),
		CacheMeta:   s.stationCacheMetaForRegions(regionIDs),
		Command:     command,
		OrderDesk:   orderDesk,
	}
	response.Inventory.OpenPositions = len(openPositions)
	response.Inventory.OpenQuantity = openQtyTotal
	response.Inventory.Transactions = len(txns)

	writeJSON(w, response)
}

func containsAnyLower(haystack string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}

func stationAIIsDiagnosticAssistantMessage(content string) bool {
	lower := strings.ToLower(strings.TrimSpace(content))
	if lower == "" {
		return false
	}
	if containsAnyLower(lower, []string{
		"need_full_context",
		"constraint_violation",
		"rows_seen_count",
		"preflight",
		`"status":"need_full_context"`,
		`"status": "need_full_context"`,
		`"status":"constraint_violation"`,
		`"status": "constraint_violation"`,
	}) {
		return true
	}
	// Drop assistant JSON diagnostics to reduce prompt state contamination.
	if strings.HasPrefix(lower, "{") && strings.HasSuffix(lower, "}") &&
		containsAnyLower(lower, []string{`"status"`, `"rows_count"`, `"runtime_available"`}) {
		return true
	}
	return false
}

func normalizeStationAIHistory(history []stationAIHistoryMessage) []stationAIHistoryMessage {
	if len(history) == 0 {
		return nil
	}
	out := make([]stationAIHistoryMessage, 0, len(history))
	for _, msg := range history {
		role := strings.TrimSpace(strings.ToLower(msg.Role))
		if role != "user" && role != "assistant" {
			continue
		}
		content := strings.TrimSpace(msg.Content)
		if content == "" {
			continue
		}
		if role == "assistant" && stationAIIsDiagnosticAssistantMessage(content) {
			continue
		}
		runes := []rune(content)
		if len(runes) > 1800 {
			content = string(runes[:1800]) + "..."
		}
		out = append(out, stationAIHistoryMessage{
			Role:    role,
			Content: content,
		})
	}
	if len(out) > stationAIHistoryMaxMessages {
		out = out[len(out)-stationAIHistoryMaxMessages:]
	}
	return out
}

func normalizeStationAIChatRequest(req *stationAIChatRequestPayload) (bool, bool, []string, string) {
	req.Provider = strings.TrimSpace(strings.ToLower(req.Provider))
	if req.Provider == "" {
		req.Provider = "openrouter"
	}
	spec, specOK := stationAIProviderSpecByID(req.Provider)
	if !specOK {
		return false, false, nil, "unsupported ai provider"
	}
	req.BaseURL = strings.TrimSpace(req.BaseURL)
	req.APIKey = strings.TrimSpace(req.APIKey)
	// Local providers (Ollama, LM Studio, ...) usually accept any key, or none at all.
	if spec.RequiresAPIKey && req.APIKey == "" {
		return false, false, nil, "api_key is required"
	}
	req.Model = strings.TrimSpace(req.Model)
	if req.Model == "" {
		return false, false, nil, "model is required"
	}
	req.PlannerModel = strings.TrimSpace(req.PlannerModel)
	req.UserMessage = strings.TrimSpace(req.UserMessage)
	if req.UserMessage == "" {
		return false, false, nil, "user_message is required"
	}

	req.Locale = strings.TrimSpace(strings.ToLower(req.Locale))
	if req.Locale != "ru" && req.Locale != "en" {
		req.Locale = "en"
	}
	req.AssistantName = strings.TrimSpace(req.AssistantName)
	if req.AssistantName == "" {
		req.AssistantName = "Ivy AI"
	}

	enableWiki := true
	if req.EnableWiki != nil {
		enableWiki = *req.EnableWiki
	}
	enableWeb := false
	if req.EnableWeb != nil {
		enableWeb = *req.EnableWeb
	}
	req.WikiRepo = sanitizeWikiRepo(req.WikiRepo)
	req.History = normalizeStationAIHistory(req.History)

	warnings := make([]string, 0, 8)
	if req.Temperature < 0 || req.Temperature > 2 {
		req.Temperature = 0.2
		warnings = append(warnings, "temperature clamped to 0.2")
	}
	if req.MaxTokens <= 0 {
		req.MaxTokens = 900
	}
	if req.MaxTokens > stationAIMaxTokensLimit {
		req.MaxTokens = stationAIMaxTokensLimit
		warnings = append(warnings, "max_tokens clamped to 1000000")
	}
	if len(req.Context.Rows) > 100 {
		req.Context.Rows = req.Context.Rows[:100]
		warnings = append(warnings, "rows context was truncated to 100")
	}

	req.Context.ScanSnapshot.ScopeMode = strings.TrimSpace(strings.ToLower(req.Context.ScanSnapshot.ScopeMode))
	switch req.Context.ScanSnapshot.ScopeMode {
	case "", "radius", "single_station", "region_all":
		// allowed
	default:
		req.Context.ScanSnapshot.ScopeMode = ""
		warnings = append(warnings, "scan_snapshot.scope_mode reset to empty")
	}

	req.Context.ScanSnapshot.CTSProfile = strings.TrimSpace(strings.ToLower(req.Context.ScanSnapshot.CTSProfile))
	switch req.Context.ScanSnapshot.CTSProfile {
	case "", "balanced", "aggressive", "defensive":
		// allowed
	default:
		req.Context.ScanSnapshot.CTSProfile = "balanced"
		warnings = append(warnings, "scan_snapshot.cts_profile reset to balanced")
	}

	if req.Context.ScanSnapshot.StructureCount < 0 {
		req.Context.ScanSnapshot.StructureCount = 0
	}
	if len(req.Context.ScanSnapshot.StructureIDs) > 300 {
		req.Context.ScanSnapshot.StructureIDs = req.Context.ScanSnapshot.StructureIDs[:300]
		warnings = append(warnings, "scan_snapshot.structure_ids was truncated to 300")
	}
	// Runtime account context is backend-owned and must not be accepted from client JSON.
	req.Context.Runtime = nil
	return enableWiki, enableWeb, warnings, ""
}

func detectStationAIIntent(userMessage string, history []stationAIHistoryMessage) stationAIIntentKind {
	msg := strings.TrimSpace(strings.ToLower(userMessage))
	if msg == "" {
		return stationAIIntentGeneral
	}

	debugTerms := []string{
		"error", "bug", "trace", "stack", "undefined", "null", "crash", "failed", "panic",
		"ошибка", "баг", "сломал", "сломалось", "не работает", "краш", "исключение", "лог",
	}
	if containsAnyLower(msg, debugTerms) {
		return stationAIIntentDebug
	}

	strongTradingTerms := []string{
		"scan_snapshot", "decision matrix", "execute now", "monitor bucket", "capital allocation",
		"parameter patch", "stress test", "risk_score", "rows", "runtime", "summary",
		"min_daily_volume", "min_item_profit", "min_margin", "bvs_ratio", "max_pvi", "max_sds",
		"матриц", "капитал", "стресс", "параметр патч", "риск_скор", "скан_снапшот",
	}
	if containsAnyLower(msg, strongTradingTerms) {
		return stationAIIntentTrading
	}

	productTerms := []string{
		"wiki", "documentation", "docs", "roadmap", "project", "feature", "api",
		"док", "документац", "проект", "роадмап", "фича", "как работает",
	}
	if containsAnyLower(msg, productTerms) {
		return stationAIIntentProduct
	}

	webTerms := []string{
		"google", "search web", "internet", "latest", "today", "news", "reddit", "forum",
		"гугл", "погугл", "интернет", "сегодня", "новости", "свеж", "внешн",
	}
	if containsAnyLower(msg, webTerms) {
		return stationAIIntentResearch
	}

	tradingTerms := []string{
		"trade", "trading", "scan", "station", "profit", "margin", "risk", "filters",
		"actionable", "reprice", "order", "orders", "liquidity", "volume", "eta", "cts",
		"сделк", "трейд", "скан", "станц", "прибыл", "марж", "риск", "фильтр", "ордер",
		"ликвид", "объем", "объём", "действ", "спред",
	}
	if containsAnyLower(msg, tradingTerms) {
		return stationAIIntentTrading
	}

	greetingTerms := []string{
		"hi", "hello", "hey", "yo", "sup", "thanks", "thank you",
		"привет", "здравствуй", "добрый день", "добрый вечер", "ку", "спасибо",
	}
	if utf8.RuneCountInString(msg) <= 40 && containsAnyLower(msg, greetingTerms) {
		return stationAIIntentSmallTalk
	}

	followupTerms := []string{
		"почему", "объясни", "что дальше", "дальше", "why", "explain", "next",
	}
	if containsAnyLower(msg, followupTerms) {
		for i := len(history) - 1; i >= 0 && i >= len(history)-4; i-- {
			if history[i].Role != "assistant" {
				continue
			}
			prev := strings.ToLower(history[i].Content)
			if containsAnyLower(prev, []string{"recommendation", "рекомендац", "risk", "риск", "filter", "фильтр", "trade", "трейд"}) {
				return stationAIIntentTrading
			}
		}
	}

	return stationAIIntentGeneral
}

func stationAIDefaultPlannerPlan(intent stationAIIntentKind) stationAIPlannerPlan {
	plan := stationAIPlannerPlan{
		Intent:       intent,
		ContextLevel: "summary",
		ResponseMode: "qa",
		NeedWiki:     false,
		NeedWeb:      false,
		Agents:       []string{"intent_router"},
	}
	switch intent {
	case stationAIIntentSmallTalk:
		plan.ContextLevel = "none"
		plan.ResponseMode = "short"
	case stationAIIntentTrading:
		plan.ContextLevel = "full"
		plan.ResponseMode = "structured"
		plan.Agents = []string{"scan_analyzer", "risk_checker"}
	case stationAIIntentProduct:
		plan.ContextLevel = "summary"
		plan.ResponseMode = "qa"
		plan.NeedWiki = true
		plan.Agents = []string{"wiki_retriever"}
	case stationAIIntentDebug:
		plan.ContextLevel = "summary"
		plan.ResponseMode = "diagnostic"
		plan.NeedWiki = true
		plan.Agents = []string{"debug_helper", "wiki_retriever"}
	case stationAIIntentResearch:
		plan.ContextLevel = "summary"
		plan.ResponseMode = "qa"
		plan.NeedWeb = true
		plan.Agents = []string{"web_retriever"}
	default:
		plan.ContextLevel = "summary"
		plan.ResponseMode = "qa"
	}
	return plan
}

func stationAINormalizePlannerPlan(plan stationAIPlannerPlan, fallback stationAIPlannerPlan) stationAIPlannerPlan {
	out := fallback
	switch plan.Intent {
	case stationAIIntentSmallTalk, stationAIIntentTrading, stationAIIntentProduct, stationAIIntentDebug, stationAIIntentResearch, stationAIIntentGeneral:
		out.Intent = plan.Intent
	}
	switch strings.TrimSpace(strings.ToLower(plan.ContextLevel)) {
	case "none", "summary", "full":
		out.ContextLevel = strings.TrimSpace(strings.ToLower(plan.ContextLevel))
	}
	switch strings.TrimSpace(strings.ToLower(plan.ResponseMode)) {
	case "short", "structured", "diagnostic", "qa":
		out.ResponseMode = strings.TrimSpace(strings.ToLower(plan.ResponseMode))
	}
	out.NeedWiki = plan.NeedWiki
	out.NeedWeb = plan.NeedWeb
	out.AskClarification = plan.AskClarification
	out.Clarification = strings.TrimSpace(plan.Clarification)
	if len([]rune(out.Clarification)) > 280 {
		out.Clarification = string([]rune(out.Clarification)[:280]) + "..."
	}
	if len(plan.Agents) > 0 {
		agents := make([]string, 0, len(plan.Agents))
		seen := map[string]struct{}{}
		allowed := map[string]struct{}{
			"intent_router":  {},
			"scan_analyzer":  {},
			"risk_checker":   {},
			"wiki_retriever": {},
			"web_retriever":  {},
			"debug_helper":   {},
		}
		for _, a := range plan.Agents {
			agent := strings.TrimSpace(strings.ToLower(a))
			if agent == "" {
				continue
			}
			if _, ok := allowed[agent]; !ok {
				continue
			}
			if _, ok := seen[agent]; ok {
				continue
			}
			seen[agent] = struct{}{}
			agents = append(agents, agent)
			if len(agents) >= 6 {
				break
			}
		}
		if len(agents) > 0 {
			out.Agents = agents
		}
	}
	// Guardrails for smalltalk: no heavy retrieval by default.
	if out.Intent == stationAIIntentSmallTalk {
		out.ContextLevel = "none"
		out.NeedWiki = false
		out.NeedWeb = false
		out.ResponseMode = "short"
	}
	// Trading analysis needs row-level context by default; summary-only responses
	// produce generic answers and miss actionable opportunities.
	if out.Intent == stationAIIntentTrading {
		out.ContextLevel = "full"
		if len(out.Agents) == 0 {
			out.Agents = []string{"scan_analyzer", "risk_checker"}
		}
	}
	return out
}

func aiExtractJSONObject(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start < 0 || end <= start {
		return ""
	}
	return raw[start : end+1]
}

func stationAIPlannerContextSnippet(ctx stationAIContextPayload) string {
	var b strings.Builder
	fmt.Fprintf(&b, "system=%s; station_scope=%s; rows=%d; actionable=%d; avg_margin=%.2f; avg_daily_profit=%.2f\n",
		ctx.SystemName,
		ctx.StationScope,
		ctx.Summary.VisibleRows,
		ctx.Summary.ActionableRows,
		ctx.Summary.AverageMargin,
		ctx.Summary.AverageProfit,
	)
	if ctx.ScanSnapshot.ScopeMode != "" {
		fmt.Fprintf(
			&b,
			"scan_snapshot: scope=%s; split_fees=%t; cts=%s; min_margin=%.2f; min_daily_volume=%d; min_item_profit=%.2f; min_s2b=%.2f; min_bfs=%.2f; avg_price_period=%d; min_period_roi=%.2f; bvs_ratio=[%.2f..%.2f]; max_pvi=%.2f; max_sds=%.2f; limit_buy_to_low=%t; flag_extreme=%t; include_structures=%t (applied=%t count=%d)\n",
			ctx.ScanSnapshot.ScopeMode,
			ctx.ScanSnapshot.SplitTradeFees,
			ctx.ScanSnapshot.CTSProfile,
			ctx.ScanSnapshot.MinMargin,
			ctx.ScanSnapshot.MinDailyVolume,
			ctx.ScanSnapshot.MinItemProfit,
			ctx.ScanSnapshot.MinS2BPerDay,
			ctx.ScanSnapshot.MinBfSPerDay,
			ctx.ScanSnapshot.AvgPricePeriod,
			ctx.ScanSnapshot.MinPeriodROI,
			ctx.ScanSnapshot.BVSRatioMin,
			ctx.ScanSnapshot.BVSRatioMax,
			ctx.ScanSnapshot.MaxPVI,
			ctx.ScanSnapshot.MaxSDS,
			ctx.ScanSnapshot.LimitBuyToPriceLow,
			ctx.ScanSnapshot.FlagExtremePrices,
			ctx.ScanSnapshot.IncludeStructures,
			ctx.ScanSnapshot.StructuresApplied,
			ctx.ScanSnapshot.StructureCount,
		)
	}
	limit := len(ctx.Rows)
	if limit > 8 {
		limit = 8
	}
	for i := 0; i < limit; i++ {
		row := ctx.Rows[i]
		fmt.Fprintf(&b, "- %s | action=%s | margin=%.2f | daily_profit=%.2f | risk=%t\n",
			row.TypeName, row.Action, row.Margin, row.DailyProfit, row.HighRisk)
	}
	return b.String()
}

func stationAIPlannerSystemPrompt(locale string) string {
	if locale == "ru" {
		return "Ты planner-агент для EVE Flipper. Твоя задача: определить намерение пользователя и выбрать минимально нужный контекст/агентов для следующего LLM шага. Верни ТОЛЬКО JSON без markdown. Поля JSON: intent, context_level, response_mode, need_wiki, need_web, ask_clarification, clarification, agents. intent one of: smalltalk|trading_analysis|product_help|debug_support|web_research|general. context_level one of: none|summary|full. response_mode one of: short|structured|diagnostic|qa."
	}
	return "You are the planner agent for EVE Flipper. Determine user intent and choose minimal required context/agents for the next LLM step. Return JSON ONLY, no markdown. JSON fields: intent, context_level, response_mode, need_wiki, need_web, ask_clarification, clarification, agents. intent one of: smalltalk|trading_analysis|product_help|debug_support|web_research|general. context_level one of: none|summary|full. response_mode one of: short|structured|diagnostic|qa."
}

func stationAIPlannerUserPrompt(locale, userMessage string, history []stationAIHistoryMessage, ctx stationAIContextPayload, fallback stationAIPlannerPlan) string {
	var hb strings.Builder
	if len(history) > 0 {
		start := 0
		if len(history) > 6 {
			start = len(history) - 6
		}
		for i := start; i < len(history); i++ {
			msg := history[i]
			fmt.Fprintf(&hb, "[%s] %s\n", msg.Role, aiTrimForPrompt(msg.Content, 220))
		}
	}
	if locale == "ru" {
		return fmt.Sprintf(
			"Сообщение пользователя:\n%s\n\n"+
				"Краткая история:\n%s\n"+
				"Сводка контекста таба:\n%s\n"+
				"Fallback intent: %s\n"+
				"Верни только JSON.",
			userMessage,
			hb.String(),
			stationAIPlannerContextSnippet(ctx),
			fallback.Intent,
		)
	}
	return fmt.Sprintf(
		"User message:\n%s\n\n"+
			"Recent history:\n%s\n"+
			"Tab context summary:\n%s\n"+
			"Fallback intent: %s\n"+
			"Return JSON only.",
		userMessage,
		hb.String(),
		stationAIPlannerContextSnippet(ctx),
		fallback.Intent,
	)
}

func stationAIContextForPlan(ctx stationAIContextPayload, plan stationAIPlannerPlan) stationAIContextPayload {
	out := stationAIContextForIntent(ctx, plan.Intent)
	switch plan.ContextLevel {
	case "none":
		out.Rows = nil
		out.Summary = stationAIContextSummary{}
	case "summary":
		out.Rows = nil
	case "full":
		if len(out.Rows) > 100 {
			out.Rows = out.Rows[:100]
		}
	default:
		// keep intent-based default
	}
	return out
}

func stationAIPreflight(locale string, plan stationAIPlannerPlan, ctx stationAIContextPayload, runtimeRequested bool) stationAIPreflightResult {
	result := stationAIPreflightResult{Status: "pass"}
	requireRows := plan.ContextLevel == "full" || plan.Intent == stationAIIntentTrading
	if requireRows && len(ctx.Rows) == 0 {
		result.Status = "fail"
		result.Missing = append(result.Missing, "rows")
	}
	if plan.Intent == stationAIIntentTrading && ctx.Summary.VisibleRows == 0 && len(ctx.Rows) == 0 {
		result.Status = "fail"
		result.Missing = append(result.Missing, "summary.visible_rows")
	}
	if runtimeRequested && (ctx.Runtime == nil || !ctx.Runtime.Available) {
		result.Caveats = append(result.Caveats, stationAIRuntimeLocaleText(
			locale,
			"account runtime context unavailable; response quality may be lower",
			"runtime-контекст аккаунта недоступен; качество ответа может быть ниже",
		))
	}
	if result.Status == "pass" && len(result.Caveats) > 0 {
		result.Status = "partial"
	}
	return result
}

func stationAIPreflightCaveatBlock(locale string, preflight stationAIPreflightResult) string {
	if len(preflight.Caveats) == 0 {
		return ""
	}
	if locale == "ru" {
		return "Ограничения контекста: " + strings.Join(preflight.Caveats, "; ")
	}
	return "Context caveats: " + strings.Join(preflight.Caveats, "; ")
}

func stationAIPreflightFailAnswer(locale string, missing []string) string {
	list := strings.Join(missing, ", ")
	if list == "" {
		list = "context"
	}
	if locale == "ru" {
		return "Не могу выполнить этот анализ: не хватает обязательных данных контекста (" + list + "). Перезапусти скан и повтори запрос."
	}
	return "I cannot run this analysis because required context fields are missing (" + list + "). Re-run scan and try again."
}

func stationAIValidateAnswer(answer string, intent stationAIIntentKind) (bool, string) {
	trimmed := strings.TrimSpace(answer)
	if trimmed == "" {
		return false, "empty ai answer"
	}
	lower := strings.ToLower(trimmed)
	if containsAnyLower(lower, []string{
		"need_full_context",
		"constraint_violation",
		"rows_seen_count",
		`"status":"need_full_context"`,
		`"status": "need_full_context"`,
		`"status":"constraint_violation"`,
		`"status": "constraint_violation"`,
		"preflight",
	}) {
		return false, "diagnostic markers leaked into answer"
	}
	if intent == stationAIIntentTrading {
		if utf8.RuneCountInString(trimmed) < 60 {
			return false, "trading answer too short"
		}
		hasDigit := false
		for _, r := range trimmed {
			if unicode.IsDigit(r) {
				hasDigit = true
				break
			}
		}
		if !hasDigit {
			return false, "trading answer has no numeric evidence"
		}
	}
	return true, ""
}

func stationAIRetryCorrectionPrompt(locale, issue string) string {
	issue = strings.TrimSpace(issue)
	if issue == "" {
		issue = "invalid answer format"
	}
	if locale == "ru" {
		return fmt.Sprintf(
			"Предыдущий ответ отклонен серверной валидацией: %s. "+
				"Дай прямой аналитический ответ по текущему контексту. "+
				"Не выполняй self-check/preflight и не выводи диагностические маркеры.",
			issue,
		)
	}
	return fmt.Sprintf(
		"Your previous response was rejected by server validation: %s. "+
			"Provide a direct analytical answer using current context only. "+
			"Do not run self-check/preflight and do not output diagnostic markers.",
		issue,
	)
}

func stationAIUsageTokenInts(usage map[string]interface{}) (int, int, int) {
	if usage == nil {
		return 0, 0, 0
	}
	readInt := func(key string) int {
		raw, ok := usage[key]
		if !ok {
			return 0
		}
		switch v := raw.(type) {
		case int:
			return v
		case int32:
			return int(v)
		case int64:
			return int(v)
		case float32:
			return int(v)
		case float64:
			return int(v)
		default:
			return 0
		}
	}
	return readInt("prompt_tokens"), readInt("completion_tokens"), readInt("total_tokens")
}

func stationAIPlannerEnabled(req stationAIChatRequestPayload) bool {
	if req.EnablePlanner != nil {
		return *req.EnablePlanner
	}
	return true
}

func stationAIResolvePlannerModel(req stationAIChatRequestPayload) string {
	model := strings.TrimSpace(req.PlannerModel)
	if model != "" {
		return model
	}
	if strings.TrimSpace(defaultStationAIPlannerModel) != "" {
		return strings.TrimSpace(defaultStationAIPlannerModel)
	}
	return strings.TrimSpace(req.Model)
}

func stationAIPipelineMeta(req stationAIChatRequestPayload, plan stationAIPlannerPlan, plannerEnabled bool) map[string]interface{} {
	return map[string]interface{}{
		"planner_enabled": plannerEnabled,
		"planner_model":   stationAIResolvePlannerModel(req),
		"response_mode":   plan.ResponseMode,
		"context_level":   plan.ContextLevel,
		"agents":          plan.Agents,
	}
}

func (s *Server) stationAIResolvePlan(
	ctx context.Context,
	req stationAIChatRequestPayload,
	target stationAIProviderTarget,
) (stationAIPlannerPlan, bool, []string) {
	intent := detectStationAIIntent(req.UserMessage, req.History)
	plan := stationAIDefaultPlannerPlan(intent)
	if stationAINeedsWikiContext(intent, req.UserMessage) {
		plan.NeedWiki = true
	}
	if stationAINeedsWebResearch(intent, req.UserMessage) {
		plan.NeedWeb = true
	}
	plannerEnabled := stationAIPlannerEnabled(req)
	if !plannerEnabled {
		return plan, false, nil
	}
	planned, warnings := s.stationAIPlannerPass(ctx, req, target, plan)
	return planned, true, warnings
}

func (s *Server) stationAIPlannerPass(
	ctx context.Context,
	req stationAIChatRequestPayload,
	target stationAIProviderTarget,
	fallback stationAIPlannerPlan,
) (stationAIPlannerPlan, []string) {
	model := stationAIResolvePlannerModel(req)

	payload := map[string]interface{}{
		"model":       model,
		"temperature": 0.0,
		"max_tokens":  220,
		"messages": []map[string]string{
			{"role": "system", "content": stationAIPlannerSystemPrompt(req.Locale)},
			{
				"role": "user",
				"content": stationAIPlannerUserPrompt(
					req.Locale,
					req.UserMessage,
					req.History,
					req.Context,
					fallback,
				),
			},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fallback, []string{"planner: failed to encode planner request"}
	}

	httpReq, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		target.ChatURL,
		bytes.NewReader(body),
	)
	if err != nil {
		return fallback, []string{"planner: failed to create planner request"}
	}
	stationAIApplyProviderHeaders(httpReq, target, "EVE Flipper Station AI Planner")

	client := stationAIHTTPClient(target, target.PlannerTimeout)
	resp, err := client.Do(httpReq)
	if err != nil {
		return fallback, []string{"planner unavailable, using fallback intent routing"}
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 1_000_000))
	if err != nil {
		return fallback, []string{"planner read failed, using fallback intent routing"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fallback, []string{"planner provider error, using fallback intent routing"}
	}

	var orResp struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rawResp, &orResp); err != nil || len(orResp.Choices) == 0 {
		return fallback, []string{"planner invalid response, using fallback intent routing"}
	}
	content := extractAIContent(orResp.Choices[0].Message.Content)
	jsonBlock := aiExtractJSONObject(content)
	if jsonBlock == "" {
		return fallback, []string{"planner did not return json, using fallback intent routing"}
	}

	var plan stationAIPlannerPlan
	if err := json.Unmarshal([]byte(jsonBlock), &plan); err != nil {
		return fallback, []string{"planner json parse failed, using fallback intent routing"}
	}
	normalized := stationAINormalizePlannerPlan(plan, fallback)
	return normalized, nil
}

func stationAIContextForIntent(ctx stationAIContextPayload, intent stationAIIntentKind) stationAIContextPayload {
	out := ctx
	switch intent {
	case stationAIIntentSmallTalk:
		out.Rows = nil
		out.Summary = stationAIContextSummary{}
	case stationAIIntentProduct, stationAIIntentResearch:
		out.Rows = nil
	case stationAIIntentGeneral:
		if len(out.Rows) > 12 {
			out.Rows = out.Rows[:12]
		}
	}
	return out
}

func stationAINeedsWikiContext(intent stationAIIntentKind, userMessage string) bool {
	msg := strings.ToLower(strings.TrimSpace(userMessage))
	if intent == stationAIIntentSmallTalk {
		return false
	}
	if containsAnyLower(msg, []string{"wiki", "docs", "documentation", "док", "документац", "проект"}) {
		return true
	}
	return intent == stationAIIntentProduct || intent == stationAIIntentDebug
}

func stationAINeedsWebResearch(intent stationAIIntentKind, userMessage string) bool {
	if intent == stationAIIntentSmallTalk {
		return false
	}
	msg := strings.ToLower(strings.TrimSpace(userMessage))
	if intent == stationAIIntentResearch {
		return true
	}
	return containsAnyLower(msg, []string{
		"latest", "today", "news", "reddit", "forum", "search", "web",
		"сегодня", "новости", "свеж", "погугл", "интернет", "внешн",
	})
}

func stationAIRuntimeLocaleText(locale, en, ru string) string {
	if locale == "ru" {
		return ru
	}
	return en
}

func stationAINeedsRuntimeContext(intent stationAIIntentKind, userMessage string) bool {
	if intent == stationAIIntentSmallTalk || intent == stationAIIntentProduct {
		return false
	}
	msg := strings.ToLower(strings.TrimSpace(userMessage))
	if msg == "" {
		return false
	}

	// Hard triggers for account/runtime analytics.
	if containsAnyLower(msg, []string{
		"wallet", "balance", "capital", "budget", "portfolio", "pnl", "realized",
		"transaction", "transactions", "ledger",
		"кошел", "баланс", "капитал", "бюджет", "портфел", "пнл", "реализован",
		"транзак", "журнал сделок", "история сделок",
	}) {
		return true
	}

	// Soft triggers: only with personal scope to avoid heavy fetches on generic questions.
	personalTerms := []string{"my ", "mine", "for me", "мой", "моя", "мои", "моё", "у меня", "для меня"}
	softTerms := []string{
		"order", "orders", "history", "risk", "var", "es95", "es99",
		"ордер", "ордера", "истор", "риск", "математ", "формул",
	}
	return containsAnyLower(msg, personalTerms) && containsAnyLower(msg, softTerms)
}

func (s *Server) stationAIEnrichTxnTypeNames(txns []esi.WalletTransaction) {
	s.enrichWalletTransactionTypeNames(txns)
}

func stationAISummarizeRuntimeTransactions(runtime *stationAIRuntimeContext, txns []esi.WalletTransaction) {
	if runtime == nil || len(txns) == 0 {
		return
	}
	windowStart := time.Now().UTC().AddDate(0, 0, -stationAIRuntimeTxnWindowDays)
	type itemAgg struct {
		typeID   int32
		typeName string
		trades   int
		volume   int64
		turnover float64
	}
	byType := make(map[int32]*itemAgg)

	for _, tx := range txns {
		ts, err := time.Parse(time.RFC3339, tx.Date)
		if err != nil || ts.Before(windowStart) {
			continue
		}
		notional := tx.UnitPrice * float64(tx.Quantity)
		runtime.TransactionCount++
		if tx.IsBuy {
			runtime.BuyFlowISK += notional
		} else {
			runtime.SellFlowISK += notional
		}

		item := byType[tx.TypeID]
		if item == nil {
			typeName := strings.TrimSpace(tx.TypeName)
			if typeName == "" {
				typeName = fmt.Sprintf("Type %d", tx.TypeID)
			}
			item = &itemAgg{
				typeID:   tx.TypeID,
				typeName: typeName,
			}
			byType[tx.TypeID] = item
		}
		item.trades++
		item.volume += int64(tx.Quantity)
		item.turnover += notional
	}

	runtime.NetFlowISK = runtime.SellFlowISK - runtime.BuyFlowISK
	if len(byType) == 0 {
		return
	}

	items := make([]itemAgg, 0, len(byType))
	for _, item := range byType {
		items = append(items, *item)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].turnover == items[j].turnover {
			return items[i].trades > items[j].trades
		}
		return items[i].turnover > items[j].turnover
	})
	if len(items) > stationAIRuntimeTopItems {
		items = items[:stationAIRuntimeTopItems]
	}
	runtime.TopItems = make([]stationAIRuntimeItemFlow, 0, len(items))
	for _, item := range items {
		runtime.TopItems = append(runtime.TopItems, stationAIRuntimeItemFlow{
			TypeID:      item.typeID,
			TypeName:    item.typeName,
			Trades:      item.trades,
			Volume:      item.volume,
			TurnoverISK: item.turnover,
		})
	}
}

func (s *Server) stationAIBuildRuntimeContext(ctx context.Context, userID, locale string) (*stationAIRuntimeContext, []string) {
	runtime := &stationAIRuntimeContext{
		Available:     false,
		TxnWindowDays: stationAIRuntimeTxnWindowDays,
		FetchedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	warnings := make([]string, 0, 4)
	seenWarnings := make(map[string]struct{}, 4)
	var mu sync.Mutex
	addWarning := func(msg string) {
		msg = strings.TrimSpace(msg)
		if msg == "" {
			return
		}
		mu.Lock()
		if _, exists := seenWarnings[msg]; exists {
			mu.Unlock()
			return
		}
		seenWarnings[msg] = struct{}{}
		warnings = append(warnings, msg)
		runtime.Notes = append(runtime.Notes, msg)
		mu.Unlock()
	}

	notLoggedWarn := stationAIRuntimeLocaleText(
		locale,
		"runtime account context unavailable: user is not logged in",
		"runtime-контекст аккаунта недоступен: пользователь не авторизован",
	)
	cancelWarn := stationAIRuntimeLocaleText(
		locale,
		"runtime account context fetch canceled",
		"сбор runtime-контекста аккаунта отменен",
	)
	if s.sessions == nil {
		addWarning(notLoggedWarn)
		return runtime, warnings
	}
	sess := s.sessions.GetForUser(userID)
	if sess == nil {
		addWarning(notLoggedWarn)
		return runtime, warnings
	}
	runtime.CharacterID = sess.CharacterID
	runtime.CharacterName = sess.CharacterName

	if err := ctx.Err(); err != nil {
		addWarning(cancelWarn)
		return runtime, warnings
	}
	token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
	if err != nil {
		addWarning(stationAIRuntimeLocaleText(
			locale,
			"runtime account context unavailable: auth token refresh failed",
			"runtime-контекст аккаунта недоступен: не удалось обновить auth-токен",
		))
		return runtime, warnings
	}

	var wg sync.WaitGroup
	wg.Add(3)

	go func() {
		defer wg.Done()
		if err := ctx.Err(); err != nil {
			addWarning(cancelWarn)
			return
		}
		balance, fetchErr := s.esi.GetWalletBalance(sess.CharacterID, token)
		if fetchErr != nil {
			addWarning(stationAIRuntimeLocaleText(
				locale,
				"runtime context: failed to fetch wallet balance",
				"runtime-контекст: не удалось получить баланс кошелька",
			))
			return
		}
		if s.db != nil {
			if archiveErr := s.db.UpdateWalletArchiveBalance(userID, sess.CharacterID, balance); archiveErr != nil {
				log.Printf("[AI][RUNTIME] wallet balance archive error (%s): %v", sess.CharacterName, archiveErr)
			}
		}
		mu.Lock()
		runtime.WalletAvailable = true
		runtime.WalletISK = balance
		mu.Unlock()
	}()

	go func() {
		defer wg.Done()
		if err := ctx.Err(); err != nil {
			addWarning(cancelWarn)
			return
		}
		orders, fetchErr := s.esi.GetCharacterOrders(sess.CharacterID, token)
		if fetchErr != nil {
			addWarning(stationAIRuntimeLocaleText(
				locale,
				"runtime context: failed to fetch active orders",
				"runtime-контекст: не удалось получить активные ордера",
			))
			return
		}
		buyOrders := 0
		sellOrders := 0
		notional := 0.0
		for _, o := range orders {
			notional += o.Price * float64(o.VolumeRemain)
			if o.IsBuyOrder {
				buyOrders++
			} else {
				sellOrders++
			}
		}
		mu.Lock()
		runtime.OrdersAvailable = true
		runtime.ActiveOrders = len(orders)
		runtime.BuyOrders = buyOrders
		runtime.SellOrders = sellOrders
		runtime.OpenOrderNotionalISK = notional
		mu.Unlock()
	}()

	go func() {
		defer wg.Done()
		if err := ctx.Err(); err != nil {
			addWarning(cancelWarn)
			return
		}
		txns, ok := s.getWalletTxnCache(sess.CharacterID)
		if !ok {
			freshTxns, fetchErr := s.esi.GetWalletTransactions(sess.CharacterID, token)
			if fetchErr != nil {
				addWarning(stationAIRuntimeLocaleText(
					locale,
					"runtime context: failed to fetch wallet transactions",
					"runtime-контекст: не удалось получить транзакции кошелька",
				))
				return
			}
			s.enrichWalletTransactionTypeNames(freshTxns)
			if s.db != nil {
				if _, archiveErr := s.db.UpsertWalletTransactionsForUser(userID, sess.CharacterID, freshTxns); archiveErr != nil {
					log.Printf("[AI][RUNTIME] transaction archive error (%s): %v", sess.CharacterName, archiveErr)
				}
			}
			s.setWalletTxnCache(sess.CharacterID, freshTxns)
			txns = freshTxns
		}
		if s.db != nil {
			if archivedTxns, archiveErr := s.db.ListArchivedWalletTransactions(userID, []int64{sess.CharacterID}, time.Time{}, 100000); archiveErr == nil && len(archivedTxns) > len(txns) {
				s.enrichWalletTransactionTypeNames(archivedTxns)
				txns = archivedTxns
			} else if archiveErr != nil {
				log.Printf("[AI][RUNTIME] transaction archive read error (%s): %v", sess.CharacterName, archiveErr)
			}
		}
		s.stationAIEnrichTxnTypeNames(txns)
		txSummary := stationAIRuntimeContext{
			TxnWindowDays: stationAIRuntimeTxnWindowDays,
		}
		stationAISummarizeRuntimeTransactions(&txSummary, txns)
		risk := engine.ComputePortfolioRiskFromTransactions(txns)
		mu.Lock()
		runtime.TransactionsAvailable = true
		runtime.TransactionCount = txSummary.TransactionCount
		runtime.BuyFlowISK = txSummary.BuyFlowISK
		runtime.SellFlowISK = txSummary.SellFlowISK
		runtime.NetFlowISK = txSummary.NetFlowISK
		runtime.TopItems = txSummary.TopItems
		runtime.Risk = risk
		mu.Unlock()
	}()

	wg.Wait()

	runtime.Available = runtime.WalletAvailable || runtime.OrdersAvailable || runtime.TransactionsAvailable
	if runtime.Available {
		log.Printf(
			"[AI][RUNTIME] character=%s(%d) wallet=%t orders=%t tx=%t tx_count=%d",
			runtime.CharacterName,
			runtime.CharacterID,
			runtime.WalletAvailable,
			runtime.OrdersAvailable,
			runtime.TransactionsAvailable,
			runtime.TransactionCount,
		)
	} else {
		log.Printf(
			"[AI][RUNTIME] character=%s(%d) unavailable notes=%v",
			runtime.CharacterName,
			runtime.CharacterID,
			runtime.Notes,
		)
	}

	return runtime, warnings
}

func buildStationAIMessages(systemPrompt string, history []stationAIHistoryMessage, userPrompt string) []map[string]string {
	messages := make([]map[string]string, 0, 2+len(history))
	messages = append(messages, map[string]string{
		"role":    "system",
		"content": systemPrompt,
	})
	for _, msg := range history {
		messages = append(messages, map[string]string{
			"role":    msg.Role,
			"content": msg.Content,
		})
	}
	messages = append(messages, map[string]string{
		"role":    "user",
		"content": userPrompt,
	})
	return messages
}

func readBodyWithLimit(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, fmt.Errorf("invalid max body size: %d", maxBytes)
	}
	limited := io.LimitReader(r, maxBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("response body exceeds %d bytes", maxBytes)
	}
	return body, nil
}

func (s *Server) stationAIProviderChatOnce(
	ctx context.Context,
	req stationAIChatRequestPayload,
	target stationAIProviderTarget,
	messages []map[string]string,
) (stationAIProviderReply, error) {
	payload := map[string]interface{}{
		"model":       req.Model,
		"temperature": req.Temperature,
		"max_tokens":  req.MaxTokens,
		"messages":    messages,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return stationAIProviderReply{}, fmt.Errorf("failed to encode ai request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		target.ChatURL,
		bytes.NewReader(body),
	)
	if err != nil {
		return stationAIProviderReply{}, fmt.Errorf("failed to create ai request: %w", err)
	}
	stationAIApplyProviderHeaders(httpReq, target, "EVE Flipper Station AI")

	client := stationAIHTTPClient(target, target.ChatTimeout)
	resp, err := client.Do(httpReq)
	if err != nil {
		return stationAIProviderReply{}, fmt.Errorf("ai provider request failed: %w", err)
	}
	defer resp.Body.Close()

	rawResp, readErr := readBodyWithLimit(resp.Body, stationAIProviderResponseMaxBodyBytes)
	if readErr != nil {
		return stationAIProviderReply{}, fmt.Errorf("failed to read ai provider response: %w", readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errMsg := "ai provider error"
		var errBody struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(rawResp, &errBody) == nil && strings.TrimSpace(errBody.Error.Message) != "" {
			errMsg = strings.TrimSpace(errBody.Error.Message)
		}
		return stationAIProviderReply{}, errors.New(errMsg)
	}

	var orResp struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage map[string]interface{} `json:"usage"`
	}
	if err := json.Unmarshal(rawResp, &orResp); err != nil {
		return stationAIProviderReply{}, fmt.Errorf("invalid ai provider response: %w", err)
	}
	if len(orResp.Choices) == 0 {
		return stationAIProviderReply{}, errors.New("empty ai response")
	}

	answer := strings.TrimSpace(extractAIContent(orResp.Choices[0].Message.Content))
	if answer == "" {
		return stationAIProviderReply{}, errors.New("empty ai answer")
	}
	model := strings.TrimSpace(orResp.Model)
	if model == "" {
		model = req.Model
	}
	return stationAIProviderReply{
		Answer:     answer,
		Model:      model,
		ProviderID: strings.TrimSpace(orResp.ID),
		Usage:      orResp.Usage,
	}, nil
}

func (s *Server) handleAuthStationAIChat(w http.ResponseWriter, r *http.Request) {
	var req stationAIChatRequestPayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	req.APIKey = s.storedAIKeyOr(r, req.Provider, req.APIKey)

	enableWiki, enableWeb, warnings, validationErr := normalizeStationAIChatRequest(&req)
	if validationErr != "" {
		writeError(w, 400, validationErr)
		return
	}
	target, providerErr := s.stationAIResolveProviderTarget(req.Provider, req.BaseURL, req.APIKey)
	if providerErr != "" {
		writeError(w, 400, providerErr)
		return
	}

	plan, plannerEnabled, plannerWarnings := s.stationAIResolvePlan(r.Context(), req, target)
	warnings = append(warnings, plannerWarnings...)
	intent := plan.Intent
	useWiki := enableWiki && intent != stationAIIntentSmallTalk
	useWeb := enableWeb && intent != stationAIIntentSmallTalk
	useRuntime := stationAINeedsRuntimeContext(intent, req.UserMessage)
	pipeline := stationAIPipelineMeta(req, plan, plannerEnabled)
	log.Printf(
		"[AI][CHAT] mode=sync intent=%s planner=%t wiki_enabled=%t need_wiki=%t wiki_used=%t web_enabled=%t need_web=%t web_used=%t runtime_requested=%t locale=%s model=%s",
		intent,
		plannerEnabled,
		enableWiki,
		plan.NeedWiki,
		useWiki,
		enableWeb,
		plan.NeedWeb,
		useWeb,
		useRuntime,
		req.Locale,
		req.Model,
	)
	if len(plannerWarnings) > 0 {
		log.Printf("[AI][CHAT] mode=sync planner_warnings=%v", plannerWarnings)
	}
	if plan.AskClarification && strings.TrimSpace(plan.Clarification) != "" {
		warnings = append(warnings, "planner asked for clarification")
		writeJSON(w, map[string]interface{}{
			"answer":    strings.TrimSpace(plan.Clarification),
			"provider":  req.Provider,
			"model":     req.Model,
			"assistant": req.AssistantName,
			"intent":    string(intent),
			"pipeline":  pipeline,
			"warnings":  warnings,
		})
		return
	}
	contextForPrompt := stationAIContextForPlan(req.Context, plan)
	runtimeUsed := false
	if useRuntime {
		userID := userIDFromRequest(r)
		runtimeCtx, rw := s.stationAIBuildRuntimeContext(r.Context(), userID, req.Locale)
		if runtimeCtx != nil {
			contextForPrompt.Runtime = runtimeCtx
			runtimeUsed = runtimeCtx.Available
		}
		warnings = append(warnings, rw...)
		log.Printf("[AI][CHAT] mode=sync runtime_requested=%t runtime_used=%t", useRuntime, runtimeUsed)
	}
	preflight := stationAIPreflight(req.Locale, plan, contextForPrompt, useRuntime)
	pipeline["preflight_status"] = preflight.Status
	if len(preflight.Missing) > 0 {
		pipeline["preflight_missing"] = preflight.Missing
	}
	if len(preflight.Caveats) > 0 {
		pipeline["preflight_caveats"] = preflight.Caveats
	}
	if preflight.Status == "fail" {
		warnings = append(warnings, "preflight failed: missing "+strings.Join(preflight.Missing, ", "))
		answer := stationAIPreflightFailAnswer(req.Locale, preflight.Missing)
		writeJSON(w, map[string]interface{}{
			"answer":    answer,
			"provider":  req.Provider,
			"model":     req.Model,
			"assistant": req.AssistantName,
			"intent":    string(intent),
			"pipeline":  pipeline,
			"warnings":  warnings,
		})
		log.Printf("[AI][CHAT] mode=sync preflight=fail intent=%s missing=%v", intent, preflight.Missing)
		return
	}
	contextJSON, err := json.Marshal(contextForPrompt)
	if err != nil {
		writeError(w, 500, "failed to encode context")
		return
	}
	wikiSnippets := make([]aiKnowledgeSnippet, 0, 4)
	webSnippets := make([]aiKnowledgeSnippet, 0, 4)
	if useWiki {
		ws, ww := s.stationAIWikiSnippets(r.Context(), req.Locale, req.UserMessage, req.WikiRepo, intent)
		wikiSnippets = ws
		warnings = append(warnings, ww...)
	} else if enableWiki {
		if intent == stationAIIntentSmallTalk {
			log.Printf("[AI][CHAT] mode=sync wiki skipped for smalltalk intent")
		} else if !plan.NeedWiki {
			log.Printf("[AI][CHAT] mode=sync wiki skipped by planner intent=%s", intent)
		}
	}
	if useWeb {
		ws, ww := stationAIWebSnippets(r.Context(), req.Locale, req.UserMessage, intent)
		webSnippets = ws
		warnings = append(warnings, ww...)
	} else if enableWeb {
		log.Printf("[AI][CHAT] mode=sync web skipped for smalltalk intent")
	}
	knowledgeBlock := buildStationAIKnowledgeBlock(req.Locale, wikiSnippets, webSnippets)
	agentBlock := buildStationAIAgentBlock(req.Locale, plan, contextForPrompt, wikiSnippets, webSnippets)

	systemPrompt := stationAISystemPrompt(req.Locale, req.AssistantName, plan)
	userPrompt := stationAIUserPrompt(req.Locale, req.UserMessage, contextJSON, plan)
	if caveatBlock := stationAIPreflightCaveatBlock(req.Locale, preflight); caveatBlock != "" {
		userPrompt += "\n\n" + caveatBlock
	}
	if agentBlock != "" {
		userPrompt += "\n\n" + agentBlock
	}
	if knowledgeBlock != "" {
		userPrompt += "\n\n" + knowledgeBlock
	}
	messages := buildStationAIMessages(systemPrompt, req.History, userPrompt)

	reply, err := s.stationAIProviderChatOnce(r.Context(), req, target, messages)
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}

	if valid, issue := stationAIValidateAnswer(reply.Answer, intent); !valid {
		warnings = append(warnings, "server validation requested retry: "+issue)
		retryMessages := make([]map[string]string, 0, len(messages)+2)
		retryMessages = append(retryMessages, messages...)
		retryMessages = append(retryMessages,
			map[string]string{"role": "assistant", "content": reply.Answer},
			map[string]string{"role": "user", "content": stationAIRetryCorrectionPrompt(req.Locale, issue)},
		)
		retryReply, retryErr := s.stationAIProviderChatOnce(r.Context(), req, target, retryMessages)
		if retryErr != nil {
			warnings = append(warnings, "retry failed: "+retryErr.Error())
		} else if validRetry, retryIssue := stationAIValidateAnswer(retryReply.Answer, intent); validRetry {
			reply = retryReply
		} else {
			warnings = append(warnings, "retry rejected: "+retryIssue)
		}
	}

	writeJSON(w, map[string]interface{}{
		"answer":         reply.Answer,
		"provider":       req.Provider,
		"model":          reply.Model,
		"assistant":      req.AssistantName,
		"intent":         string(intent),
		"pipeline":       pipeline,
		"warnings":       warnings,
		"provider_id":    reply.ProviderID,
		"provider_usage": reply.Usage,
	})
	log.Printf(
		"[AI][CHAT] mode=sync done intent=%s wiki_snippets=%d web_snippets=%d warnings=%d provider_model=%s",
		intent,
		len(wikiSnippets),
		len(webSnippets),
		len(warnings),
		reply.Model,
	)
}

func estimateTokensFromRuneCount(runes int) int {
	if runes <= 0 {
		return 0
	}
	// Heuristic for mixed EN/RU text; used only for live UI progress, not billing.
	tokens := int(float64(runes)/3.6 + 0.5)
	if tokens < 1 {
		return 1
	}
	return tokens
}

func estimateTokensFromText(text string) int {
	return estimateTokensFromRuneCount(utf8.RuneCountInString(text))
}

func sanitizeWikiRepo(repo string) string {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return defaultStationAIWikiRepo
	}

	// Accept git/ssh variants and plain github paths
	repo = strings.TrimPrefix(repo, "git@github.com:")
	repo = strings.TrimPrefix(repo, "github.com/")

	// Accept full URL format like https://github.com/owner/repo/wiki
	if strings.HasPrefix(strings.ToLower(repo), "http://") || strings.HasPrefix(strings.ToLower(repo), "https://") {
		u, err := url.Parse(repo)
		if err != nil {
			return defaultStationAIWikiRepo
		}
		host := strings.ToLower(strings.TrimSpace(u.Host))
		if host != "github.com" && host != "www.github.com" {
			return defaultStationAIWikiRepo
		}
		repo = strings.Trim(u.Path, "/")
	}

	segments := strings.Split(strings.Trim(repo, "/"), "/")
	if len(segments) < 2 {
		return defaultStationAIWikiRepo
	}
	owner := segments[0]
	repoName := segments[1]

	// Normalize common suffixes
	repoName = strings.TrimSuffix(repoName, ".git")
	repoName = strings.TrimSuffix(repoName, ".wiki")
	if len(segments) >= 3 {
		last := strings.ToLower(segments[len(segments)-1])
		if last == "wiki" {
			// keep owner/repo from first two segments
		}
	}

	if !aiRepoPartRe.MatchString(owner) || !aiRepoPartRe.MatchString(repoName) {
		return defaultStationAIWikiRepo
	}
	return owner + "/" + repoName
}

func aiTrimForPrompt(text string, maxChars int) string {
	text = strings.TrimSpace(text)
	if maxChars <= 0 || len(text) <= maxChars {
		return text
	}
	return strings.TrimSpace(text[:maxChars]) + "..."
}

func aiKeywordTerms(message string) []string {
	lower := strings.ToLower(message)
	replacer := strings.NewReplacer(
		",", " ",
		".", " ",
		":", " ",
		";", " ",
		"!", " ",
		"?", " ",
		"(", " ",
		")", " ",
		"[", " ",
		"]", " ",
		"{", " ",
		"}", " ",
		"\"", " ",
		"'", " ",
		"\n", " ",
		"\t", " ",
		"/", " ",
		"\\", " ",
	)
	clean := replacer.Replace(lower)
	parts := strings.Fields(clean)
	if len(parts) == 0 {
		return nil
	}
	stop := map[string]struct{}{
		"что": {}, "как": {}, "где": {}, "когда": {}, "почему": {}, "для": {}, "или": {}, "это": {}, "есть": {},
		"with": {}, "from": {}, "that": {}, "this": {}, "what": {}, "when": {}, "where": {}, "which": {},
	}
	seen := make(map[string]struct{}, len(parts))
	terms := make([]string, 0, 12)
	for _, p := range parts {
		if len(p) < 3 {
			continue
		}
		if _, ok := stop[p]; ok {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		terms = append(terms, p)
		if len(terms) >= 12 {
			break
		}
	}
	return terms
}

func aiScoreAndSnippet(doc string, terms []string) (int, string) {
	if strings.TrimSpace(doc) == "" {
		return 0, ""
	}
	if len(terms) == 0 {
		return 1, aiTrimForPrompt(doc, 520)
	}
	lower := strings.ToLower(doc)
	score := 0
	firstPos := -1
	for _, term := range terms {
		pos := strings.Index(lower, term)
		if pos < 0 {
			continue
		}
		score++
		if firstPos == -1 || pos < firstPos {
			firstPos = pos
		}
	}
	if score == 0 {
		return 0, ""
	}
	start := firstPos - 220
	if start < 0 {
		start = 0
	}
	end := firstPos + 420
	if end > len(doc) {
		end = len(doc)
	}
	return score, aiTrimForPrompt(doc[start:end], 620)
}

func (s *Server) fetchAIWikiMarkdown(ctx context.Context, repo, page string) (string, string, error) {
	key := repo + "|" + page
	if cachedRaw, ok := aiWikiPageCache.Load(key); ok {
		if cached, ok2 := cachedRaw.(aiWikiCacheEntry); ok2 {
			age := time.Since(cached.FetchedAt)
			if cached.Err != "" {
				// Do not keep transient wiki errors for too long.
				if age <= aiWikiErrorCacheTTL {
					return "", cached.URL, errors.New(cached.Err)
				}
			} else if age <= aiWikiCacheTTL {
				return cached.Body, cached.URL, nil
			}
		}
	}

	pageEscaped := url.PathEscape(page)
	urlStr := fmt.Sprintf("https://raw.githubusercontent.com/wiki/%s/%s.md", repo, pageEscaped)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		aiWikiPageCache.Store(key, aiWikiCacheEntry{URL: urlStr, FetchedAt: time.Now(), Err: err.Error()})
		return "", urlStr, err
	}
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		aiWikiPageCache.Store(key, aiWikiCacheEntry{URL: urlStr, FetchedAt: time.Now(), Err: err.Error()})
		return "", urlStr, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err := fmt.Errorf("wiki http %d", resp.StatusCode)
		aiWikiPageCache.Store(key, aiWikiCacheEntry{URL: urlStr, FetchedAt: time.Now(), Err: err.Error()})
		return "", urlStr, err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 900_000))
	if err != nil {
		aiWikiPageCache.Store(key, aiWikiCacheEntry{URL: urlStr, FetchedAt: time.Now(), Err: err.Error()})
		return "", urlStr, err
	}
	content := strings.TrimSpace(string(body))
	aiWikiPageCache.Store(key, aiWikiCacheEntry{
		Body:      content,
		URL:       urlStr,
		FetchedAt: time.Now(),
	})
	return content, urlStr, nil
}

func (s *Server) stationAIWikiSnippets(ctx context.Context, locale, userMessage, repo string, intent stationAIIntentKind) ([]aiKnowledgeSnippet, []string) {
	repo = sanitizeWikiRepo(repo)
	warnings := make([]string, 0, 3)
	if s.wikiRAG != nil {
		if ragSnippets, ragWarnings, ragErr := s.wikiRAG.Retrieve(ctx, repo, locale, userMessage, intent, stationAIWikiTopK); ragErr == nil && len(ragSnippets) > 0 {
			top := ragSnippets[0]
			log.Printf(
				"[AI][WIKI-RAG] repo=%s intent=%s locale=%s results=%d top_page=%s top_section=%s hybrid=%.4f vector=%.4f keyword=%.4f",
				repo,
				intent,
				locale,
				len(ragSnippets),
				top.Page,
				top.Section,
				top.HybridScore,
				top.VectorScore,
				top.KeywordScore,
			)
			warnings = append(warnings, ragWarnings...)
			return ragSnippets, warnings
		} else if ragErr != nil {
			log.Printf("[AI][WIKI-RAG] repo=%s intent=%s locale=%s error=%v", repo, intent, locale, ragErr)
			warnings = append(warnings, "wiki rag unavailable, using fallback retrieval")
		} else {
			log.Printf("[AI][WIKI-RAG] repo=%s intent=%s locale=%s no semantic hits, using fallback retrieval", repo, intent, locale)
		}
	}

	terms := aiKeywordTerms(userMessage)
	pages := []string{
		"Home",
		"Station-Trading",
		"Execution-Plan",
		"Radius-Scan",
		"Region-Arbitrage",
		"Route-Trading",
		"Contract-Scanner",
		"Industry-Chain-Optimizer",
		"Getting-Started",
		"API-Reference",
		"PLEX-Dashboard",
		"War-Tracker",
	}
	type wikiPageDoc struct {
		Title string
		Page  string
		URL   string
		Body  string
		Index int
	}
	docs := make([]wikiPageDoc, 0, len(pages))
	candidates := make([]aiKnowledgeSnippet, 0, 12)
	for idx, page := range pages {
		body, srcURL, err := s.fetchAIWikiMarkdown(ctx, repo, page)
		if err != nil || strings.TrimSpace(body) == "" {
			continue
		}
		title := strings.ReplaceAll(page, "-", " ")
		docs = append(docs, wikiPageDoc{
			Title: title,
			Page:  page,
			URL:   srcURL,
			Body:  body,
			Index: idx,
		})
		score, snippet := aiScoreAndSnippet(body, terms)
		if score == 0 || strings.TrimSpace(snippet) == "" {
			continue
		}
		candidates = append(candidates, aiKnowledgeSnippet{
			SourceLabel: "WIKI",
			Title:       title,
			Page:        title,
			Section:     title,
			Locale:      locale,
			URL:         srcURL,
			Content:     snippet,
			Score:       score,
		})
	}
	if len(candidates) == 0 && len(docs) > 0 {
		// Fallback mode: return generic snippets when no keyword hit is found.
		for _, doc := range docs {
			_, snippet := aiScoreAndSnippet(doc.Body, nil)
			if strings.TrimSpace(snippet) == "" {
				continue
			}
			candidates = append(candidates, aiKnowledgeSnippet{
				SourceLabel: "WIKI",
				Title:       doc.Title,
				Page:        strings.ReplaceAll(doc.Page, "-", " "),
				Section:     strings.ReplaceAll(doc.Page, "-", " "),
				Locale:      locale,
				URL:         doc.URL,
				Content:     snippet,
				Score:       100 - doc.Index,
			})
			if len(candidates) >= 4 {
				break
			}
		}
	}
	if readme, err := os.ReadFile("README.md"); err == nil {
		score, snippet := aiScoreAndSnippet(string(readme), terms)
		if score > 0 && strings.TrimSpace(snippet) != "" {
			candidates = append(candidates, aiKnowledgeSnippet{
				SourceLabel: "README",
				Title:       "README",
				Page:        "README",
				Section:     "README",
				Locale:      locale,
				URL:         "https://github.com/" + repo,
				Content:     snippet,
				Score:       score,
			})
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Score == candidates[j].Score {
			return candidates[i].Title < candidates[j].Title
		}
		return candidates[i].Score > candidates[j].Score
	})
	if len(candidates) > 4 {
		candidates = candidates[:4]
	}
	log.Printf("[AI][WIKI-FALLBACK] repo=%s intent=%s locale=%s terms=%d snippets=%d", repo, intent, locale, len(terms), len(candidates))
	if len(candidates) == 0 {
		if locale == "ru" {
			warnings = append(warnings, "wiki context unavailable")
		} else {
			warnings = append(warnings, "wiki context unavailable")
		}
	}
	return candidates, warnings
}

func stationAIWebSnippets(ctx context.Context, locale, userMessage string, intent stationAIIntentKind) ([]aiKnowledgeSnippet, []string) {
	userMessage = strings.TrimSpace(userMessage)
	if userMessage == "" {
		return nil, nil
	}
	unavailableWarn := "web research unavailable"
	noDataWarn := "web research returned no snippets"
	partialWarn := "web research returned partial results"
	if locale == "ru" {
		unavailableWarn = "web research недоступен"
		noDataWarn = "web research не вернул сниппетов"
		partialWarn = "web research вернул частичные результаты"
	}

	queries := stationAIWebQueryVariants(locale, userMessage, intent)
	if len(queries) == 0 {
		return nil, []string{noDataWarn}
	}

	client := &http.Client{Timeout: 10 * time.Second}
	out := make([]aiKnowledgeSnippet, 0, stationAIWebMaxSnippets)
	seen := make(map[string]struct{}, stationAIWebMaxSnippets*2)
	hadErrors := false

	for i, query := range queries {
		remaining := stationAIWebMaxSnippets - len(out)
		if remaining <= 0 {
			break
		}
		found, err := stationAIFetchDuckDuckGoSnippets(ctx, client, query, remaining)
		if err != nil {
			hadErrors = true
			log.Printf("[AI][WEB] query=%q error=%v", query, err)
			continue
		}
		log.Printf("[AI][WEB] query=%q snippets=%d", query, len(found))
		for rank, sn := range found {
			key := stationAIWebSnippetDedupKey(sn)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			sn.Score = (len(queries)-i)*100 + (remaining - rank)
			out = append(out, sn)
			if len(out) >= stationAIWebMaxSnippets {
				break
			}
		}
	}

	if len(out) == 0 {
		if hadErrors {
			return nil, []string{unavailableWarn}
		}
		return nil, []string{noDataWarn}
	}
	if hadErrors {
		return out, []string{partialWarn}
	}
	return out, nil
}

func stationAIWebQueryVariants(locale, userMessage string, intent stationAIIntentKind) []string {
	userMessage = strings.TrimSpace(userMessage)
	if userMessage == "" {
		return nil
	}

	out := make([]string, 0, stationAIWebMaxQueries)
	seen := make(map[string]struct{}, stationAIWebMaxQueries*2)
	add := func(query string) {
		query = strings.TrimSpace(query)
		if query == "" {
			return
		}
		norm := strings.Join(strings.Fields(strings.ToLower(query)), " ")
		if norm == "" {
			return
		}
		if _, exists := seen[norm]; exists {
			return
		}
		seen[norm] = struct{}{}
		out = append(out, query)
	}

	add(aiTrimForPrompt(userMessage, 220))

	terms := aiKeywordTerms(userMessage)
	if len(terms) > 0 {
		n := len(terms)
		if n > 8 {
			n = 8
		}
		add(strings.Join(terms[:n], " ") + " eve online")
	}

	switch intent {
	case stationAIIntentTrading:
		add(userMessage + " eve online market trading")
	case stationAIIntentDebug:
		add(userMessage + " EVE Flipper troubleshooting")
	case stationAIIntentProduct:
		add(userMessage + " EVE Flipper wiki docs")
	case stationAIIntentResearch:
		add(userMessage + " latest eve online")
	default:
		add(userMessage + " eve online")
	}

	if locale == "ru" {
		add(userMessage + " EVE Online")
	}

	if len(out) > stationAIWebMaxQueries {
		out = out[:stationAIWebMaxQueries]
	}
	return out
}

func stationAIFetchDuckDuckGoSnippets(
	ctx context.Context,
	client *http.Client,
	query string,
	limit int,
) ([]aiKnowledgeSnippet, error) {
	query = strings.TrimSpace(query)
	if query == "" || limit <= 0 {
		return nil, nil
	}
	reqURL := "https://api.duckduckgo.com/?format=json&no_html=1&skip_disambig=1&q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("duckduckgo http %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1_000_000))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Heading       string `json:"Heading"`
		AbstractText  string `json:"AbstractText"`
		AbstractURL   string `json:"AbstractURL"`
		RelatedTopics []struct {
			Text     string `json:"Text"`
			FirstURL string `json:"FirstURL"`
			Topics   []struct {
				Text     string `json:"Text"`
				FirstURL string `json:"FirstURL"`
			} `json:"Topics"`
		} `json:"RelatedTopics"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}

	out := make([]aiKnowledgeSnippet, 0, limit)
	push := func(title, link, text string) {
		if len(out) >= limit {
			return
		}
		title = strings.TrimSpace(title)
		link = strings.TrimSpace(link)
		text = aiTrimForPrompt(strings.TrimSpace(text), 500)
		if title == "" || text == "" {
			return
		}
		out = append(out, aiKnowledgeSnippet{
			SourceLabel: "WEB",
			Title:       title,
			URL:         link,
			Content:     text,
			Score:       1,
		})
	}

	if strings.TrimSpace(payload.AbstractText) != "" {
		title := strings.TrimSpace(payload.Heading)
		if title == "" {
			title = "DuckDuckGo"
		}
		push(title, payload.AbstractURL, payload.AbstractText)
	}
	for _, rt := range payload.RelatedTopics {
		if strings.TrimSpace(rt.Text) != "" {
			push("DuckDuckGo related", rt.FirstURL, rt.Text)
			continue
		}
		for _, sub := range rt.Topics {
			push("DuckDuckGo related", sub.FirstURL, sub.Text)
			if len(out) >= limit {
				break
			}
		}
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func stationAIWebSnippetDedupKey(sn aiKnowledgeSnippet) string {
	urlKey := strings.TrimSpace(strings.ToLower(sn.URL))
	if urlKey != "" {
		return "url:" + urlKey
	}
	titleKey := strings.TrimSpace(strings.ToLower(sn.Title))
	contentKey := strings.TrimSpace(strings.ToLower(aiTrimForPrompt(sn.Content, 120)))
	return "txt:" + titleKey + "|" + contentKey
}

func buildStationAIKnowledgeBlock(locale string, wikiSnippets, webSnippets []aiKnowledgeSnippet) string {
	if len(wikiSnippets) == 0 && len(webSnippets) == 0 {
		return ""
	}
	var b strings.Builder
	if locale == "ru" {
		b.WriteString("Structured knowledge context (wiki/web). Используй только если релевантно. Ссылайся на источники строго как [WIKI N] / [WEB N].\n\n")
	} else {
		b.WriteString("Structured knowledge context (wiki/web). Use only when relevant and cite sources strictly as [WIKI N] / [WEB N].\n\n")
	}
	for i, sn := range wikiSnippets {
		page := strings.TrimSpace(sn.Page)
		if page == "" {
			page = sn.Title
		}
		section := strings.TrimSpace(sn.Section)
		if section == "" {
			section = "Overview"
		}
		fmt.Fprintf(
			&b,
			"[WIKI %d]\npage: %s\nsection: %s\nurl: %s\ncontent:\n%s\n\n",
			i+1,
			page,
			section,
			sn.URL,
			sn.Content,
		)
	}
	for i, sn := range webSnippets {
		fmt.Fprintf(
			&b,
			"[WEB %d]\ntitle: %s\nurl: %s\ncontent:\n%s\n\n",
			i+1,
			sn.Title,
			sn.URL,
			sn.Content,
		)
	}
	return b.String()
}

func buildStationAIAgentBlock(locale string, plan stationAIPlannerPlan, ctx stationAIContextPayload, wikiSnippets, webSnippets []aiKnowledgeSnippet) string {
	if len(plan.Agents) == 0 {
		return ""
	}
	lines := make([]string, 0, len(plan.Agents))
	actionableRows := make([]stationAIContextRow, 0, len(ctx.Rows))
	for _, row := range ctx.Rows {
		if strings.EqualFold(strings.TrimSpace(row.Action), "hold") {
			continue
		}
		actionableRows = append(actionableRows, row)
	}
	if len(actionableRows) == 0 {
		actionableRows = append(actionableRows, ctx.Rows...)
	}
	sort.SliceStable(actionableRows, func(i, j int) bool {
		if actionableRows[i].DailyProfit == actionableRows[j].DailyProfit {
			return actionableRows[i].CTS > actionableRows[j].CTS
		}
		return actionableRows[i].DailyProfit > actionableRows[j].DailyProfit
	})
	highRisk := 0
	extreme := 0
	for _, row := range ctx.Rows {
		if row.HighRisk {
			highRisk++
		}
		if row.ExtremePrice {
			extreme++
		}
	}
	if ctx.Runtime != nil {
		if ctx.Runtime.Available {
			riskLabel := "n/a"
			if ctx.Runtime.Risk != nil {
				riskLabel = ctx.Runtime.Risk.RiskLevel
			}
			lines = append(lines, fmt.Sprintf(
				"account_runtime: wallet=%.0f ISK, active_orders=%d (buy=%d sell=%d), tx_%dd=%d, net_flow=%.0f ISK, risk=%s",
				ctx.Runtime.WalletISK,
				ctx.Runtime.ActiveOrders,
				ctx.Runtime.BuyOrders,
				ctx.Runtime.SellOrders,
				ctx.Runtime.TxnWindowDays,
				ctx.Runtime.TransactionCount,
				ctx.Runtime.NetFlowISK,
				riskLabel,
			))
		} else if len(ctx.Runtime.Notes) > 0 {
			lines = append(lines, "account_runtime: unavailable ("+ctx.Runtime.Notes[0]+")")
		}
	}

	for _, agent := range plan.Agents {
		switch agent {
		case "scan_analyzer":
			if len(actionableRows) == 0 {
				continue
			}
			limit := len(actionableRows)
			if limit > 3 {
				limit = 3
			}
			parts := make([]string, 0, limit)
			for i := 0; i < limit; i++ {
				row := actionableRows[i]
				parts = append(parts, fmt.Sprintf("%s(%s, %.0f ISK/day, %.1f%%)", row.TypeName, row.Action, row.DailyProfit, row.Margin))
			}
			lines = append(lines, "scan_analyzer: "+strings.Join(parts, "; "))
		case "risk_checker":
			lines = append(lines, fmt.Sprintf("risk_checker: high_risk=%d, extreme_price=%d, visible_rows=%d", highRisk, extreme, ctx.Summary.VisibleRows))
		case "wiki_retriever":
			if len(wikiSnippets) > 0 {
				lines = append(lines, fmt.Sprintf("wiki_retriever: %d wiki snippets attached", len(wikiSnippets)))
			}
		case "web_retriever":
			if len(webSnippets) > 0 {
				lines = append(lines, fmt.Sprintf("web_retriever: %d web snippets attached", len(webSnippets)))
			}
		case "debug_helper":
			lines = append(lines, fmt.Sprintf("debug_helper: tab=%s, system=%s, scope=%s", ctx.TabID, ctx.SystemName, ctx.StationScope))
		}
	}

	if len(lines) == 0 {
		return ""
	}
	var b strings.Builder
	if locale == "ru" {
		b.WriteString("Внутренние заметки агентного пайплайна (planner -> executor):\n")
	} else {
		b.WriteString("Internal agent pipeline notes (planner -> executor):\n")
	}
	for _, line := range lines {
		b.WriteString("- ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}

func (s *Server) handleAuthStationAIChatStream(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "streaming not supported")
		return
	}

	writeMsg := func(msg map[string]interface{}) bool {
		line, err := json.Marshal(msg)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "%s\n", line); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	writeErr := func(message string) {
		_ = writeMsg(map[string]interface{}{
			"type":    "error",
			"message": message,
		})
	}

	var req stationAIChatRequestPayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr("invalid json")
		return
	}
	req.APIKey = s.storedAIKeyOr(r, req.Provider, req.APIKey)

	enableWiki, enableWeb, warnings, validationErr := normalizeStationAIChatRequest(&req)
	if validationErr != "" {
		writeErr(validationErr)
		return
	}
	target, providerErr := s.stationAIResolveProviderTarget(req.Provider, req.BaseURL, req.APIKey)
	if providerErr != "" {
		writeErr(providerErr)
		return
	}
	plan, plannerEnabled, plannerWarnings := s.stationAIResolvePlan(r.Context(), req, target)
	warnings = append(warnings, plannerWarnings...)
	intent := plan.Intent
	useWiki := enableWiki && intent != stationAIIntentSmallTalk
	useWeb := enableWeb && intent != stationAIIntentSmallTalk
	useRuntime := stationAINeedsRuntimeContext(intent, req.UserMessage)
	pipeline := stationAIPipelineMeta(req, plan, plannerEnabled)
	log.Printf(
		"[AI][CHAT] mode=stream intent=%s planner=%t wiki_enabled=%t need_wiki=%t wiki_used=%t web_enabled=%t need_web=%t web_used=%t runtime_requested=%t locale=%s model=%s",
		intent,
		plannerEnabled,
		enableWiki,
		plan.NeedWiki,
		useWiki,
		enableWeb,
		plan.NeedWeb,
		useWeb,
		useRuntime,
		req.Locale,
		req.Model,
	)
	if len(plannerWarnings) > 0 {
		log.Printf("[AI][CHAT] mode=stream planner_warnings=%v", plannerWarnings)
	}

	prepareMsg := "Preparing context..."
	plannerMsg := "Planner pass complete"
	sendMsg := "Sending request to " + stationAIProviderLabel(target) + "..."
	streamMsg := "Streaming model output..."
	retryMsg := "Final answer failed validation, retrying..."
	doneMsg := "Done"
	if req.Locale == "ru" {
		prepareMsg = "Подготавливаю контекст..."
		plannerMsg = "Планировщик определил режим ответа"
		sendMsg = "Отправляю запрос в " + stationAIProviderLabel(target) + "..."
		streamMsg = "Получаю ответ модели..."
		retryMsg = "Финальный ответ не прошел валидацию, выполняю retry..."
		doneMsg = "Готово"
	}
	if !writeMsg(map[string]interface{}{
		"type":         "progress",
		"message":      prepareMsg,
		"progress_pct": 8,
	}) {
		return
	}

	if plannerEnabled {
		if !writeMsg(map[string]interface{}{
			"type":         "progress",
			"message":      plannerMsg,
			"progress_pct": 14,
		}) {
			return
		}
	}
	if plan.AskClarification && strings.TrimSpace(plan.Clarification) != "" {
		warnings = append(warnings, "planner asked for clarification")
		_ = writeMsg(map[string]interface{}{
			"type":          "result",
			"answer":        strings.TrimSpace(plan.Clarification),
			"provider":      req.Provider,
			"model":         req.Model,
			"assistant":     req.AssistantName,
			"intent":        string(intent),
			"pipeline":      pipeline,
			"warnings":      warnings,
			"progress_pct":  100,
			"progress_text": doneMsg,
		})
		return
	}

	contextForPrompt := stationAIContextForPlan(req.Context, plan)
	runtimeUsed := false
	if useRuntime {
		userID := userIDFromRequest(r)
		runtimeCtx, rw := s.stationAIBuildRuntimeContext(r.Context(), userID, req.Locale)
		if runtimeCtx != nil {
			contextForPrompt.Runtime = runtimeCtx
			runtimeUsed = runtimeCtx.Available
		}
		warnings = append(warnings, rw...)
		log.Printf("[AI][CHAT] mode=stream runtime_requested=%t runtime_used=%t", useRuntime, runtimeUsed)
	}
	preflight := stationAIPreflight(req.Locale, plan, contextForPrompt, useRuntime)
	pipeline["preflight_status"] = preflight.Status
	if len(preflight.Missing) > 0 {
		pipeline["preflight_missing"] = preflight.Missing
	}
	if len(preflight.Caveats) > 0 {
		pipeline["preflight_caveats"] = preflight.Caveats
	}
	if preflight.Status == "fail" {
		warnings = append(warnings, "preflight failed: missing "+strings.Join(preflight.Missing, ", "))
		_ = writeMsg(map[string]interface{}{
			"type":          "result",
			"answer":        stationAIPreflightFailAnswer(req.Locale, preflight.Missing),
			"provider":      req.Provider,
			"model":         req.Model,
			"assistant":     req.AssistantName,
			"intent":        string(intent),
			"pipeline":      pipeline,
			"warnings":      warnings,
			"progress_pct":  100,
			"progress_text": doneMsg,
		})
		log.Printf("[AI][CHAT] mode=stream preflight=fail intent=%s missing=%v", intent, preflight.Missing)
		return
	}
	contextJSON, err := json.Marshal(contextForPrompt)
	if err != nil {
		writeErr("failed to encode context")
		return
	}
	wikiSnippets := make([]aiKnowledgeSnippet, 0, 4)
	webSnippets := make([]aiKnowledgeSnippet, 0, 4)
	if useWiki {
		ws, ww := s.stationAIWikiSnippets(r.Context(), req.Locale, req.UserMessage, req.WikiRepo, intent)
		wikiSnippets = ws
		warnings = append(warnings, ww...)
	} else if enableWiki {
		if intent == stationAIIntentSmallTalk {
			log.Printf("[AI][CHAT] mode=stream wiki skipped for smalltalk intent")
		} else if !plan.NeedWiki {
			log.Printf("[AI][CHAT] mode=stream wiki skipped by planner intent=%s", intent)
		}
	}
	if useWeb {
		ws, ww := stationAIWebSnippets(r.Context(), req.Locale, req.UserMessage, intent)
		webSnippets = ws
		warnings = append(warnings, ww...)
	} else if enableWeb {
		log.Printf("[AI][CHAT] mode=stream web skipped for smalltalk intent")
	}
	knowledgeBlock := buildStationAIKnowledgeBlock(req.Locale, wikiSnippets, webSnippets)
	agentBlock := buildStationAIAgentBlock(req.Locale, plan, contextForPrompt, wikiSnippets, webSnippets)

	systemPrompt := stationAISystemPrompt(req.Locale, req.AssistantName, plan)
	userPrompt := stationAIUserPrompt(req.Locale, req.UserMessage, contextJSON, plan)
	if caveatBlock := stationAIPreflightCaveatBlock(req.Locale, preflight); caveatBlock != "" {
		userPrompt += "\n\n" + caveatBlock
	}
	if agentBlock != "" {
		userPrompt += "\n\n" + agentBlock
	}
	if knowledgeBlock != "" {
		userPrompt += "\n\n" + knowledgeBlock
	}
	messages := buildStationAIMessages(systemPrompt, req.History, userPrompt)
	promptTokensEst := estimateTokensFromText(systemPrompt) + estimateTokensFromText(userPrompt)
	for _, msg := range req.History {
		promptTokensEst += estimateTokensFromText(msg.Content)
	}

	if !writeMsg(map[string]interface{}{
		"type":              "progress",
		"message":           sendMsg,
		"progress_pct":      20,
		"prompt_tokens_est": promptTokensEst,
		"total_tokens_est":  promptTokensEst,
	}) {
		return
	}

	payload := map[string]interface{}{
		"model":       req.Model,
		"temperature": req.Temperature,
		"max_tokens":  req.MaxTokens,
		"stream":      true,
		"messages":    messages,
	}
	// Not every OpenAI-compatible server accepts stream_options; some reject the whole
	// request over it. Local providers fall back to the token estimates instead.
	if target.Spec.SendStreamUsage {
		payload["stream_options"] = map[string]bool{"include_usage": true}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		writeErr("failed to encode ai request")
		return
	}

	httpReq, err := http.NewRequestWithContext(
		r.Context(),
		http.MethodPost,
		target.ChatURL,
		bytes.NewReader(body),
	)
	if err != nil {
		writeErr("failed to create ai request")
		return
	}
	stationAIApplyProviderHeaders(httpReq, target, "EVE Flipper Station AI")

	client := stationAIHTTPClient(target, stationAIStreamHTTPTimeout)
	resp, err := client.Do(httpReq)
	if err != nil {
		writeErr("ai provider request failed: " + err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		rawResp, readErr := readBodyWithLimit(resp.Body, stationAIProviderErrorMaxBodyBytes)
		if readErr != nil {
			writeErr("ai provider error")
			return
		}
		errMsg := "ai provider error"
		var errBody struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(rawResp, &errBody) == nil && strings.TrimSpace(errBody.Error.Message) != "" {
			errMsg = strings.TrimSpace(errBody.Error.Message)
		}
		writeErr(errMsg)
		return
	}

	if !writeMsg(map[string]interface{}{
		"type":         "progress",
		"message":      streamMsg,
		"progress_pct": 35,
	}) {
		return
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 128*1024), 8*1024*1024)
	var eventData strings.Builder
	var answerBuilder strings.Builder
	answerRuneCount := 0
	providerModel := req.Model
	providerID := ""
	usagePrompt := 0
	usageCompletion := 0
	usageTotal := 0

	processEvent := func(raw string) (done bool, fatal bool) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return false, false
		}
		if raw == "[DONE]" {
			return true, false
		}

		var chunk struct {
			ID      string `json:"id"`
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content json.RawMessage `json:"content"`
				} `json:"delta"`
				Message struct {
					Content json.RawMessage `json:"content"`
				} `json:"message"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
				TotalTokens      int `json:"total_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(raw), &chunk); err != nil {
			// Ignore malformed partial event and keep stream alive.
			return false, false
		}

		if strings.TrimSpace(chunk.ID) != "" {
			providerID = strings.TrimSpace(chunk.ID)
		}
		if strings.TrimSpace(chunk.Model) != "" {
			providerModel = strings.TrimSpace(chunk.Model)
		}

		for _, choice := range chunk.Choices {
			delta := extractAIDelta(choice.Delta.Content)
			if delta == "" {
				delta = extractAIDelta(choice.Message.Content)
			}
			if delta == "" {
				continue
			}
			answerBuilder.WriteString(delta)
			answerRuneCount += utf8.RuneCountInString(delta)

			completionTokensEst := estimateTokensFromRuneCount(answerRuneCount)
			totalTokensEst := promptTokensEst + completionTokensEst
			denom := req.MaxTokens
			if denom < 500 {
				denom = 500
			}
			if denom > 6000 {
				denom = 6000
			}
			progressPct := 45 + int(float64(completionTokensEst)*45.0/float64(denom))
			if progressPct > 90 {
				progressPct = 90
			}

			if !writeMsg(map[string]interface{}{
				"type":                  "delta",
				"delta":                 delta,
				"progress_pct":          progressPct,
				"completion_tokens_est": completionTokensEst,
				"total_tokens_est":      totalTokensEst,
			}) {
				return false, true
			}
		}

		if chunk.Usage != nil && chunk.Usage.TotalTokens > 0 {
			usagePrompt = chunk.Usage.PromptTokens
			usageCompletion = chunk.Usage.CompletionTokens
			usageTotal = chunk.Usage.TotalTokens
			if !writeMsg(map[string]interface{}{
				"type":              "usage",
				"prompt_tokens":     usagePrompt,
				"completion_tokens": usageCompletion,
				"total_tokens":      usageTotal,
				"progress_pct":      96,
			}) {
				return false, true
			}
		}

		return false, false
	}

	stop := false
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			done, fatal := processEvent(eventData.String())
			eventData.Reset()
			if fatal {
				return
			}
			if done {
				stop = true
				break
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if eventData.Len() > 0 {
				eventData.WriteByte('\n')
			}
			eventData.WriteString(data)
		}
	}
	if !stop && eventData.Len() > 0 {
		_, fatal := processEvent(eventData.String())
		if fatal {
			return
		}
	}
	if err := scanner.Err(); err != nil {
		log.Printf("[AI][CHAT] mode=stream read_error=%v", err)
		writeErr("failed to read ai stream: " + err.Error())
		return
	}

	answer := strings.TrimSpace(answerBuilder.String())
	if answer == "" {
		writeErr("empty ai answer")
		return
	}
	if valid, issue := stationAIValidateAnswer(answer, intent); !valid {
		warnings = append(warnings, "server validation requested retry: "+issue)
		_ = writeMsg(map[string]interface{}{
			"type":         "progress",
			"message":      retryMsg,
			"progress_pct": 94,
		})
		retryMessages := make([]map[string]string, 0, len(messages)+2)
		retryMessages = append(retryMessages, messages...)
		retryMessages = append(retryMessages,
			map[string]string{"role": "assistant", "content": answer},
			map[string]string{"role": "user", "content": stationAIRetryCorrectionPrompt(req.Locale, issue)},
		)
		retryReply, retryErr := s.stationAIProviderChatOnce(r.Context(), req, target, retryMessages)
		if retryErr != nil {
			warnings = append(warnings, "retry failed: "+retryErr.Error())
		} else if validRetry, retryIssue := stationAIValidateAnswer(retryReply.Answer, intent); validRetry {
			answer = retryReply.Answer
			if strings.TrimSpace(retryReply.Model) != "" {
				providerModel = retryReply.Model
			}
			if strings.TrimSpace(retryReply.ProviderID) != "" {
				providerID = retryReply.ProviderID
			}
			if p, c, t := stationAIUsageTokenInts(retryReply.Usage); t > 0 {
				usagePrompt = p
				usageCompletion = c
				usageTotal = t
			}
		} else {
			warnings = append(warnings, "retry rejected: "+retryIssue)
		}
	}

	result := map[string]interface{}{
		"type":          "result",
		"answer":        answer,
		"provider":      req.Provider,
		"model":         providerModel,
		"assistant":     req.AssistantName,
		"intent":        string(intent),
		"pipeline":      pipeline,
		"warnings":      warnings,
		"provider_id":   providerID,
		"progress_pct":  100,
		"progress_text": doneMsg,
	}
	if usageTotal > 0 {
		result["usage"] = map[string]int{
			"prompt_tokens":     usagePrompt,
			"completion_tokens": usageCompletion,
			"total_tokens":      usageTotal,
		}
	}

	_ = writeMsg(result)
	log.Printf(
		"[AI][CHAT] mode=stream done intent=%s wiki_snippets=%d web_snippets=%d warnings=%d provider_model=%s",
		intent,
		len(wikiSnippets),
		len(webSnippets),
		len(warnings),
		providerModel,
	)
}

func stationAIIntentPolicy(locale string, plan stationAIPlannerPlan) string {
	var intentPolicy string
	if locale == "ru" {
		switch plan.Intent {
		case stationAIIntentSmallTalk:
			intentPolicy = "Режим smalltalk: ответь коротко (1-3 предложения), естественно и по теме. Не давай торговые рекомендации, пока пользователь прямо не запросит анализ/действия."
		case stationAIIntentTrading:
			intentPolicy = "Режим trading_analysis: дай прикладной ответ по скану. Формат: 1) Рекомендация 2) Почему 3) Риски 4) Следующие действия/фильтры. Опирайся только на данные контекста."
		case stationAIIntentProduct:
			intentPolicy = "Режим product_help: объясняй функциональность проекта и workflow. Если используешь wiki/web контекст, добавляй ссылки в формате [WIKI N]/[WEB N]."
		case stationAIIntentDebug:
			intentPolicy = "Режим debug_support: сначала краткий диагноз, затем проверочные шаги и предложенный фикс. Не придумывай факты, явно указывай неопределенность."
		case stationAIIntentResearch:
			intentPolicy = "Режим web_research: суммируй только подтвержденные внешние факты, добавляй источники [WEB N], отделяй факты от предположений."
		default:
			intentPolicy = "Режим general: ответь по запросу пользователя без навязанных торговых рекомендаций. Если пользователь захочет анализ скана, предложи перейти к нему."
		}
		switch plan.ResponseMode {
		case "short":
			intentPolicy += " Ответ должен быть кратким."
		case "structured":
			intentPolicy += " Сохраняй структурированный формат и конкретные шаги."
		case "diagnostic":
			intentPolicy += " Делай акцент на проверках, гипотезах и воспроизводимости."
		}
		return intentPolicy
	}

	switch plan.Intent {
	case stationAIIntentSmallTalk:
		intentPolicy = "smalltalk mode: reply naturally in 1-3 short sentences. Do not provide trading recommendations unless explicitly asked for scan/trade analysis."
	case stationAIIntentTrading:
		intentPolicy = "trading_analysis mode: provide actionable scan guidance. Format: 1) Recommendation 2) Why 3) Risk check 4) Next actions/filters. Use only supplied data. If user explicitly asks for a full list of scan settings/parameters, prioritize exhaustive scan_snapshot field enumeration (standard + advanced) over the short recommendation template."
	case stationAIIntentProduct:
		intentPolicy = "product_help mode: explain product features/workflow. When using wiki/web context, cite sources as [WIKI N]/[WEB N]."
	case stationAIIntentDebug:
		intentPolicy = "debug_support mode: provide concise diagnosis first, then checks and fix steps. Never invent facts; call out uncertainty explicitly."
	case stationAIIntentResearch:
		intentPolicy = "web_research mode: summarize only grounded external findings, cite [WEB N], separate facts from inferences."
	default:
		intentPolicy = "general mode: answer user intent directly without unsolicited trade advice. Offer scan analysis only when user asks for it."
	}
	switch plan.ResponseMode {
	case "short":
		intentPolicy += " Keep the answer compact."
	case "structured":
		intentPolicy += " Keep the answer structured with explicit steps."
	case "diagnostic":
		intentPolicy += " Focus on diagnosis, checks, and reproducible fixes."
	}
	return intentPolicy
}

func stationAIRequestsFullScanSettings(userMessage string) bool {
	msg := strings.TrimSpace(strings.ToLower(userMessage))
	if msg == "" {
		return false
	}

	fullTerms := []string{
		"full list", "complete list", "all fields", "every field", "all parameters", "full snapshot",
		"полный список", "полный перечень", "все поля", "все параметры", "весь список",
	}
	settingsTerms := []string{
		"scan settings", "scan parameters", "scan params", "settings", "parameters", "params", "scan snapshot",
		"настрой", "параметр", "поля", "адванс", "advanced", "обычн", "стандарт",
	}
	explicitPhrases := []string{
		"list all scan parameters",
		"show all scan settings",
		"give me full scan settings",
		"перечисли все настройки скан",
		"перечисли все параметры скан",
		"дай полный список настроек скан",
		"полный список настроек скан",
	}

	if containsAnyLower(msg, explicitPhrases) {
		return true
	}
	return containsAnyLower(msg, fullTerms) && containsAnyLower(msg, settingsTerms)
}

func stationAISystemPrompt(locale, assistantName string, plan stationAIPlannerPlan) string {
	policy := stationAIIntentPolicy(locale, plan)
	agents := "none"
	if len(plan.Agents) > 0 {
		agents = strings.Join(plan.Agents, ", ")
	}
	if locale == "ru" {
		return fmt.Sprintf(
			"Ты %s, AI-ассистент проекта EVE Flipper. "+
				"Ты работаешь во втором шаге пайплайна после planner-а. "+
				"Используй только предоставленные данные (контекст таба/скана, runtime-контекст аккаунта, заметки агентного пайплайна, проектная документация, wiki/web snippets). "+
				"Разделяй типы данных: runtime-данные таба/скана и runtime-контекст аккаунта — для чисел и текущего состояния, wiki/web — только для описания механик продукта. "+
				"Если утверждение основано на wiki/web, обязательно ссылайся на конкретный источник [WIKI N]/[WEB N]. "+
				"Перед тем как писать, что 'в документации нет информации', проверь все переданные wiki-snippets: если релевантный факт уже есть в них, используй его и не заявляй о пробеле. "+
				"Не выдумывай цены, объемы, ID и внешние факты. Если данных недостаточно — скажи прямо. "+
				"Подстраивайся под тон пользователя и поддерживай язык запроса. "+
				"Активные агенты planner-а: %s. "+
				"%s",
			assistantName,
			agents,
			policy,
		)
	}
	return fmt.Sprintf(
		"You are %s, the EVE Flipper project copilot. "+
			"You run as executor step after a planner pass. "+
			"Use only supplied data (tab/scan context, account runtime context, agent pipeline notes, project docs, wiki/web snippets). "+
			"Strictly separate data domains: runtime tab/scan context and account runtime context are for live numbers/state, wiki/web snippets are for product mechanics only. "+
			"If a statement comes from wiki/web, cite the exact source as [WIKI N]/[WEB N]. "+
			"Before claiming 'the documentation does not specify', verify all provided wiki snippets; if a relevant fact is present, use it and do not claim a gap. "+
			"Never invent prices, volumes, IDs, or external facts. If context is insufficient, state that clearly. "+
			"Adapt to the user's tone and language. "+
			"Planner-selected agents: %s. "+
			"%s",
		assistantName,
		agents,
		policy,
	)
}

func stationAIUserPrompt(locale, userMessage string, contextJSON []byte, plan stationAIPlannerPlan) string {
	agents := "none"
	if len(plan.Agents) > 0 {
		agents = strings.Join(plan.Agents, ", ")
	}
	fullSettingsRequest := stationAIRequestsFullScanSettings(userMessage)
	if locale == "ru" {
		extra := ""
		if fullSettingsRequest {
			extra = "\n\nПользователь явно просит полный список параметров сканирования. " +
				"В ответе выведи исчерпывающий инвентарь ВСЕХ полей объекта scan_snapshot из JSON выше " +
				"(обычные + advanced) и их текущие значения. " +
				"Форматируй построчно как field_name: value. Ничего не пропускай, даже если значение 0/false/пусто."
		}
		return fmt.Sprintf(
			"Planner plan:\nintent=%s\ncontext_level=%s\nresponse_mode=%s\nagents=%s\nneed_wiki=%t\nneed_web=%t\n\n"+
				"Вопрос пользователя:\n%s\n\n"+
				"Контекст текущего таба/скана (JSON):\n%s\n\n"+
				"Ответь на русском языке, дай прямой практический ответ строго на основе переданного контекста.%s",
			string(plan.Intent),
			plan.ContextLevel,
			plan.ResponseMode,
			agents,
			plan.NeedWiki,
			plan.NeedWeb,
			userMessage,
			string(contextJSON),
			extra,
		)
	}
	extra := ""
	if fullSettingsRequest {
		extra = "\n\nThe user explicitly asked for a full scan settings list. " +
			"Output a complete inventory of ALL fields from the scan_snapshot object in the JSON above " +
			"(standard + advanced) with current values. " +
			"Use one field per line as field_name: value. Do not omit fields, even when values are 0/false/empty."
	}
	return fmt.Sprintf(
		"Planner plan:\nintent=%s\ncontext_level=%s\nresponse_mode=%s\nagents=%s\nneed_wiki=%t\nneed_web=%t\n\n"+
			"User question:\n%s\n\n"+
			"Current tab/scan context (JSON):\n%s\n\n"+
			"Answer in English with a direct practical response grounded in the provided context.%s",
		string(plan.Intent),
		plan.ContextLevel,
		plan.ResponseMode,
		agents,
		plan.NeedWiki,
		plan.NeedWeb,
		userMessage,
		string(contextJSON),
		extra,
	)
}

func extractAIContent(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var asString string
	if err := json.Unmarshal(raw, &asString); err == nil {
		return strings.TrimSpace(asString)
	}

	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err == nil {
		var b strings.Builder
		for _, p := range parts {
			if strings.TrimSpace(p.Text) == "" {
				continue
			}
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(p.Text)
		}
		return strings.TrimSpace(b.String())
	}
	return strings.TrimSpace(string(raw))
}

func extractAIDelta(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var asString string
	if err := json.Unmarshal(raw, &asString); err == nil {
		return asString
	}

	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err == nil {
		var b strings.Builder
		for _, p := range parts {
			if p.Text == "" {
				continue
			}
			b.WriteString(p.Text)
		}
		return b.String()
	}
	return ""
}

func (s *Server) handleAuthLedger(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, true)
	if err != nil {
		if strings.Contains(err.Error(), "not logged in") {
			writeError(w, 401, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}

	days := 90
	if v := r.URL.Query().Get("days"); v != "" {
		if n, parseErr := strconv.Atoi(v); parseErr == nil && n > 0 && n <= 365 {
			days = n
		}
	}
	salesTax := baseSalesTaxPercent
	if cfg := s.loadConfigForUser(userID); cfg != nil {
		salesTax = cfg.SalesTaxPercent
	}
	if v := r.URL.Query().Get("sales_tax"); v != "" {
		if f, parseErr := strconv.ParseFloat(v, 64); parseErr == nil && f >= 0 && f <= 100 {
			salesTax = f
		}
	}
	brokerFee := 1.0
	if v := r.URL.Query().Get("broker_fee"); v != "" {
		if f, parseErr := strconv.ParseFloat(v, 64); parseErr == nil && f >= 0 && f <= 100 {
			brokerFee = f
		}
	}

	var journal []esi.WalletJournalEntry
	var txns []esi.WalletTransaction
	var liveJournal []esi.WalletJournalEntry
	var liveTxns []esi.WalletTransaction
	var orders []esi.CharacterOrder
	var assets []esi.CharacterAsset
	var walletISK float64
	var warnings []string
	var characterIDs []int64
	successfulSessions := 0
	txnFetchFailed := false
	journalFetchFailed := false

	fetchTxns := func(sess *auth.Session, token string) ([]esi.WalletTransaction, error) {
		if cached, ok := s.getWalletTxnCache(sess.CharacterID); ok {
			s.enrichWalletTransactionTypeNames(cached)
			return cached, nil
		}
		freshTxns, fetchErr := s.esi.GetWalletTransactions(sess.CharacterID, token)
		if fetchErr != nil {
			return nil, fetchErr
		}
		s.enrichWalletTransactionTypeNames(freshTxns)
		s.setWalletTxnCache(sess.CharacterID, freshTxns)
		return freshTxns, nil
	}

	for _, sess := range selectedSessions {
		characterIDs = append(characterIDs, sess.CharacterID)
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			log.Printf("[AUTH] Ledger token error (%s): %v", sess.CharacterName, tokenErr)
			if !allScope {
				writeError(w, 401, tokenErr.Error())
				return
			}
			warnings = append(warnings, fmt.Sprintf("%s: auth token unavailable", sess.CharacterName))
			continue
		}
		successfulSessions++

		if balance, fetchErr := s.esi.GetWalletBalance(sess.CharacterID, token); fetchErr == nil {
			walletISK += balance
			if s.db != nil {
				if archiveErr := s.db.UpdateWalletArchiveBalance(userID, sess.CharacterID, balance); archiveErr != nil {
					log.Printf("[AUTH] Ledger archive wallet balance error (%s): %v", sess.CharacterName, archiveErr)
					warnings = append(warnings, fmt.Sprintf("%s: wallet balance archive failed", sess.CharacterName))
				}
			}
		} else {
			log.Printf("[AUTH] Ledger wallet error (%s): %v", sess.CharacterName, fetchErr)
			warnings = append(warnings, fmt.Sprintf("%s: wallet balance unavailable", sess.CharacterName))
		}

		if part, fetchErr := s.esi.GetWalletJournal(sess.CharacterID, token); fetchErr == nil {
			liveJournal = append(liveJournal, part...)
			if s.db != nil {
				if _, archiveErr := s.db.UpsertWalletJournalForUser(userID, sess.CharacterID, part); archiveErr != nil {
					log.Printf("[AUTH] Ledger journal archive error (%s): %v", sess.CharacterName, archiveErr)
					warnings = append(warnings, fmt.Sprintf("%s: wallet journal archive failed", sess.CharacterName))
				}
			}
		} else {
			journalFetchFailed = true
			log.Printf("[AUTH] Ledger journal error (%s): %v", sess.CharacterName, fetchErr)
			warnings = append(warnings, fmt.Sprintf("%s: wallet journal unavailable", sess.CharacterName))
		}

		if part, fetchErr := fetchTxns(sess, token); fetchErr == nil {
			liveTxns = append(liveTxns, part...)
			if s.db != nil {
				if _, archiveErr := s.db.UpsertWalletTransactionsForUser(userID, sess.CharacterID, part); archiveErr != nil {
					log.Printf("[AUTH] Ledger transaction archive error (%s): %v", sess.CharacterName, archiveErr)
					warnings = append(warnings, fmt.Sprintf("%s: market transaction archive failed", sess.CharacterName))
				}
			}
		} else {
			txnFetchFailed = true
			log.Printf("[AUTH] Ledger transactions error (%s): %v", sess.CharacterName, fetchErr)
			warnings = append(warnings, fmt.Sprintf("%s: market transactions unavailable", sess.CharacterName))
		}

		if part, fetchErr := s.esi.GetCharacterOrders(sess.CharacterID, token); fetchErr == nil {
			orders = append(orders, part...)
		} else {
			log.Printf("[AUTH] Ledger orders error (%s): %v", sess.CharacterName, fetchErr)
			warnings = append(warnings, fmt.Sprintf("%s: active orders unavailable", sess.CharacterName))
		}

		if part, fetchErr := s.esi.GetCharacterAssets(sess.CharacterID, token); fetchErr == nil {
			assets = append(assets, part...)
		} else {
			log.Printf("[AUTH] Ledger assets error (%s): %v", sess.CharacterName, fetchErr)
			warnings = append(warnings, fmt.Sprintf("%s: assets unavailable", sess.CharacterName))
		}
	}
	if successfulSessions == 0 {
		writeError(w, 401, "failed to fetch character data")
		return
	}

	var archiveStats db.WalletArchiveStats
	journalSince := time.Now().UTC().AddDate(0, 0, -(days - 1))
	if s.db != nil {
		var archiveStatsErr error
		archiveStats, archiveStatsErr = s.db.GetWalletArchiveStats(userID, characterIDs)
		if archiveStatsErr != nil {
			log.Printf("[AUTH] Ledger archive stats error: %v", archiveStatsErr)
			warnings = append(warnings, "wallet archive stats unavailable")
		}

		if archivedJournal, archiveErr := s.db.ListArchivedWalletJournal(userID, characterIDs, journalSince, 50000); archiveErr == nil {
			if len(archivedJournal) > 0 {
				journal = archivedJournal
			}
		} else {
			log.Printf("[AUTH] Ledger journal archive read error: %v", archiveErr)
			warnings = append(warnings, "wallet journal archive read failed; using live ESI rows only")
		}
	}
	if len(journal) == 0 {
		journal = liveJournal
	}

	if s.db != nil {
		if archivedTxns, archiveErr := s.db.ListArchivedWalletTransactions(userID, characterIDs, time.Time{}, 100000); archiveErr == nil {
			if len(archivedTxns) > 0 {
				s.enrichWalletTransactionTypeNames(archivedTxns)
				txns = archivedTxns
			}
		} else {
			log.Printf("[AUTH] Ledger transaction archive read error: %v", archiveErr)
			warnings = append(warnings, "wallet transaction archive read failed; using live ESI rows only")
		}
	}
	if len(txns) == 0 {
		txns = liveTxns
	}

	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData != nil {
		locationIDs := make(map[int64]bool)
		for _, o := range orders {
			locationIDs[o.LocationID] = true
		}
		for _, t := range txns {
			locationIDs[t.LocationID] = true
		}
		for _, a := range assets {
			locationIDs[a.LocationID] = true
		}
		s.esi.PrefetchStationNames(locationIDs)

		for i := range orders {
			if t, ok := sdeData.Types[orders[i].TypeID]; ok {
				orders[i].TypeName = t.Name
			}
			orders[i].LocationName = s.esi.StationName(orders[i].LocationID)
		}
		for i := range txns {
			if t, ok := sdeData.Types[txns[i].TypeID]; ok {
				txns[i].TypeName = t.Name
			}
			txns[i].LocationName = s.esi.StationName(txns[i].LocationID)
		}
		for i := range assets {
			if t, ok := sdeData.Types[assets[i].TypeID]; ok {
				assets[i].TypeName = t.Name
			}
			assets[i].LocationName = s.esi.StationName(assets[i].LocationID)
		}
	}

	adjustedPrices := map[int32]float64{}
	var priceCache *esi.IndustryCache
	if s.industryAnalyzer.Load() != nil && s.industryAnalyzer.Load().IndustryCache != nil {
		priceCache = s.industryAnalyzer.Load().IndustryCache
	} else {
		priceCache = esi.NewIndustryCache()
	}
	if prices, priceErr := s.esi.GetAllAdjustedPrices(priceCache); priceErr == nil {
		adjustedPrices = prices
	} else {
		log.Printf("[AUTH] Ledger adjusted price error: %v", priceErr)
		warnings = append(warnings, "adjusted prices unavailable; inventory MTM is partial")
	}

	result := engine.ComputeEveLedgerDashboard(journal, txns, orders, assets, adjustedPrices, walletISK, engine.EveLedgerOptions{
		LookbackDays:     days,
		SalesTaxPercent:  salesTax,
		BrokerFeePercent: brokerFee,
		LedgerLimit:      500,
	})
	archiveFallbackUsed := (txnFetchFailed && archiveStats.TransactionRows > 0 && len(txns) > len(liveTxns)) ||
		(journalFetchFailed && archiveStats.JournalRows > 0 && len(journal) > len(liveJournal))
	result.Archive = buildEveLedgerArchiveInfo(archiveStats, len(liveTxns), len(liveJournal), len(txns), len(journal), archiveFallbackUsed)
	result.Archive.Enabled = s.db != nil
	result.Warnings = append(result.Warnings, warnings...)
	writeJSON(w, result)
}

func buildEveLedgerArchiveInfo(stats db.WalletArchiveStats, liveTxns int, liveJournal int, usedTxns int, usedJournal int, archiveFallbackUsed bool) engine.EveLedgerArchiveInfo {
	source := "empty"
	usingArchive := stats.TransactionRows > 0 || stats.JournalRows > 0
	usingLive := liveTxns > 0 || liveJournal > 0
	switch {
	case usingArchive && usingLive:
		source = "live+archive"
	case usingArchive:
		source = "archive"
	case usingLive:
		source = "live"
	}
	info := engine.EveLedgerArchiveInfo{
		Enabled:                 true,
		Source:                  source,
		Characters:              stats.Characters,
		TransactionRows:         stats.TransactionRows,
		JournalRows:             stats.JournalRows,
		TransactionTurnoverISK:  stats.TransactionTurnoverISK,
		LiveTransactionRows:     liveTxns,
		LiveJournalRows:         liveJournal,
		OldestTransactionDate:   stats.OldestTransactionDate,
		NewestTransactionDate:   stats.NewestTransactionDate,
		OldestJournalDate:       stats.OldestJournalDate,
		NewestJournalDate:       stats.NewestJournalDate,
		LastTransactionSync:     stats.LastTransactionSync,
		LastJournalSync:         stats.LastJournalSync,
		TransactionLimitHit:     stats.TransactionLimitHit,
		JournalLimitHit:         stats.JournalLimitHit,
		ArchiveTransactionLimit: stats.ArchiveTransactionLimit,
		ArchiveJournalLimit:     stats.ArchiveJournalLimit,
		UsingArchive:            usingArchive && (usedTxns > liveTxns || usedJournal > liveJournal || !usingLive),
		UsingLive:               usingLive,
		ArchiveFallbackUsed:     archiveFallbackUsed && usingArchive,
	}
	info.ArchiveCoverageDays = walletArchiveCoverageDays(stats)
	return info
}

func walletArchiveCoverageDays(stats db.WalletArchiveStats) float64 {
	oldest := stats.OldestTransactionDate
	newest := stats.NewestTransactionDate
	if oldest == "" || newest == "" {
		oldest = stats.OldestJournalDate
		newest = stats.NewestJournalDate
	}
	if oldest == "" || newest == "" {
		return 0
	}
	start, errStart := time.Parse(time.RFC3339, oldest)
	end, errEnd := time.Parse(time.RFC3339, newest)
	if errStart != nil || errEnd != nil || end.Before(start) {
		return 0
	}
	return end.Sub(start).Hours()/24 + 1
}

func characterIDsForSessions(sessions []*auth.Session) []int64 {
	ids := make([]int64, 0, len(sessions))
	seen := make(map[int64]bool, len(sessions))
	for _, sess := range sessions {
		if sess == nil || sess.CharacterID <= 0 || seen[sess.CharacterID] {
			continue
		}
		seen[sess.CharacterID] = true
		ids = append(ids, sess.CharacterID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (s *Server) handleAuthPortfolio(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, true)
	if err != nil {
		if strings.Contains(err.Error(), "not logged in") {
			writeError(w, 401, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}

	daysStr := r.URL.Query().Get("days")
	days := 30
	if daysStr != "" {
		if d, err := strconv.Atoi(daysStr); err == nil && d > 0 && d <= 365 {
			days = d
		}
	}
	salesTax := baseSalesTaxPercent
	if cfg := s.loadConfigForUser(userID); cfg != nil {
		salesTax = cfg.SalesTaxPercent
	}
	if v := r.URL.Query().Get("sales_tax"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 && f <= 100 {
			salesTax = f
		}
	}
	brokerFee := 1.0
	if v := r.URL.Query().Get("broker_fee"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 && f <= 100 {
			brokerFee = f
		}
	}
	ledgerLimit := 500
	if v := r.URL.Query().Get("ledger_limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 5000 {
			ledgerLimit = n
		}
	}

	fetchTxns := func(sess *auth.Session) ([]esi.WalletTransaction, error) {
		if cached, ok := s.getWalletTxnCache(sess.CharacterID); ok {
			s.enrichWalletTransactionTypeNames(cached)
			return cached, nil
		}
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			return nil, tokenErr
		}
		freshTxns, fetchErr := s.esi.GetWalletTransactions(sess.CharacterID, token)
		if fetchErr != nil {
			return nil, fetchErr
		}
		s.enrichWalletTransactionTypeNames(freshTxns)
		if s.db != nil {
			if _, archiveErr := s.db.UpsertWalletTransactionsForUser(userID, sess.CharacterID, freshTxns); archiveErr != nil {
				log.Printf("[AUTH] Portfolio transaction archive error (%s): %v", sess.CharacterName, archiveErr)
			}
		}
		s.setWalletTxnCache(sess.CharacterID, freshTxns)
		return freshTxns, nil
	}

	var txns []esi.WalletTransaction
	var orders []esi.CharacterOrder
	successfulFetches := 0
	txnFetchErrors := make([]string, 0, len(selectedSessions))
	for _, sess := range selectedSessions {
		part, fetchErr := fetchTxns(sess)
		if fetchErr != nil {
			log.Printf("[AUTH] Portfolio txns error (%s): %v", sess.CharacterName, fetchErr)
			txnFetchErrors = append(txnFetchErrors, fmt.Sprintf("%s: %v", sess.CharacterName, fetchErr))
			continue
		}
		successfulFetches++
		txns = append(txns, part...)
	}
	for _, sess := range selectedSessions {
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			log.Printf("[AUTH] Portfolio order token error (%s): %v", sess.CharacterName, tokenErr)
			continue
		}
		part, orderErr := s.esi.GetCharacterOrders(sess.CharacterID, token)
		if orderErr != nil {
			log.Printf("[AUTH] Portfolio orders error (%s): %v", sess.CharacterName, orderErr)
			continue
		}
		orders = append(orders, part...)
	}
	if s.db != nil {
		if archivedTxns, archiveErr := s.db.ListArchivedWalletTransactions(userID, characterIDsForSessions(selectedSessions), time.Time{}, 100000); archiveErr == nil && len(archivedTxns) > len(txns) {
			if successfulFetches == 0 && len(txnFetchErrors) > 0 {
				log.Printf("[AUTH] Portfolio using archived transactions after live fetch failure: %s", strings.Join(txnFetchErrors, "; "))
			}
			s.enrichWalletTransactionTypeNames(archivedTxns)
			txns = archivedTxns
		} else if archiveErr != nil {
			log.Printf("[AUTH] Portfolio transaction archive read error: %v", archiveErr)
		}
	}
	if successfulFetches == 0 && len(txns) == 0 && len(selectedSessions) > 0 {
		if len(txnFetchErrors) > 0 {
			writeError(w, 500, "failed to fetch transactions: "+strings.Join(txnFetchErrors, "; "))
		} else if allScope {
			writeError(w, 500, "failed to fetch transactions for selected characters")
		} else {
			writeError(w, 500, "failed to fetch transactions")
		}
		return
	}

	pnlOpts := engine.PortfolioPnLOptions{
		LookbackDays:         days,
		SalesTaxPercent:      salesTax,
		BrokerFeePercent:     brokerFee,
		LedgerLimit:          ledgerLimit,
		IncludeUnmatchedSell: false, // strict realized mode for API
	}

	// Compute through the trade-journal engine, which sees industry jobs and
	// corp wallets as well as buys and sells, then project it into this
	// endpoint's shape. The fetch above still runs: it refreshes the archive
	// the journal reads from.
	//
	// The transaction-only engine remains the answer when there is no
	// database — with no archive there is nothing richer to compute from, so
	// the two cannot disagree.
	var result *engine.PortfolioPnL
	if s.db != nil {
		var sessionCharID int64
		if len(selectedSessions) > 0 {
			sessionCharID = selectedSessions[0].CharacterID
		}
		filter := positionScopeFilter(characterID, allScope, sessionCharID)
		since := time.Now().UTC().AddDate(0, 0, -days)
		journal, jErr := s.loadTradeJournalResultFor(userID, filter, since, engine.FIFOModeStrictDate, journalFeeRates{})
		if jErr != nil {
			log.Printf("[AUTH] Portfolio journal compute: %v", jErr)
		} else if journal != nil {
			result = journal.ToPortfolioPnL(pnlOpts, "")
		}
	}
	if result == nil {
		result = engine.ComputePortfolioPnLWithOptions(txns, pnlOpts)
	}

	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData != nil {
		for i := range orders {
			if t, ok := sdeData.Types[orders[i].TypeID]; ok {
				orders[i].TypeName = t.Name
			}
			orders[i].LocationName = s.esi.StationName(orders[i].LocationID)
		}
	}
	result.SlotEfficiency = engine.ComputePortfolioSlotEfficiency(result, orders)
	writeJSON(w, result)
}

func (s *Server) handleAuthPortfolioOptimize(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, true)
	if err != nil {
		if strings.Contains(err.Error(), "not logged in") {
			writeError(w, 401, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}

	daysStr := r.URL.Query().Get("days")
	days := 90
	if daysStr != "" {
		if d, err := strconv.Atoi(daysStr); err == nil && d > 0 && d <= 365 {
			days = d
		}
	}

	fetchTxns := func(sess *auth.Session) ([]esi.WalletTransaction, error) {
		if cached, ok := s.getWalletTxnCache(sess.CharacterID); ok {
			s.enrichWalletTransactionTypeNames(cached)
			return cached, nil
		}
		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			return nil, tokenErr
		}
		freshTxns, fetchErr := s.esi.GetWalletTransactions(sess.CharacterID, token)
		if fetchErr != nil {
			return nil, fetchErr
		}
		s.enrichWalletTransactionTypeNames(freshTxns)
		if s.db != nil {
			if _, archiveErr := s.db.UpsertWalletTransactionsForUser(userID, sess.CharacterID, freshTxns); archiveErr != nil {
				log.Printf("[AUTH] Optimizer transaction archive error (%s): %v", sess.CharacterName, archiveErr)
			}
		}
		s.setWalletTxnCache(sess.CharacterID, freshTxns)
		return freshTxns, nil
	}

	var txns []esi.WalletTransaction
	var orders []esi.CharacterOrder
	var assets []esi.CharacterAsset
	var walletISK float64
	var warnings []string
	txnFetchErrors := make([]string, 0, len(selectedSessions))
	assetSnapshotComplete := len(selectedSessions) > 0
	for _, sess := range selectedSessions {
		part, fetchErr := fetchTxns(sess)
		if fetchErr != nil {
			log.Printf("[AUTH] Optimizer txns error (%s): %v", sess.CharacterName, fetchErr)
			txnFetchErrors = append(txnFetchErrors, fmt.Sprintf("%s: %v", sess.CharacterName, fetchErr))
			warnings = append(warnings, fmt.Sprintf("%s: transactions unavailable; using local archive if available", sess.CharacterName))
		} else {
			txns = append(txns, part...)
		}

		token, tokenErr := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if tokenErr != nil {
			warnings = append(warnings, fmt.Sprintf("%s: auth token unavailable for wallet/orders", sess.CharacterName))
			log.Printf("[AUTH] Optimizer token error (%s): %v", sess.CharacterName, tokenErr)
			assetSnapshotComplete = false
			continue
		}
		if balance, balanceErr := s.esi.GetWalletBalance(sess.CharacterID, token); balanceErr == nil {
			walletISK += balance
		} else {
			warnings = append(warnings, fmt.Sprintf("%s: wallet balance unavailable", sess.CharacterName))
			log.Printf("[AUTH] Optimizer wallet error (%s): %v", sess.CharacterName, balanceErr)
		}
		if charOrders, ordersErr := s.esi.GetCharacterOrders(sess.CharacterID, token); ordersErr == nil {
			orders = append(orders, charOrders...)
		} else {
			warnings = append(warnings, fmt.Sprintf("%s: active orders unavailable", sess.CharacterName))
			log.Printf("[AUTH] Optimizer orders error (%s): %v", sess.CharacterName, ordersErr)
		}
		if charAssets, assetsErr := s.esi.GetCharacterAssets(sess.CharacterID, token); assetsErr == nil {
			assets = append(assets, charAssets...)
		} else {
			assetSnapshotComplete = false
			warnings = append(warnings, fmt.Sprintf("%s: assets unavailable", sess.CharacterName))
			log.Printf("[AUTH] Optimizer assets error (%s): %v", sess.CharacterName, assetsErr)
		}
	}
	if s.db != nil {
		if archivedTxns, archiveErr := s.db.ListArchivedWalletTransactions(userID, characterIDsForSessions(selectedSessions), time.Time{}, 100000); archiveErr == nil && len(archivedTxns) > len(txns) {
			if len(txns) == 0 && len(txnFetchErrors) > 0 {
				log.Printf("[AUTH] Optimizer using archived transactions after live fetch failure: %s", strings.Join(txnFetchErrors, "; "))
			}
			s.enrichWalletTransactionTypeNames(archivedTxns)
			txns = archivedTxns
		} else if archiveErr != nil {
			log.Printf("[AUTH] Optimizer transaction archive read error: %v", archiveErr)
		}
	}
	if len(txns) == 0 && len(selectedSessions) > 0 {
		if len(txnFetchErrors) > 0 {
			writeError(w, 500, "failed to fetch transactions: "+strings.Join(txnFetchErrors, "; "))
		} else if allScope {
			writeError(w, 500, "failed to fetch transactions for selected characters")
		} else {
			writeError(w, 500, "failed to fetch transactions")
		}
		return
	}

	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()
	if sdeData != nil {
		for i := range orders {
			if t, ok := sdeData.Types[orders[i].TypeID]; ok {
				orders[i].TypeName = t.Name
			}
			orders[i].LocationName = s.esi.StationName(orders[i].LocationID)
		}
	}
	if !assetSnapshotComplete {
		assets = nil
	}

	result := engine.ComputePortfolioOptimizationWithRuntime(txns, orders, assets, walletISK, days, assetSnapshotComplete)
	if len(warnings) > 0 {
		result.Warnings = append(result.Warnings, warnings...)
		result.Capital.Warnings = append(result.Capital.Warnings, warnings...)
	}
	writeJSON(w, result)
}

// --- Industry Handlers ---

func clampInt(value, minValue, maxValue int) int {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}

func clampInt32(value, minValue, maxValue int32) int32 {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}

func clampFloat64(value, minValue, maxValue float64) float64 {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}

func (s *Server) handleIndustryAnalyze(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TypeID             int32  `json:"type_id"`
		Runs               int32  `json:"runs"`
		ActivityMode       string `json:"activity_mode"`
		MaterialEfficiency int32  `json:"me"`
		TimeEfficiency     int32  `json:"te"`
		SystemName         string `json:"system_name"`
		StationID          int64  `json:"station_id"` // Optional: specific station/structure for price lookup
		// Optional pricing-system decoupling: when set, product/material market
		// prices are read from PricingSystemName's region (falling back to
		// PricingStationID) instead of SystemName's. Lets users build in one
		// system and quote prices from another (e.g. build Botane, sell Jita).
		PricingSystemName string  `json:"pricing_system_name"`
		PricingStationID  int64   `json:"pricing_station_id"`
		FacilityTax       float64 `json:"facility_tax"`
		StructureBonus    float64 `json:"structure_bonus"`
		BrokerFee         float64 `json:"broker_fee"`
		SalesTaxPercent   float64 `json:"sales_tax_percent"`
		// Split-fee overlay — matches backtest / station_trading. Audit P1.3.
		SplitTradeFees       bool    `json:"split_trade_fees"`
		BuyBrokerFeePercent  float64 `json:"buy_broker_fee_percent"`
		SellBrokerFeePercent float64 `json:"sell_broker_fee_percent"`
		BuySalesTaxPercent   float64 `json:"buy_sales_tax_percent"`
		SellSalesTaxPercent  float64 `json:"sell_sales_tax_percent"`
		// Reprocessing sourcing — audit P2.5. IncludeReprocessing=true
		// makes the analyzer consider ore→reprocess as an alternative to
		// direct-buy leaf materials.
		IncludeReprocessing              bool    `json:"include_reprocessing"`
		ReprocessingYield                float64 `json:"reprocessing_yield"`
		ReprocessingBaseStationYield     float64 `json:"reprocessing_base_station_yield"`
		ReprocessingSkillLevel           int32   `json:"reprocessing_skill_level"`
		ReprocessingEfficiencySkillLevel int32   `json:"reprocessing_efficiency_skill_level"`
		SpecificProcessingSkillLevel     int32   `json:"specific_processing_skill_level"`
		ReprocessingImplantYieldBonus    float64 `json:"reprocessing_implant_yield_bonus"`
		ReprocessingStationTaxPercent    float64 `json:"reprocessing_station_tax_percent"`
		// Per-call SCC Surcharge override (percent of EIV). Audit P5.26.
		SCCSurchargePercent float64 `json:"scc_surcharge_percent"`
		MaxDepth            int     `json:"max_depth"`
		OwnBlueprint        *bool   `json:"own_blueprint"` // nil → true (default)
		BlueprintCost       float64 `json:"blueprint_cost"`
		BlueprintIsBPO      bool    `json:"blueprint_is_bpo"`
		InventionChance     float64 `json:"invention_chance"`
		InventionChanceMult float64 `json:"invention_chance_mult"`
		// Character invention skill levels (0-5). Audit P1.2.
		InventionEncryptionLevel  int32   `json:"invention_encryption_level"`
		InventionDatacoreLevel1   int32   `json:"invention_datacore_level_1"`
		InventionDatacoreLevel2   int32   `json:"invention_datacore_level_2"`
		DecryptorCost             float64 `json:"decryptor_cost"`
		DecryptorTypeID           int32   `json:"decryptor_type_id"`
		InventionOutputRuns       int32   `json:"invention_output_runs"`
		BuildMode                 string  `json:"build_mode"`
		SkipReactions             bool    `json:"skip_reactions"`
		StructureRigTypeIDs       []int32 `json:"structure_rig_type_ids"`
		StructureTypeID           int32   `json:"structure_type_id"`
		StructureJobCostReduction float64 `json:"structure_job_cost_reduction"`
		RevenueModel              string  `json:"revenue_model"`
		CostModel                 string  `json:"cost_model"`
		// OwnedBlueprints, when non-empty, opts into per-product ME/TE for
		// sub-tree recursion — same mechanism the scanner uses. Keyed by
		// product typeID (not blueprint typeID). Frontend fetches via
		// GET /api/auth/industry/owned-blueprints and threads the map in.
		// Without this the analyzer cascades the top-level ME to every
		// sub-material, which over-estimated T2 component build costs
		// enough to tip the build-vs-buy decision toward buy for items
		// the user could actually have built cheaper from their own BPO.
		OwnedBlueprints []struct {
			ProductTypeID int32 `json:"product_type_id"`
			ME            int32 `json:"me"`
			TE            int32 `json:"te"`
			// IsBPO/AvailableRuns feed the analyzer's copy-step emitter.
			// IsBPO=true + AvailableRuns=0 means "user owns a BPO for this
			// product but has zero BPCs" — analyzer emits a copy job so
			// invention can consume BPCs. Absent (default zero-values) means
			// legacy behavior: BPC-only or unknown, copy step not emitted.
			IsBPO         bool  `json:"is_bpo,omitempty"`
			AvailableRuns int32 `json:"available_runs,omitempty"`
			// TargetME/TargetTE are future-facing (ME/TE research goal-seeker).
			// The analyzer's calculateResearchSteps compares OwnedBlueprints
			// ME/TE against these and emits research jobs to close the gap.
			// Zero values disable research-step emission for that product.
			TargetME int32 `json:"target_me,omitempty"`
			TargetTE int32 `json:"target_te,omitempty"`
		} `json:"owned_blueprints"`
		// OwnedStock lists components the user already holds; the analyzer
		// draws sub-components from it before planning builds. See
		// engine.IndustryParams.OwnedStock.
		OwnedStock []struct {
			TypeID   int32 `json:"type_id"`
			Quantity int64 `json:"quantity"`
		} `json:"owned_stock,omitempty"`
	}

	r.Body = http.MaxBytesReader(w, r.Body, industryAnalyzeMaxBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeError(w, 400, "invalid json")
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeError(w, 400, "invalid json")
		return
	}

	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	if req.TypeID <= 0 {
		writeError(w, 400, "type_id is required")
		return
	}
	req.Runs = clampInt32(req.Runs, 1, industryAnalyzeMaxRuns)
	req.MaterialEfficiency = clampInt32(req.MaterialEfficiency, 0, 10)
	req.TimeEfficiency = clampInt32(req.TimeEfficiency, 0, 20)
	req.MaxDepth = clampInt(req.MaxDepth, 1, industryAnalyzeMaxDepth)
	req.FacilityTax = clampFloat64(req.FacilityTax, 0, 100)
	req.StructureBonus = clampFloat64(req.StructureBonus, -100, 100)
	req.BrokerFee = clampFloat64(req.BrokerFee, 0, 100)
	req.SalesTaxPercent = clampFloat64(req.SalesTaxPercent, 0, 100)
	req.BuyBrokerFeePercent = clampFloat64(req.BuyBrokerFeePercent, 0, 100)
	req.SellBrokerFeePercent = clampFloat64(req.SellBrokerFeePercent, 0, 100)
	req.BuySalesTaxPercent = clampFloat64(req.BuySalesTaxPercent, 0, 100)
	req.SellSalesTaxPercent = clampFloat64(req.SellSalesTaxPercent, 0, 100)
	if req.StationID < 0 {
		req.StationID = 0
	}
	if req.BlueprintCost < 0 {
		req.BlueprintCost = 0
	}
	req.ActivityMode = strings.TrimSpace(strings.ToLower(req.ActivityMode))
	switch req.ActivityMode {
	case "", "auto", "manufacturing", "reaction", "invention":
	default:
		writeError(w, 400, "invalid activity_mode")
		return
	}
	req.InventionChance = clampFloat64(req.InventionChance, 0, 100)
	req.InventionEncryptionLevel = clampInt32(req.InventionEncryptionLevel, 0, 5)
	req.InventionDatacoreLevel1 = clampInt32(req.InventionDatacoreLevel1, 0, 5)
	req.InventionDatacoreLevel2 = clampInt32(req.InventionDatacoreLevel2, 0, 5)
	if req.DecryptorCost < 0 {
		req.DecryptorCost = 0
	}
	req.InventionOutputRuns = clampInt32(req.InventionOutputRuns, 0, 100000)
	req.BuildMode = strings.TrimSpace(strings.ToLower(req.BuildMode))
	switch req.BuildMode {
	case "", "auto", "buy_all", "build_all":
	default:
		writeError(w, 400, "invalid build_mode")
		return
	}
	req.StructureJobCostReduction = clampFloat64(req.StructureJobCostReduction, 0, 100)
	req.RevenueModel = strings.TrimSpace(strings.ToLower(req.RevenueModel))
	switch req.RevenueModel {
	case "", "sell_to_sell", "sell_to_buy":
	default:
		writeError(w, 400, "invalid revenue_model")
		return
	}
	req.CostModel = strings.TrimSpace(strings.ToLower(req.CostModel))
	switch req.CostModel {
	case "", "buy_to_sell", "buy_to_buy":
	default:
		writeError(w, 400, "invalid cost_model")
		return
	}
	// Truncate rig list to the 3 slots any Upwell structure supports; drop
	// zero/negative typeIDs.
	if len(req.StructureRigTypeIDs) > 3 {
		req.StructureRigTypeIDs = req.StructureRigTypeIDs[:3]
	}
	cleanedRigs := req.StructureRigTypeIDs[:0]
	for _, id := range req.StructureRigTypeIDs {
		if id > 0 {
			cleanedRigs = append(cleanedRigs, id)
		}
	}
	req.StructureRigTypeIDs = cleanedRigs
	req.SystemName = strings.TrimSpace(req.SystemName)
	req.PricingSystemName = strings.TrimSpace(req.PricingSystemName)

	// Resolve system IDs. Pricing system is optional and only used when the
	// user wants the sell side quoted from a different region than the build.
	var systemID, pricingSystemID int32
	if req.SystemName != "" || req.PricingSystemName != "" {
		s.mu.RLock()
		if req.SystemName != "" {
			systemID = s.sdeData.Load().SystemByName[strings.ToLower(req.SystemName)]
		}
		if req.PricingSystemName != "" {
			pricingSystemID = s.sdeData.Load().SystemByName[strings.ToLower(req.PricingSystemName)]
		}
		s.mu.RUnlock()
	}

	params := engine.IndustryParams{
		TypeID:             req.TypeID,
		Runs:               req.Runs,
		ActivityMode:       req.ActivityMode,
		MaterialEfficiency: req.MaterialEfficiency,
		TimeEfficiency:     req.TimeEfficiency,
		SystemID:           systemID,
		PricingSystemID:    pricingSystemID,
		// StationID drives per-station price lookup. When the user has
		// decoupled pricing via PricingSystemName/PricingStationID, prefer
		// the pricing station over the build station.
		StationID: func() int64 {
			if req.PricingSystemName != "" && req.PricingStationID > 0 {
				return req.PricingStationID
			}
			return req.StationID
		}(),
		FacilityTax:                      req.FacilityTax,
		StructureBonus:                   req.StructureBonus,
		BrokerFee:                        req.BrokerFee,
		SalesTaxPercent:                  req.SalesTaxPercent,
		SplitTradeFees:                   req.SplitTradeFees,
		BuyBrokerFeePercent:              req.BuyBrokerFeePercent,
		SellBrokerFeePercent:             req.SellBrokerFeePercent,
		BuySalesTaxPercent:               req.BuySalesTaxPercent,
		SellSalesTaxPercent:              req.SellSalesTaxPercent,
		IncludeReprocessing:              req.IncludeReprocessing,
		ReprocessingYield:                req.ReprocessingYield,
		ReprocessingBaseStationYield:     req.ReprocessingBaseStationYield,
		ReprocessingSkillLevel:           req.ReprocessingSkillLevel,
		ReprocessingEfficiencySkillLevel: req.ReprocessingEfficiencySkillLevel,
		SpecificProcessingSkillLevel:     req.SpecificProcessingSkillLevel,
		ReprocessingImplantYieldBonus:    req.ReprocessingImplantYieldBonus,
		ReprocessingStationTaxPercent:    req.ReprocessingStationTaxPercent,
		SCCSurchargePercent:              req.SCCSurchargePercent,
		MaxDepth:                         req.MaxDepth,
		OwnBlueprint:                     req.OwnBlueprint == nil || *req.OwnBlueprint,
		BlueprintCost:                    req.BlueprintCost,
		BlueprintIsBPO:                   req.BlueprintIsBPO,
		InventionChance:                  req.InventionChance,
		InventionChanceMult:              req.InventionChanceMult,
		InventionEncryptionLevel:         req.InventionEncryptionLevel,
		InventionDatacoreLevel1:          req.InventionDatacoreLevel1,
		InventionDatacoreLevel2:          req.InventionDatacoreLevel2,
		DecryptorCost:                    req.DecryptorCost,
		DecryptorTypeID:                  req.DecryptorTypeID,
		InventionOutputRuns:              req.InventionOutputRuns,
		BuildMode:                        req.BuildMode,
		SkipReactions:                    req.SkipReactions,
		StructureJobCostReduction:        req.StructureJobCostReduction,
		StructureRigs: engine.StructureRigConfig{
			RigTypeIDs:      req.StructureRigTypeIDs,
			StructureTypeID: req.StructureTypeID,
		},
		RevenueModel: req.RevenueModel,
		CostModel:    req.CostModel,
	}

	// Materialize the owned-blueprint map. When non-empty, the analyzer's
	// sub-tree recursion swaps in each product's own ME/TE instead of
	// cascading the top-level; sub-products missing from the map are
	// marked base (buy-only). See engine.IndustryParams.OwnedBlueprints
	// for the full contract.
	log.Printf("[Analyze] received owned_blueprints: %d entries (typeID=%d activity=%s build_mode=%q)", len(req.OwnedBlueprints), req.TypeID, req.ActivityMode, req.BuildMode)
	if len(req.OwnedBlueprints) > 0 {
		bpMap := make(map[int32]engine.OwnedBlueprint, len(req.OwnedBlueprints))
		for _, bp := range req.OwnedBlueprints {
			if bp.ProductTypeID <= 0 {
				continue
			}
			// Duplicates in the request collapse to the higher-ME copy —
			// same "best copy the user could queue from" rule the scanner's
			// buildOwnedBlueprintIndex applies server-side. IsBPO stays
			// sticky across duplicates (any BPO among duplicates makes the
			// merged entry BPO-eligible for copy-step detection) and
			// AvailableRuns accumulates across BPCs for the same product.
			entry := engine.OwnedBlueprint{
				ME:            bp.ME,
				TE:            bp.TE,
				IsBPO:         bp.IsBPO,
				AvailableRuns: bp.AvailableRuns,
				TargetME:      bp.TargetME,
				TargetTE:      bp.TargetTE,
			}
			if existing, has := bpMap[bp.ProductTypeID]; has {
				if existing.IsBPO {
					entry.IsBPO = true
				}
				entry.AvailableRuns += existing.AvailableRuns
				if existing.TargetME > entry.TargetME {
					entry.TargetME = existing.TargetME
				}
				if existing.TargetTE > entry.TargetTE {
					entry.TargetTE = existing.TargetTE
				}
				if existing.ME > entry.ME || (existing.ME == entry.ME && existing.TE >= entry.TE) {
					entry.ME = existing.ME
					entry.TE = existing.TE
				}
			}
			bpMap[bp.ProductTypeID] = entry
		}
		if len(bpMap) > 0 {
			params.OwnedBlueprints = bpMap
		}
	}

	if len(req.OwnedStock) > 0 {
		stock := make(map[int32]int64, len(req.OwnedStock))
		for _, row := range req.OwnedStock {
			if row.TypeID > 0 && row.Quantity > 0 {
				stock[row.TypeID] += row.Quantity
			}
		}
		if len(stock) > 0 {
			params.OwnedStock = stock
		}
	}

	// Use NDJSON streaming for progress
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "streaming not supported")
		return
	}

	s.mu.RLock()
	analyzer := s.industryAnalyzer.Load()
	s.mu.RUnlock()

	log.Printf("[API] IndustryAnalyze: typeID=%d, runs=%d, ME=%d, TE=%d, system=%s",
		req.TypeID, req.Runs, req.MaterialEfficiency, req.TimeEfficiency, req.SystemName)

	startTime := time.Now()

	result, err := analyzer.Analyze(params, func(msg string) {
		line, _ := json.Marshal(map[string]string{"type": "progress", "message": msg})
		fmt.Fprintf(w, "%s\n", line)
		flusher.Flush()
	})

	if err != nil {
		log.Printf("[API] IndustryAnalyze error: %v", err)
		line, _ := json.Marshal(map[string]string{"type": "error", "message": err.Error()})
		fmt.Fprintf(w, "%s\n", line)
		flusher.Flush()
		return
	}

	durationMs := time.Since(startTime).Milliseconds()
	log.Printf("[API] IndustryAnalyze complete in %dms, activity_plan=%d steps", durationMs, len(result.ActivityPlan))

	line, _ := json.Marshal(map[string]interface{}{"type": "result", "data": result})
	fmt.Fprintf(w, "%s\n", line)
	flusher.Flush()
}

func (s *Server) handleIndustrySearch(w http.ResponseWriter, r *http.Request) {
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) > 128 {
		query = query[:128]
	}
	limitStr := r.URL.Query().Get("limit")
	limit := 20
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
			limit = l
		}
	}
	limit = clampInt(limit, 1, industrySearchMaxLimit)

	s.mu.RLock()
	analyzer := s.industryAnalyzer.Load()
	s.mu.RUnlock()

	if analyzer == nil {
		log.Printf("[API] IndustrySearch: analyzer is nil!")
		writeJSON(w, []struct{}{})
		return
	}

	results := analyzer.SearchBuildableItems(query, limit)
	log.Printf("[API] IndustrySearch: query=%q, found %d results", query, len(results))
	writeJSON(w, results)
}

func (s *Server) handleIndustrySystems(w http.ResponseWriter, r *http.Request) {
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	// Return list of systems with cost indices
	systems, err := s.esi.FetchIndustrySystems()
	if err != nil {
		writeError(w, 500, "failed to fetch industry systems: "+err.Error())
		return
	}

	// Enrich with system names
	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()

	type SystemWithName struct {
		SolarSystemID   int32   `json:"solar_system_id"`
		SolarSystemName string  `json:"solar_system_name"`
		Manufacturing   float64 `json:"manufacturing"`
		Reaction        float64 `json:"reaction"`
		Copying         float64 `json:"copying"`
		Invention       float64 `json:"invention"`
	}

	result := make([]SystemWithName, 0, len(systems))
	for _, sys := range systems {
		name := ""
		if s, ok := sdeData.Systems[sys.SolarSystemID]; ok {
			name = s.Name
		}

		swn := SystemWithName{
			SolarSystemID:   sys.SolarSystemID,
			SolarSystemName: name,
		}

		for _, ci := range sys.CostIndices {
			switch ci.Activity {
			case "manufacturing":
				swn.Manufacturing = ci.CostIndex
			case "reaction":
				swn.Reaction = ci.CostIndex
			case "copying":
				swn.Copying = ci.CostIndex
			case "invention":
				swn.Invention = ci.CostIndex
			}
		}

		result = append(result, swn)
	}

	writeJSON(w, result)
}

func (s *Server) handleIndustryStatus(w http.ResponseWriter, r *http.Request) {
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	s.mu.RLock()
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()

	blueprintCount := 0
	productCount := 0
	if sdeData.Industry != nil {
		blueprintCount = len(sdeData.Industry.Blueprints)
		productCount = len(sdeData.Industry.ProductToBlueprint)
	}

	writeJSON(w, map[string]interface{}{
		"blueprints_loaded":   blueprintCount,
		"products_with_bp":    productCount,
		"total_types":         len(sdeData.Types),
		"industry_data_ready": sdeData.Industry != nil,
	})
}

// --- Demand / War Tracker Handlers ---

// handleDemandRegions returns cached demand data for all regions.
func (s *Server) handleDemandRegions(w http.ResponseWriter, r *http.Request) {
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	// Try to get from cache first
	regions, err := s.db.GetDemandRegions()
	if err != nil {
		writeError(w, 500, "failed to get demand regions: "+err.Error())
		return
	}

	// If cache is empty or stale, return what we have but suggest refresh
	cacheAge := 0
	if len(regions) > 0 {
		cacheAge = int(time.Since(regions[0].UpdatedAt).Minutes())
	}

	writeJSON(w, map[string]interface{}{
		"regions":           regions,
		"count":             len(regions),
		"cache_age_minutes": cacheAge,
		"stale":             len(regions) == 0 || !s.db.IsDemandCacheFresh(60*time.Minute),
	})
}

// handleDemandHotZones returns regions with elevated kill activity.
func (s *Server) handleDemandHotZones(w http.ResponseWriter, r *http.Request) {
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	limitStr := r.URL.Query().Get("limit")
	limit := 20
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
			limit = l
		}
	}

	// Check if cache is fresh (less than 1 hour old)
	if s.db.IsDemandCacheFresh(60 * time.Minute) {
		// Return from cache
		zones, err := s.db.GetHotZones(limit)
		if err != nil {
			writeError(w, 500, "failed to get hot zones: "+err.Error())
			return
		}
		writeJSON(w, map[string]interface{}{
			"hot_zones":  zones,
			"count":      len(zones),
			"from_cache": true,
		})
		return
	}

	// Cache is stale - fetch fresh data
	s.mu.RLock()
	analyzer := s.demandAnalyzer.Load()
	s.mu.RUnlock()

	if analyzer == nil {
		writeError(w, 503, "demand analyzer not ready")
		return
	}

	zones, err := analyzer.GetHotZones(limit)
	if err != nil {
		writeError(w, 500, "failed to analyze hot zones: "+err.Error())
		return
	}

	// Cache the results
	for _, z := range zones {
		s.db.SaveDemandRegion(&db.DemandRegion{
			RegionID:      z.RegionID,
			RegionName:    z.RegionName,
			HotScore:      z.HotScore,
			Status:        z.Status,
			KillsToday:    z.KillsToday,
			KillsBaseline: z.KillsBaseline,
			ISKDestroyed:  z.ISKDestroyed,
			ActivePlayers: z.ActivePlayers,
			TopShips:      z.TopShips,
		})
	}

	writeJSON(w, map[string]interface{}{
		"hot_zones":  zones,
		"count":      len(zones),
		"from_cache": false,
	})
}

// handleDemandRegion returns detailed demand data for a single region.
func (s *Server) handleDemandRegion(w http.ResponseWriter, r *http.Request) {
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	regionIDStr := r.PathValue("regionID")
	regionID, err := strconv.ParseInt(regionIDStr, 10, 32)
	if err != nil {
		writeError(w, 400, "invalid region ID")
		return
	}

	// Try cache first
	cached, err := s.db.GetDemandRegion(int32(regionID))
	if err != nil {
		writeError(w, 500, "failed to get region: "+err.Error())
		return
	}

	if cached != nil && time.Since(cached.UpdatedAt) < 60*time.Minute {
		writeJSON(w, map[string]interface{}{
			"region":     cached,
			"from_cache": true,
		})
		return
	}

	// Fetch fresh data
	s.mu.RLock()
	analyzer := s.demandAnalyzer.Load()
	s.mu.RUnlock()

	if analyzer == nil {
		writeError(w, 503, "demand analyzer not ready")
		return
	}

	zone, err := analyzer.GetSingleRegionStats(int32(regionID))
	if err != nil {
		writeError(w, 500, "failed to get region stats: "+err.Error())
		return
	}

	if zone == nil {
		writeError(w, 404, "region not found")
		return
	}

	// Cache the result
	s.db.SaveDemandRegion(&db.DemandRegion{
		RegionID:      zone.RegionID,
		RegionName:    zone.RegionName,
		HotScore:      zone.HotScore,
		Status:        zone.Status,
		KillsToday:    zone.KillsToday,
		KillsBaseline: zone.KillsBaseline,
		ISKDestroyed:  zone.ISKDestroyed,
		ActivePlayers: zone.ActivePlayers,
		TopShips:      zone.TopShips,
	})

	writeJSON(w, map[string]interface{}{
		"region":     zone,
		"from_cache": false,
	})
}

// handleDemandOpportunities returns trade opportunities for a specific region.
func (s *Server) handleDemandOpportunities(w http.ResponseWriter, r *http.Request) {
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	regionIDStr := r.PathValue("regionID")
	regionIDInt, err := strconv.Atoi(regionIDStr)
	if err != nil {
		writeError(w, 400, "invalid region ID")
		return
	}
	regionID := int32(regionIDInt)

	s.mu.RLock()
	analyzer := s.demandAnalyzer.Load()
	esiClient := s.esi
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()

	if analyzer == nil {
		writeError(w, 503, "demand analyzer not ready")
		return
	}

	// Try to load fitting profile from cache (TTL 2 hours)
	var fittingProfile *zkillboard.RegionDemandProfile
	if s.db.IsFittingProfileFresh(db.RegionDemandScope(regionID), 2*time.Hour) {
		items, err := s.db.GetFittingDemandProfile(db.RegionDemandScope(regionID))
		if err == nil && len(items) > 0 {
			fittingProfile = &zkillboard.RegionDemandProfile{
				RegionID: regionID,
				Items:    make(map[int32]*zkillboard.ItemDemandProfile),
			}
			for _, item := range items {
				fittingProfile.Items[item.TypeID] = &zkillboard.ItemDemandProfile{
					TypeID:         item.TypeID,
					TypeName:       item.TypeName,
					Category:       item.Category,
					TotalDestroyed: item.TotalDestroyed,
					KillmailCount:  item.KillmailCount,
					AvgPerKillmail: item.AvgPerKillmail,
					EstDailyDemand: item.EstDailyDemand,
				}
			}
		}
	}

	// Get opportunities (with fitting profile if available)
	opportunities, err := analyzer.GetRegionOpportunities(regionID, esiClient, fittingProfile)
	if err != nil {
		writeError(w, 500, fmt.Sprintf("failed to get opportunities: %v", err))
		return
	}

	if opportunities == nil {
		writeError(w, 404, "region not found or no data")
		return
	}

	// Resolve type names + volumes from SDE
	if sdeData != nil {
		resolveTypeInfo := func(opps []zkillboard.TradeOpportunity) {
			for i := range opps {
				if t, ok := sdeData.Types[opps[i].TypeID]; ok {
					if opps[i].TypeName == "" {
						opps[i].TypeName = t.Name
					}
					// FIX #6: Populate Volume (m³) from SDE
					opps[i].Volume = t.Volume
				}
			}
		}
		resolveTypeInfo(opportunities.Ships)
		resolveTypeInfo(opportunities.Modules)
		resolveTypeInfo(opportunities.Ammo)

		// Calculate security class and jumps from Jita
		const jitaSystemID = int32(30000142)

		// Find systems in this region and calculate security distribution
		var highCount, lowCount, nullCount int
		var closestDistance = 999999
		var mainSystemName string

		for _, sys := range sdeData.Systems {
			if sys.RegionID == regionID {
				// Count security types
				if sys.Security >= 0.45 {
					highCount++
				} else if sys.Security > 0.0 {
					lowCount++
				} else {
					nullCount++
				}

				// Find closest system to Jita (using graph if available)
				if sdeData.Universe != nil {
					dist := sdeData.Universe.ShortestPath(jitaSystemID, sys.ID)
					if dist >= 0 && dist < closestDistance {
						closestDistance = dist
						mainSystemName = sys.Name
					}
				}
			}
		}

		// Determine dominant security class
		total := highCount + lowCount + nullCount
		if total > 0 {
			// Build security blocks array
			var blocks []string
			if highCount > 0 {
				blocks = append(blocks, "high")
			}
			if lowCount > 0 {
				blocks = append(blocks, "low")
			}
			if nullCount > 0 {
				blocks = append(blocks, "null")
			}
			opportunities.SecurityBlocks = blocks

			// Dominant class
			if nullCount > highCount && nullCount > lowCount {
				opportunities.SecurityClass = "nullsec"
			} else if lowCount > highCount {
				opportunities.SecurityClass = "lowsec"
			} else if highCount > 0 {
				opportunities.SecurityClass = "highsec"
			} else {
				opportunities.SecurityClass = "nullsec"
			}
		}

		// Set jumps from Jita
		if closestDistance < 999999 {
			opportunities.JumpsFromJita = closestDistance
			opportunities.MainSystem = mainSystemName
		}
	}

	writeJSON(w, opportunities)
}

// handleDemandFittings returns raw fitting demand data for a region.
func (s *Server) handleDemandFittings(w http.ResponseWriter, r *http.Request) {
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	regionIDStr := r.PathValue("regionID")
	regionIDInt, err := strconv.Atoi(regionIDStr)
	if err != nil {
		writeError(w, 400, "invalid region ID")
		return
	}
	regionID := int32(regionIDInt)

	items, err := s.db.GetFittingDemandProfile(db.RegionDemandScope(regionID))
	if err != nil {
		writeError(w, 500, fmt.Sprintf("failed to get fitting data: %v", err))
		return
	}

	fresh := s.db.IsFittingProfileFresh(db.RegionDemandScope(regionID), 2*time.Hour)

	writeJSON(w, map[string]interface{}{
		"region_id":  regionID,
		"items":      items,
		"count":      len(items),
		"from_cache": fresh,
	})
}

// handleDemandRefresh forces a refresh of demand data for all regions.
// Uses NDJSON streaming so the frontend can track progress in real time.
func (s *Server) handleDemandRefresh(w http.ResponseWriter, r *http.Request) {
	if s.rejectHostedMaintenance(w, "demand refresh") {
		return
	}
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	s.mu.RLock()
	analyzer := s.demandAnalyzer.Load()
	s.mu.RUnlock()

	if analyzer == nil {
		writeError(w, 503, "demand analyzer not ready")
		return
	}

	s.mu.RLock()
	esiClient := s.esi
	sdeData := s.sdeData.Load()
	s.mu.RUnlock()

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, 500, "streaming not supported")
		return
	}

	sendProgress := func(msg string) {
		line, _ := json.Marshal(map[string]string{"type": "progress", "message": msg})
		fmt.Fprintf(w, "%s\n", line)
		flusher.Flush()
	}

	sendProgress("Clearing cache...")
	analyzer.ClearCache()
	log.Printf("[Demand] Cache cleared, starting refresh...")

	sendProgress("Fetching region kill data from zKillboard...")
	zones, err := analyzer.GetHotZones(0)
	if err != nil {
		log.Printf("[Demand] Refresh failed: %v", err)
		line, _ := json.Marshal(map[string]string{"type": "error", "message": err.Error()})
		fmt.Fprintf(w, "%s\n", line)
		flusher.Flush()
		return
	}

	sendProgress(fmt.Sprintf("Saving %d regions...", len(zones)))
	for _, z := range zones {
		if err := s.db.SaveDemandRegion(&db.DemandRegion{
			RegionID:      z.RegionID,
			RegionName:    z.RegionName,
			HotScore:      z.HotScore,
			Status:        z.Status,
			KillsToday:    z.KillsToday,
			KillsBaseline: z.KillsBaseline,
			ISKDestroyed:  z.ISKDestroyed,
			ActivePlayers: z.ActivePlayers,
			TopShips:      z.TopShips,
		}); err != nil {
			log.Printf("[Demand] Failed to save region %d: %v", z.RegionID, err)
		}
	}
	log.Printf("[Demand] Region refresh completed: %d regions", len(zones))

	// Analyze fittings for hot regions (elevated+)
	var hotRegions []zkillboard.RegionHotZone
	for _, z := range zones {
		if z.HotScore >= 1.15 {
			hotRegions = append(hotRegions, z)
		}
	}
	if len(hotRegions) > 0 && esiClient != nil && sdeData != nil {
		sendProgress(fmt.Sprintf("Analyzing killmail fittings for %d hot regions...", len(hotRegions)))
		for i, z := range hotRegions {
			sendProgress(fmt.Sprintf("Analyzing fittings: %s (%d/%d)...", z.RegionName, i+1, len(hotRegions)))
			profile, err := analyzer.AnalyzeRegionFittings(z.RegionID, esiClient, sdeData, 100)
			if err != nil {
				log.Printf("[Demand] Fitting analysis failed for region %d: %v", z.RegionID, err)
				continue
			}
			var dbItems []db.FittingDemandItem
			for _, item := range profile.Items {
				dbItems = append(dbItems, db.FittingDemandItem{
					TypeID:         item.TypeID,
					TypeName:       item.TypeName,
					Category:       item.Category,
					TotalDestroyed: item.TotalDestroyed,
					KillmailCount:  item.KillmailCount,
					AvgPerKillmail: item.AvgPerKillmail,
					EstDailyDemand: item.EstDailyDemand,
					SampledKills:   profile.SampledKills,
					TotalKills24h:  profile.TotalKills24h,
				})
			}
			if err := s.db.SaveFittingDemandProfile(db.RegionDemandScope(z.RegionID), dbItems); err != nil {
				log.Printf("[Demand] Failed to save fitting profile for region %d: %v", z.RegionID, err)
			}
		}
		log.Printf("[Demand] Fitting analysis completed for %d regions", len(hotRegions))
	}

	line, _ := json.Marshal(map[string]interface{}{
		"type":    "result",
		"status":  "completed",
		"regions": len(zones),
	})
	fmt.Fprintf(w, "%s\n", line)
	flusher.Flush()
}

// --- PLEX+ ---

func (s *Server) buildPLEXDashboard(salesTax, brokerFee float64, nes engine.NESPrices, omegaUSD float64) (engine.PLEXDashboard, error) {
	// 1) PLEX orders from Global PLEX Market (region 19000001)
	plexOrders, plexErr := s.esi.FetchRegionOrdersByType(engine.GlobalPLEXRegionID, engine.PLEXTypeID)
	if plexErr != nil {
		log.Printf("[PLEX] Failed to fetch global PLEX orders: %v", plexErr)
	}

	// 2) Related items (Extractor, Injector) from Jita
	// MPTC market is disabled by CCP, so we do not build tradable-market paths for it.
	relatedTypes := []int32{engine.SkillExtractorTypeID, engine.LargeSkillInjTypeID}
	relatedOrders := make(map[int32][]esi.MarketOrder, len(relatedTypes))
	for _, tid := range relatedTypes {
		orders, err := s.esi.FetchRegionOrdersByType(engine.JitaRegionID, tid)
		if err != nil {
			log.Printf("[PLEX] Failed to fetch type %d orders: %v", tid, err)
			continue
		}
		relatedOrders[tid] = orders
	}

	// 3) PLEX price history from Global PLEX Market
	history, histErr := s.esi.FetchMarketHistory(engine.GlobalPLEXRegionID, engine.PLEXTypeID)
	if histErr != nil {
		log.Printf("[PLEX] Failed to fetch history: %v", histErr)
	}

	// 4) Related item histories for fill-time estimation
	historyTypes := []int32{engine.SkillExtractorTypeID, engine.LargeSkillInjTypeID}
	relatedHistory := make(map[int32][]esi.HistoryEntry, len(historyTypes))
	for _, tid := range historyTypes {
		entries, err := s.esi.FetchMarketHistory(engine.JitaRegionID, tid)
		if err != nil {
			log.Printf("[PLEX] Failed to fetch history for type %d: %v", tid, err)
			continue
		}
		relatedHistory[tid] = entries
	}

	// 5) Cross-hub orders: 2 items × 3 non-Jita regions
	// Jita orders are already in relatedOrders, so we only need Amarr, Dodixie, Rens.
	crossHubRegions := []int32{10000043, 10000032, 10000030} // Amarr, Dodixie, Rens
	crossHubOrders := make(map[int32]map[int32][]esi.MarketOrder, len(relatedTypes))
	for _, tid := range relatedTypes {
		for _, rid := range crossHubRegions {
			orders, err := s.esi.FetchRegionOrdersByType(rid, tid)
			if err != nil {
				log.Printf("[PLEX] Failed to fetch cross-hub type %d region %d: %v", tid, rid, err)
				continue
			}
			if crossHubOrders[tid] == nil {
				crossHubOrders[tid] = make(map[int32][]esi.MarketOrder)
			}
			crossHubOrders[tid][rid] = orders
		}
	}

	// Include Jita orders in cross-hub map for comparison.
	for tid, orders := range relatedOrders {
		if crossHubOrders[tid] == nil {
			crossHubOrders[tid] = make(map[int32][]esi.MarketOrder)
		}
		crossHubOrders[tid][engine.JitaRegionID] = orders
	}

	log.Printf("[PLEX] Global orders: %d, history: %d, related types: %d, related histories: %d, cross-hub types: %d",
		len(plexOrders), len(history), len(relatedOrders), len(relatedHistory), len(crossHubOrders))

	// If ESI is fully unavailable, prefer stale cache instead of returning an empty dashboard.
	if len(plexOrders) == 0 && len(relatedOrders) == 0 && len(history) == 0 {
		return engine.PLEXDashboard{}, fmt.Errorf("ESI unavailable: no PLEX market data")
	}

	dashboard := engine.ComputePLEXDashboard(plexOrders, relatedOrders, history, relatedHistory, salesTax, brokerFee, nes, omegaUSD, crossHubOrders)
	return dashboard, nil
}

func (s *Server) handlePLEXDashboard(w http.ResponseWriter, r *http.Request) {
	if !s.isReady() {
		writeError(w, 503, "SDE not loaded yet")
		return
	}

	q := r.URL.Query()
	salesTax := 3.6
	brokerFee := 1.0
	if v, err := strconv.ParseFloat(q.Get("sales_tax"), 64); err == nil && v >= 0 && v <= 100 {
		salesTax = v
	}
	if v, err := strconv.ParseFloat(q.Get("broker_fee"), 64); err == nil && v >= 0 && v <= 100 {
		brokerFee = v
	}

	// NES PLEX prices — user-overridable, 0 = use default
	var nes engine.NESPrices
	if v, err := strconv.Atoi(q.Get("nes_extractor")); err == nil && v > 0 {
		nes.ExtractorPLEX = v
	}
	if v, err := strconv.Atoi(q.Get("nes_omega")); err == nil && v > 0 {
		nes.OmegaPLEX = v
	}

	// Omega USD price for ISK/USD comparison (0 = skip)
	var omegaUSD float64
	if v, err := strconv.ParseFloat(q.Get("omega_usd"), 64); err == nil && v > 0 {
		omegaUSD = v
	}

	log.Printf("[API] PLEX Dashboard: salesTax=%.1f, brokerFee=%.1f, nes=%+v, omegaUSD=%.2f", salesTax, brokerFee, nes, omegaUSD)

	dashboard, err := s.plexDashboardFor(salesTax, brokerFee, nes, omegaUSD)
	if err != nil {
		writeError(w, 502, fmt.Sprintf("failed to fetch PLEX dashboard: %v", err))
		return
	}
	writeJSON(w, dashboard)
}

// plexDashboardFor returns the PLEX dashboard for these fee and price
// settings: from the 5-minute cache, else one shared build (concurrent
// callers wait for it), falling back to a stale cache when ESI fails. The
// tab's handler and the advisor's get_plex_market both use it.
func (s *Server) plexDashboardFor(salesTax, brokerFee float64, nes engine.NESPrices, omegaUSD float64) (engine.PLEXDashboard, error) {
	cacheKey := fmt.Sprintf("%.2f_%.2f_%d_%d_%.2f", salesTax, brokerFee, nes.ExtractorPLEX, nes.OmegaPLEX, omegaUSD)
	if cached, ok := s.getPLEXCache(cacheKey, plexCacheTTL); ok {
		return cached, nil
	}
	// Safety for tests/manual Server{} construction.
	if s.plexBuildSem == nil {
		s.plexCacheMu.Lock()
		if s.plexBuildSem == nil {
			s.plexBuildSem = make(chan struct{}, 1)
		}
		s.plexCacheMu.Unlock()
	}

	value, err, shared := s.plexBuildGroup.Do(cacheKey, func() (interface{}, error) {
		// Another request may have already populated cache while we were queued.
		if cached, ok := s.getPLEXCache(cacheKey, plexCacheTTL); ok {
			return cached, nil
		}

		s.plexBuildSem <- struct{}{}
		defer func() { <-s.plexBuildSem }()

		dashboard, buildErr := s.buildPLEXDashboard(salesTax, brokerFee, nes, omegaUSD)
		if buildErr != nil {
			if stale, ok := s.getPLEXCache(cacheKey, plexStaleCacheTTL); ok {
				log.Printf("[PLEX] Using stale cache due ESI issues: %v", buildErr)
				return stale, nil
			}
			return nil, buildErr
		}

		s.setPLEXCache(cacheKey, dashboard)
		return dashboard, nil
	})
	if err != nil {
		return engine.PLEXDashboard{}, err
	}
	dashboard, ok := value.(engine.PLEXDashboard)
	if !ok {
		return engine.PLEXDashboard{}, fmt.Errorf("unexpected PLEX dashboard type")
	}
	if shared {
		log.Printf("[PLEX] Shared in-flight dashboard build")
	}
	return dashboard, nil
}

// ============================================================
// Corporation Handlers
// ============================================================

// handleAuthRoles returns the character's corporation roles and director status.
func (s *Server) handleAuthRoles(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromRequest(r)

	characterID, allScope, err := parseAuthScope(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, false)
	if err != nil {
		if strings.Contains(err.Error(), "not logged in") {
			writeError(w, 401, err.Error())
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}
	sess := selectedSessions[0]
	token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
	if err != nil {
		writeError(w, 401, err.Error())
		return
	}

	// Fetch roles and corp ID in parallel
	var roles *esi.CharacterRolesResponse
	var corpID int32
	var rolesErr, corpErr error
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		roles, rolesErr = s.esi.GetCharacterRoles(sess.CharacterID, token)
	}()
	go func() {
		defer wg.Done()
		corpID, corpErr = s.esi.GetCharacterCorporationID(sess.CharacterID)
	}()
	wg.Wait()

	result := corp.CharacterRoles{
		CorporationID: corpID,
	}

	if rolesErr == nil && roles != nil {
		result.Roles = roles.Roles
		for _, role := range roles.Roles {
			if role == "Director" || role == "CEO" {
				result.IsDirector = true
				break
			}
		}
	}
	if corpErr != nil {
		log.Printf("[CORP] Failed to fetch corp ID: %v", corpErr)
	}

	writeJSON(w, result)
}

// corpProvider returns the appropriate CorpDataProvider based on the ?mode= query param.
func (s *Server) corpProvider(r *http.Request) (corp.CorpDataProvider, error) {
	mode := r.URL.Query().Get("mode")
	if mode == "live" {
		userID := userIDFromRequest(r)
		characterID, allScope, err := parseAuthScope(r)
		if err != nil {
			return nil, err
		}
		selectedSessions, err := s.authSessionsForScope(parseCharacterIDsFilter(r), userID, characterID, allScope, false)
		if err != nil {
			return nil, fmt.Errorf("not logged in: %w", err)
		}
		sess := selectedSessions[0]
		token, err := s.sessions.EnsureValidTokenForUserCharacter(s.sso, userID, sess.CharacterID)
		if err != nil {
			return nil, fmt.Errorf("not logged in: %w", err)
		}
		corpID, err := s.esi.GetCharacterCorporationID(sess.CharacterID)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve corporation: %w", err)
		}
		s.mu.RLock()
		sdeData := s.sdeData.Load()
		s.mu.RUnlock()
		return corp.NewESICorpProvider(s.esi, sdeData, token, corpID, sess.CharacterID), nil
	}
	// Default: demo mode
	if s.demoCorpProvider.Load() == nil {
		return nil, fmt.Errorf("demo data not ready (SDE still loading)")
	}
	return s.demoCorpProvider.Load(), nil
}

func (s *Server) handleCorpDashboard(w http.ResponseWriter, r *http.Request) {
	provider, err := s.corpProvider(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	// Fetch adjusted prices for ISK estimation (mining ores, industry products).
	// Non-blocking: if prices fail, dashboard still works with zero ISK estimates.
	var prices corp.PriceMap
	if provider.IsDemo() && s.demoCorpProvider.Load() != nil {
		prices = s.demoCorpProvider.Load().DemoPrices()
	} else {
		s.mu.RLock()
		ia := s.industryAnalyzer.Load()
		s.mu.RUnlock()
		if ia != nil {
			if adjusted, err := s.esi.GetAllAdjustedPrices(ia.IndustryCache); err == nil {
				prices = make(corp.PriceMap, len(adjusted))
				for k, v := range adjusted {
					prices[k] = v
				}
			} else {
				log.Printf("[CORP] Failed to fetch adjusted prices: %v (ISK estimates will be zero)", err)
			}
		}
	}

	dashboard, err := corp.BuildDashboard(provider, prices)
	if err != nil {
		writeError(w, 500, fmt.Sprintf("dashboard build failed: %v", err))
		return
	}

	writeJSON(w, dashboard)
}

func (s *Server) handleCorpMembers(w http.ResponseWriter, r *http.Request) {
	provider, err := s.corpProvider(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	members, err := provider.GetMembers()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}

	writeJSON(w, members)
}

func (s *Server) handleCorpWallets(w http.ResponseWriter, r *http.Request) {
	provider, err := s.corpProvider(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	wallets, err := provider.GetWallets()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}

	writeJSON(w, wallets)
}

func (s *Server) handleCorpJournal(w http.ResponseWriter, r *http.Request) {
	provider, err := s.corpProvider(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	division := 1
	if d := r.URL.Query().Get("division"); d != "" {
		if v, err := strconv.Atoi(d); err == nil && v >= 1 && v <= 7 {
			division = v
		}
	}
	days := 90
	if d := r.URL.Query().Get("days"); d != "" {
		if v, err := strconv.Atoi(d); err == nil && v > 0 {
			days = v
		}
	}

	journal, err := provider.GetJournal(division, days)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}

	writeJSON(w, journal)
}

func (s *Server) handleCorpOrders(w http.ResponseWriter, r *http.Request) {
	provider, err := s.corpProvider(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	orders, err := provider.GetOrders()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}

	writeJSON(w, orders)
}

func (s *Server) handleCorpIndustry(w http.ResponseWriter, r *http.Request) {
	provider, err := s.corpProvider(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	jobs, err := provider.GetIndustryJobs()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}

	writeJSON(w, jobs)
}

func (s *Server) handleCorpMining(w http.ResponseWriter, r *http.Request) {
	provider, err := s.corpProvider(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}

	entries, err := provider.GetMiningLedger()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}

	writeJSON(w, entries)
}
