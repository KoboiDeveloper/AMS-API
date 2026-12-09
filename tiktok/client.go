// Package tiktok — TikTok Shop Open API client (sign, token DB, multi-shop calls).
package tiktok

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultAPIHost  = "https://open-api.tiktokglobalshop.com"
	defaultAuthHost = "https://auth.tiktok-shops.com"
	defaultAuthPage = "https://services.tiktokshop.com/open/authorize"
	defaultRedirect = "https://portal.amscorp.id/dgs/dashboard"
	refreshSkewSec  = 6 * 3600 // refresh 6h sebelum expire
)

// Config credentials — set via Init or env (TIKTOK_*).
// ServiceID is required for seller authorize URL (different from AppKey).
type Config struct {
	AppKey      string
	AppSecret   string
	ServiceID   string
	APIHost     string
	AuthHost    string
	AuthPage    string
	RedirectURI string
}

var (
	cfgMu sync.RWMutex
	cfg   = Config{
		APIHost:     defaultAPIHost,
		AuthHost:    defaultAuthHost,
		AuthPage:    defaultAuthPage,
		RedirectURI: defaultRedirect,
	}
	httpClient = &http.Client{Timeout: 90 * time.Second}
)

// Init sets app credentials (call from main after loading config.yaml).
func Init(c Config) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if s := strings.TrimSpace(c.AppKey); s != "" {
		cfg.AppKey = s
	}
	if s := strings.TrimSpace(c.AppSecret); s != "" {
		cfg.AppSecret = s
	}
	if s := strings.TrimSpace(c.ServiceID); s != "" {
		cfg.ServiceID = s
	}
	if s := strings.TrimSpace(c.APIHost); s != "" {
		cfg.APIHost = strings.TrimRight(s, "/")
	}
	if s := strings.TrimSpace(c.AuthHost); s != "" {
		cfg.AuthHost = strings.TrimRight(s, "/")
	}
	if s := strings.TrimSpace(c.AuthPage); s != "" {
		cfg.AuthPage = strings.TrimRight(s, "/")
	}
	if s := strings.TrimSpace(c.RedirectURI); s != "" {
		cfg.RedirectURI = s
	}
}

func activeCfg() Config {
	cfgMu.RLock()
	c := cfg
	cfgMu.RUnlock()
	if c.AppKey == "" {
		c.AppKey = strings.TrimSpace(os.Getenv("TIKTOK_APP_KEY"))
	}
	if c.AppSecret == "" {
		c.AppSecret = strings.TrimSpace(os.Getenv("TIKTOK_APP_SECRET"))
	}
	if c.ServiceID == "" {
		c.ServiceID = strings.TrimSpace(os.Getenv("TIKTOK_SERVICE_ID"))
	}
	if v := strings.TrimSpace(os.Getenv("TIKTOK_API_HOST")); v != "" {
		c.APIHost = strings.TrimRight(v, "/")
	}
	if v := strings.TrimSpace(os.Getenv("TIKTOK_AUTH_HOST")); v != "" {
		c.AuthHost = strings.TrimRight(v, "/")
	}
	if v := strings.TrimSpace(os.Getenv("TIKTOK_REDIRECT_URI")); v != "" {
		c.RedirectURI = v
	}
	if c.APIHost == "" {
		c.APIHost = defaultAPIHost
	}
	if c.AuthHost == "" {
		c.AuthHost = defaultAuthHost
	}
	if c.AuthPage == "" {
		c.AuthPage = defaultAuthPage
	}
	if c.RedirectURI == "" {
		c.RedirectURI = defaultRedirect
	}
	return c
}

func sign(appSecret, path string, query map[string]string, body []byte) string {
	keys := make([]string, 0, len(query))
	for k := range query {
		if k == "sign" || k == "access_token" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(appSecret)
	b.WriteString(path)
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(query[k])
	}
	if len(body) > 0 {
		b.Write(body)
	}
	b.WriteString(appSecret)
	h := hmac.New(sha256.New, []byte(appSecret))
	h.Write([]byte(b.String()))
	return hex.EncodeToString(h.Sum(nil))
}

// ShopRow persisted in POS_SERVER.dbo.tiktok_shop_auth.
type ShopRow struct {
	ShopID          string
	ShopName        string
	ShopCipher      string
	BrandLabel      string
	AccessToken     string
	RefreshToken    string
	AccessExpireAt  time.Time
	RefreshExpireAt time.Time
	OpenID          string
	SellerName      string
	StatusAuth      string
	StatusToken     string
	AgeMinutes      int
}

// BrandLabelFromName maps TTS shop name → AMS brand label.
func BrandLabelFromName(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.Contains(n, "woman"):
		return "Celcius Woman"
	case strings.Contains(n, "mississippi"):
		return "Mississippi"
	case strings.Contains(n, "queensland"):
		return "Queensland"
	case strings.Contains(n, "celcius") || strings.Contains(n, "celsius"):
		return "Celcius Men"
	default:
		if strings.TrimSpace(name) == "" {
			return "TikTok"
		}
		return strings.TrimSpace(name)
	}
}

// EnsureSchema creates tiktok_shop_auth if missing.
func EnsureSchema(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
IF OBJECT_ID(N'dbo.tiktok_shop_auth', N'U') IS NULL
BEGIN
  CREATE TABLE dbo.tiktok_shop_auth (
    shop_id varchar(64) NOT NULL CONSTRAINT PK_tiktok_shop_auth PRIMARY KEY,
    shop_name nvarchar(200) NULL,
    shop_cipher nvarchar(256) NULL,
    brand_label nvarchar(100) NULL,
    access_token nvarchar(max) NULL,
    refresh_token nvarchar(max) NULL,
    access_expire_at datetime2 NULL,
    refresh_expire_at datetime2 NULL,
    open_id nvarchar(128) NULL,
    seller_name nvarchar(200) NULL,
    updated_at datetime2 NOT NULL CONSTRAINT DF_tiktok_shop_auth_upd DEFAULT (SYSUTCDATETIME()),
    created_at datetime2 NOT NULL CONSTRAINT DF_tiktok_shop_auth_cre DEFAULT (SYSUTCDATETIME())
  );
END`)
	return err
}

// ListShops returns authorized shops from DB.
func ListShops(ctx context.Context, db *sql.DB) ([]ShopRow, error) {
	_ = EnsureSchema(ctx, db)
	rows, err := db.QueryContext(ctx, `
SELECT shop_id, ISNULL(shop_name,''), ISNULL(shop_cipher,''), ISNULL(brand_label,''),
       ISNULL(access_token,''), ISNULL(refresh_token,''),
       ISNULL(access_expire_at, '1970-01-01'), ISNULL(refresh_expire_at, '1970-01-01'),
       ISNULL(open_id,''), ISNULL(seller_name,''),
       CASE WHEN NULLIF(LTRIM(RTRIM(access_token)),'') IS NULL THEN 'no' ELSE 'yes' END,
       CASE
         WHEN NULLIF(LTRIM(RTRIM(access_token)),'') IS NULL THEN ''
         WHEN access_expire_at IS NULL OR access_expire_at <= SYSUTCDATETIME() THEN 'TOKEN EXPIRED'
         ELSE 'TOKEN AKTIF'
       END,
       CASE WHEN access_expire_at IS NULL THEN 0
            ELSE DATEDIFF(MINUTE, updated_at, SYSUTCDATETIME()) END
FROM dbo.tiktok_shop_auth WITH (NOLOCK)
ORDER BY brand_label, shop_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ShopRow, 0)
	for rows.Next() {
		var r ShopRow
		if err := rows.Scan(
			&r.ShopID, &r.ShopName, &r.ShopCipher, &r.BrandLabel,
			&r.AccessToken, &r.RefreshToken,
			&r.AccessExpireAt, &r.RefreshExpireAt,
			&r.OpenID, &r.SellerName,
			&r.StatusAuth, &r.StatusToken, &r.AgeMinutes,
		); err != nil {
			return out, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadShop(ctx context.Context, db *sql.DB, shopID string) (*ShopRow, error) {
	shops, err := ListShops(ctx, db)
	if err != nil {
		return nil, err
	}
	shopID = strings.TrimSpace(shopID)
	for i := range shops {
		if shops[i].ShopID == shopID {
			return &shops[i], nil
		}
	}
	if shopID == "" && len(shops) == 1 {
		return &shops[0], nil
	}
	return nil, fmt.Errorf("shop_id tidak ditemukan / belum authorize")
}

func saveShopTokens(ctx context.Context, db *sql.DB, shops []ShopRow, access, refresh string, accessExp, refreshExp time.Time, openID, seller string) error {
	_ = EnsureSchema(ctx, db)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, s := range shops {
		label := strings.TrimSpace(s.BrandLabel)
		if label == "" {
			label = BrandLabelFromName(s.ShopName)
		}
		_, err := tx.ExecContext(ctx, `
MERGE dbo.tiktok_shop_auth AS t
USING (SELECT @id AS shop_id) AS s ON t.shop_id = s.shop_id
WHEN MATCHED THEN UPDATE SET
  shop_name = @name,
  shop_cipher = @cipher,
  brand_label = @label,
  access_token = @access,
  refresh_token = CASE WHEN NULLIF(LTRIM(RTRIM(@refresh)),'') IS NULL THEN t.refresh_token ELSE @refresh END,
  access_expire_at = @aexp,
  refresh_expire_at = @rexp,
  open_id = @oid,
  seller_name = @seller,
  updated_at = SYSUTCDATETIME()
WHEN NOT MATCHED THEN INSERT
  (shop_id, shop_name, shop_cipher, brand_label, access_token, refresh_token,
   access_expire_at, refresh_expire_at, open_id, seller_name)
VALUES
  (@id, @name, @cipher, @label, @access, @refresh, @aexp, @rexp, @oid, @seller);`,
			sql.Named("id", s.ShopID),
			sql.Named("name", s.ShopName),
			sql.Named("cipher", s.ShopCipher),
			sql.Named("label", label),
			sql.Named("access", access),
			sql.Named("refresh", refresh),
			sql.Named("aexp", accessExp),
			sql.Named("rexp", refreshExp),
			sql.Named("oid", openID),
			sql.Named("seller", seller),
		)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func updateAllTokens(ctx context.Context, db *sql.DB, access, refresh string, accessExp, refreshExp time.Time) error {
	_, err := db.ExecContext(ctx, `
UPDATE dbo.tiktok_shop_auth
SET access_token = @a,
    refresh_token = CASE WHEN NULLIF(LTRIM(RTRIM(@r)),'') IS NULL THEN refresh_token ELSE @r END,
    access_expire_at = @ae,
    refresh_expire_at = @re,
    updated_at = SYSUTCDATETIME()`,
		sql.Named("a", access),
		sql.Named("r", refresh),
		sql.Named("ae", accessExp),
		sql.Named("re", refreshExp),
	)
	return err
}

// AuthURL builds seller authorization URL.
// Uses Service ID from Partner Center (not App Key).
func AuthURL(state string) (string, error) {
	c := activeCfg()
	sid := strings.TrimSpace(c.ServiceID)
	if sid == "" {
		return "", fmt.Errorf("TIKTOK_SERVICE_ID / config.tiktok.service_id belum diisi (bukan app_key)")
	}
	q := url.Values{}
	q.Set("service_id", sid)
	if strings.TrimSpace(state) != "" {
		q.Set("state", state)
	}
	return c.AuthPage + "?" + q.Encode(), nil
}

type tokenData struct {
	AccessToken          string `json:"access_token"`
	AccessTokenExpireIn  int64  `json:"access_token_expire_in"`
	RefreshToken         string `json:"refresh_token"`
	RefreshTokenExpireIn int64  `json:"refresh_token_expire_in"`
	OpenID               string `json:"open_id"`
	SellerName           string `json:"seller_name"`
}

func parseTokenResp(raw []byte) (*tokenData, error) {
	var wrap struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, fmt.Errorf("parse token: %w", err)
	}
	if wrap.Code != 0 {
		msg := strings.TrimSpace(wrap.Message)
		if msg == "" {
			msg = string(raw)
		}
		return nil, fmt.Errorf("tiktok token: %s", msg)
	}
	var data tokenData
	if err := json.Unmarshal(wrap.Data, &data); err != nil {
		// some responses put tokens at top level
		_ = json.Unmarshal(raw, &data)
	}
	if strings.TrimSpace(data.AccessToken) == "" {
		return nil, fmt.Errorf("tiktok token: access_token kosong (%s)", string(raw))
	}
	return &data, nil
}

func unixExpire(v int64) time.Time {
	if v <= 0 {
		return time.Now().UTC().Add(7 * 24 * time.Hour)
	}
	// absolute unix seconds (TTS convention)
	if v > 1_000_000_000 {
		return time.Unix(v, 0).UTC()
	}
	return time.Now().UTC().Add(time.Duration(v) * time.Second)
}

// ExchangeCode exchanges auth code for tokens and syncs authorized shops.
func ExchangeCode(ctx context.Context, db *sql.DB, code string) ([]ShopRow, error) {
	c := activeCfg()
	if c.AppKey == "" || c.AppSecret == "" {
		return nil, fmt.Errorf("app_key / app_secret belum diisi")
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, fmt.Errorf("auth code kosong")
	}
	q := url.Values{}
	q.Set("app_key", c.AppKey)
	q.Set("app_secret", c.AppSecret)
	q.Set("auth_code", code)
	q.Set("grant_type", "authorized_code")
	u := c.AuthHost + "/api/v2/token/get?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	tok, err := parseTokenResp(raw)
	if err != nil {
		return nil, err
	}
	shops, err := fetchAuthorizedShops(ctx, c, tok.AccessToken)
	if err != nil {
		return nil, err
	}
	if len(shops) == 0 {
		return nil, fmt.Errorf("tidak ada shop terotorisasi")
	}
	aexp := unixExpire(tok.AccessTokenExpireIn)
	rexp := unixExpire(tok.RefreshTokenExpireIn)
	if err := saveShopTokens(ctx, db, shops, tok.AccessToken, tok.RefreshToken, aexp, rexp, tok.OpenID, tok.SellerName); err != nil {
		return nil, err
	}
	return ListShops(ctx, db)
}

func refreshAccessToken(ctx context.Context, c Config, refreshToken string) (*tokenData, error) {
	q := url.Values{}
	q.Set("app_key", c.AppKey)
	q.Set("app_secret", c.AppSecret)
	q.Set("refresh_token", refreshToken)
	q.Set("grant_type", "refresh_token")
	u := c.AuthHost + "/api/v2/token/refresh?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return parseTokenResp(raw)
}

func fetchAuthorizedShops(ctx context.Context, c Config, accessToken string) ([]ShopRow, error) {
	path := "/authorization/202309/shops"
	out, err := doSigned(ctx, c, http.MethodGet, path, accessToken, "", nil, nil)
	if err != nil {
		return nil, err
	}
	data, _ := out["data"].(map[string]interface{})
	list, _ := data["shops"].([]interface{})
	shops := make([]ShopRow, 0, len(list))
	for _, it := range list {
		m, _ := it.(map[string]interface{})
		if m == nil {
			continue
		}
		id := stringify(m["id"])
		if id == "" {
			id = stringify(m["shop_id"])
		}
		name := stringify(m["name"])
		if name == "" {
			name = stringify(m["shop_name"])
		}
		cipher := stringify(m["cipher"])
		if cipher == "" {
			cipher = stringify(m["shop_cipher"])
		}
		if id == "" {
			continue
		}
		shops = append(shops, ShopRow{
			ShopID:     id,
			ShopName:   name,
			ShopCipher: cipher,
			BrandLabel: BrandLabelFromName(name),
		})
	}
	return shops, nil
}

func stringify(v interface{}) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return strconv.FormatInt(int64(t), 10)
	case json.Number:
		return t.String()
	default:
		if v == nil {
			return ""
		}
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

// EnsureAccessToken returns usable access token + shop cipher for shopID.
func EnsureAccessToken(ctx context.Context, db *sql.DB, shopID string) (access, cipher string, err error) {
	c := activeCfg()
	if c.AppKey == "" || c.AppSecret == "" {
		return "", "", fmt.Errorf("app_key / app_secret belum diisi")
	}
	row, err := loadShop(ctx, db, shopID)
	if err != nil {
		return "", "", err
	}
	if row.StatusAuth != "yes" || row.AccessToken == "" {
		return "", "", fmt.Errorf("toko belum terhubung — autentikasi TikTok dulu")
	}
	needRefresh := row.AccessExpireAt.IsZero() || time.Now().UTC().After(row.AccessExpireAt.Add(-time.Duration(refreshSkewSec)*time.Second))
	if !needRefresh {
		return row.AccessToken, row.ShopCipher, nil
	}
	if strings.TrimSpace(row.RefreshToken) == "" {
		return "", row.ShopCipher, fmt.Errorf("token kedaluwarsa dan refresh_token kosong — autentikasi ulang")
	}
	tok, err := refreshAccessToken(ctx, c, row.RefreshToken)
	if err != nil {
		return "", row.ShopCipher, err
	}
	aexp := unixExpire(tok.AccessTokenExpireIn)
	rexp := unixExpire(tok.RefreshTokenExpireIn)
	if err := updateAllTokens(ctx, db, tok.AccessToken, tok.RefreshToken, aexp, rexp); err != nil {
		return "", row.ShopCipher, fmt.Errorf("gagal simpan token: %w", err)
	}
	return tok.AccessToken, row.ShopCipher, nil
}

func doSigned(ctx context.Context, c Config, method, path, accessToken, shopCipher string, query map[string]string, body []byte) (map[string]interface{}, error) {
	if query == nil {
		query = map[string]string{}
	}
	query["app_key"] = c.AppKey
	query["timestamp"] = strconv.FormatInt(time.Now().Unix(), 10)
	if strings.TrimSpace(shopCipher) != "" {
		query["shop_cipher"] = shopCipher
	}
	query["sign"] = sign(c.AppSecret, path, query, body)

	vals := url.Values{}
	for k, v := range query {
		vals.Set(k, v)
	}
	u := c.APIHost + path + "?" + vals.Encode()
	var rdr io.Reader
	if len(body) > 0 {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if accessToken != "" {
		req.Header.Set("x-tts-access-token", accessToken)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]interface{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("parse tiktok response: %w", err)
	}
	code := 0
	switch v := out["code"].(type) {
	case float64:
		code = int(v)
	case json.Number:
		code, _ = strconv.Atoi(v.String())
	}
	if code != 0 {
		msg, _ := out["message"].(string)
		if strings.TrimSpace(msg) == "" {
			msg = string(raw)
		}
		return out, fmt.Errorf("tiktok: %s", msg)
	}
	return out, nil
}

// CallJSON shop-scoped signed request.
func CallJSON(ctx context.Context, db *sql.DB, shopID, method, path string, query map[string]string, bodyObj interface{}) (map[string]interface{}, error) {
	c := activeCfg()
	access, cipher, err := EnsureAccessToken(ctx, db, shopID)
	if err != nil {
		return nil, err
	}
	var body []byte
	if bodyObj != nil {
		body, err = json.Marshal(bodyObj)
		if err != nil {
			return nil, err
		}
	}
	return doSigned(ctx, c, method, path, access, cipher, query, body)
}

// SearchOrders POST /order/202309/orders/search
func SearchOrders(ctx context.Context, db *sql.DB, shopID string, fromUnix, toUnix int64, status, pageToken string, pageSize int) (map[string]interface{}, error) {
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 50
	}
	q := map[string]string{
		"page_size":  strconv.Itoa(pageSize),
		"sort_field": "update_time",
		"sort_order": "DESC",
	}
	if pageToken != "" {
		q["page_token"] = pageToken
	}
	body := map[string]interface{}{
		"update_time_ge": fromUnix,
		"update_time_lt": toUnix + 1,
	}
	if st := strings.TrimSpace(status); st != "" && !strings.EqualFold(st, "ALL") {
		body["order_status"] = st
	}
	return CallJSON(ctx, db, shopID, http.MethodPost, "/order/202309/orders/search", q, body)
}

// GetOrdersByIDs GET /order/202309/orders?ids=
func GetOrdersByIDs(ctx context.Context, db *sql.DB, shopID string, ids []string) (map[string]interface{}, error) {
	if len(ids) == 0 {
		return map[string]interface{}{"data": map[string]interface{}{"orders": []interface{}{}}}, nil
	}
	q := map[string]string{
		"ids": strings.Join(ids, ","),
	}
	return CallJSON(ctx, db, shopID, http.MethodGet, "/order/202309/orders", q, nil)
}

// SearchProducts POST /product/202309/products/search
// status: ALL | DRAFT | PENDING | FAILED | ACTIVATE | SELLER_DEACTIVATED | PLATFORM_DEACTIVATED | FREEZE | DELETED
func SearchProducts(ctx context.Context, db *sql.DB, shopID, pageToken string, pageSize int, status string) (map[string]interface{}, error) {
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 50
	}
	st := strings.TrimSpace(strings.ToUpper(status))
	if st == "" {
		st = "ACTIVATE"
	}
	q := map[string]string{"page_size": strconv.Itoa(pageSize)}
	if pageToken != "" {
		q["page_token"] = pageToken
	}
	body := map[string]interface{}{"status": st}
	return CallJSON(ctx, db, shopID, http.MethodPost, "/product/202309/products/search", q, body)
}

// GetProduct GET /product/202309/products/{product_id}
func GetProduct(ctx context.Context, db *sql.DB, shopID, productID string) (map[string]interface{}, error) {
	pid := strings.TrimSpace(productID)
	if pid == "" {
		return nil, fmt.Errorf("product_id kosong")
	}
	return CallJSON(ctx, db, shopID, http.MethodGet, "/product/202309/products/"+pid, nil, nil)
}

// SearchReturns POST /return_refund/202309/returns/search
// Periode create_time hanya dikirim jika fromUnix atau toUnix > 0 (lookup by order/return ID tanpa periode).
func SearchReturns(ctx context.Context, db *sql.DB, shopID string, fromUnix, toUnix int64, orderIDs, returnIDs []string, pageToken string, pageSize int) (map[string]interface{}, error) {
	if pageSize <= 0 || pageSize > 50 {
		pageSize = 50
	}
	q := map[string]string{"page_size": strconv.Itoa(pageSize)}
	if pageToken != "" {
		q["page_token"] = pageToken
	}
	body := map[string]interface{}{}
	if fromUnix > 0 || toUnix > 0 {
		body["create_time_ge"] = fromUnix
		body["create_time_lt"] = toUnix + 1
	}
	if len(orderIDs) > 0 {
		body["order_ids"] = orderIDs
	}
	if len(returnIDs) > 0 {
		body["return_ids"] = returnIDs
	}
	return CallJSON(ctx, db, shopID, http.MethodPost, "/return_refund/202309/returns/search", q, body)
}

// OrderSettlements GET /finance/202309/orders/{order_id}/statement_transactions
func OrderSettlements(ctx context.Context, db *sql.DB, shopID, orderID string) (map[string]interface{}, error) {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return nil, fmt.Errorf("order_id wajib")
	}
	path := "/finance/202309/orders/" + url.PathEscape(orderID) + "/statement_transactions"
	return CallJSON(ctx, db, shopID, http.MethodGet, path, map[string]string{}, nil)
}

// TokenStatusSummary for banner UI.
func TokenStatusSummary(ctx context.Context, db *sql.DB) (map[string]interface{}, error) {
	shops, err := ListShops(ctx, db)
	if err != nil {
		return nil, err
	}
	authURL, _ := AuthURL("dgs")
	anyOK := false
	anyAuth := false
	for _, s := range shops {
		if s.StatusAuth == "yes" {
			anyAuth = true
		}
		if s.StatusToken == "TOKEN AKTIF" {
			anyOK = true
		}
	}
	statusAuth := "no"
	statusToken := ""
	if anyAuth {
		statusAuth = "yes"
	}
	if anyOK {
		statusToken = "TOKEN AKTIF"
	} else if anyAuth {
		statusToken = "TOKEN EXPIRED"
	}
	list := make([]map[string]interface{}, 0, len(shops))
	for _, s := range shops {
		list = append(list, map[string]interface{}{
			"shop_id":      s.ShopID,
			"shop_name":    s.ShopName,
			"brand_label":  s.BrandLabel,
			"status_auth":  s.StatusAuth,
			"status_token": s.StatusToken,
			"seller_name":  s.SellerName,
		})
	}
	return map[string]interface{}{
		"status_auth":  statusAuth,
		"status_token": statusToken,
		"shop_count":   len(shops),
		"shops":        list,
		"auth_url":     authURL,
		"has_refresh":  anyAuth,
	}, nil
}
