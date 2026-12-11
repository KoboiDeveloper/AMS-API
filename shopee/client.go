// Package shopee — Open API v2 client (sign, token DB, shop calls).
package shopee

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
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultHost      = "https://partner.shopeemobile.com"
	defaultPartnerID = 2011595
	defaultShopID    = 56547435
	tokenTTLMinutes  = 240
	refreshSkewMin   = 30 // refresh sebelum benar-benar habis
)

// Config credentials — set via Init or env (SHOPEE_*).
type Config struct {
	PartnerID  int
	PartnerKey string
	Host       string
	ShopID     int
}

var (
	cfgMu sync.RWMutex
	cfg   = Config{
		PartnerID:  defaultPartnerID,
		PartnerKey: "",
		Host:       defaultHost,
		ShopID:     defaultShopID,
	}
	httpClient = &http.Client{Timeout: 60 * time.Second}
)

// Init sets partner credentials (call from main after loading config.yaml).
func Init(c Config) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if c.PartnerID > 0 {
		cfg.PartnerID = c.PartnerID
	}
	if strings.TrimSpace(c.PartnerKey) != "" {
		cfg.PartnerKey = strings.TrimSpace(c.PartnerKey)
	}
	if strings.TrimSpace(c.Host) != "" {
		cfg.Host = strings.TrimRight(strings.TrimSpace(c.Host), "/")
	}
	if c.ShopID > 0 {
		cfg.ShopID = c.ShopID
	}
}

func activeCfg() Config {
	cfgMu.RLock()
	c := cfg
	cfgMu.RUnlock()
	if c.PartnerKey == "" {
		c.PartnerKey = strings.TrimSpace(os.Getenv("SHOPEE_PARTNER_KEY"))
	}
	if v := strings.TrimSpace(os.Getenv("SHOPEE_PARTNER_ID")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			c.PartnerID = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("SHOPEE_HOST")); v != "" {
		c.Host = strings.TrimRight(v, "/")
	}
	if v := strings.TrimSpace(os.Getenv("SHOPEE_SHOP_ID")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			c.ShopID = n
		}
	}
	return c
}

func sign(partnerKey, base string) string {
	h := hmac.New(sha256.New, []byte(partnerKey))
	h.Write([]byte(base))
	return hex.EncodeToString(h.Sum(nil))
}

// TokenRow from SPACEX.dbo.callback_authorization.
type TokenRow struct {
	ShopID       int
	AccessToken  string
	RefreshToken string
	StatusAuth   string
	StatusToken  string
	AgeMinutes   int
}

// LoadToken reads latest shop auth row. db = POS connection (can query SPACEX).
func LoadToken(ctx context.Context, db *sql.DB) (*TokenRow, error) {
	row := &TokenRow{StatusAuth: "no"}
	err := db.QueryRowContext(ctx, `
SELECT TOP 1
  ISNULL(SHOP_ID, 0),
  ISNULL(ACCESS_TOKEN, ''),
  ISNULL(REFRESH_TOKEN, ''),
  DATEDIFF(MINUTE, COALESCE(ACCESS_TOKEN_DATE, CREATE_AT), GETDATE()),
  CASE WHEN DATEDIFF(MINUTE, COALESCE(ACCESS_TOKEN_DATE, CREATE_AT), GETDATE()) > 240
       THEN 'TOKEN EXPIRED' ELSE 'TOKEN AKTIF' END
FROM SPACEX.dbo.callback_authorization WITH (NOLOCK)
ORDER BY CREATE_AT DESC`).Scan(
		&row.ShopID, &row.AccessToken, &row.RefreshToken, &row.AgeMinutes, &row.StatusToken,
	)
	if err == sql.ErrNoRows {
		return row, nil
	}
	if err != nil {
		return row, err
	}
	row.StatusAuth = "yes"
	if strings.TrimSpace(row.AccessToken) == "" {
		row.StatusAuth = "no"
		row.StatusToken = ""
	}
	return row, nil
}

func saveTokens(ctx context.Context, db *sql.DB, access, refresh string) error {
	_, err := db.ExecContext(ctx, `
UPDATE SPACEX.dbo.callback_authorization
SET ACCESS_TOKEN = @a,
    ACCESS_TOKEN_DATE = GETDATE(),
    REFRESH_TOKEN = CASE WHEN NULLIF(LTRIM(RTRIM(@r)), '') IS NULL THEN REFRESH_TOKEN ELSE @r END
WHERE ID = (SELECT TOP 1 ID FROM SPACEX.dbo.callback_authorization ORDER BY CREATE_AT DESC)`,
		sql.Named("a", access),
		sql.Named("r", refresh),
	)
	return err
}

// EnsureAccessToken returns a usable access token (refresh if near expiry).
func EnsureAccessToken(ctx context.Context, db *sql.DB) (accessToken string, shopID int, err error) {
	c := activeCfg()
	if c.PartnerKey == "" {
		return "", 0, fmt.Errorf("SHOPEE_PARTNER_KEY / config.shopee.partner_key belum diisi")
	}
	tok, err := LoadToken(ctx, db)
	if err != nil {
		return "", 0, err
	}
	if tok.StatusAuth != "yes" || tok.AccessToken == "" {
		return "", 0, fmt.Errorf("toko belum terhubung / token kosong — autentikasi shop dulu")
	}
	shopID = tok.ShopID
	if shopID <= 0 {
		shopID = c.ShopID
	}
	needRefresh := tok.AgeMinutes >= (tokenTTLMinutes - refreshSkewMin)
	if !needRefresh {
		return tok.AccessToken, shopID, nil
	}
	if strings.TrimSpace(tok.RefreshToken) == "" {
		return "", shopID, fmt.Errorf("token kedaluwarsa dan refresh_token kosong — autentikasi ulang shop")
	}
	access, refresh, err := refreshAccessToken(ctx, c, shopID, tok.RefreshToken)
	if err != nil {
		return "", shopID, err
	}
	if err := saveTokens(ctx, db, access, refresh); err != nil {
		return "", shopID, fmt.Errorf("gagal simpan token: %w", err)
	}
	return access, shopID, nil
}

func refreshAccessToken(ctx context.Context, c Config, shopID int, refreshToken string) (access, refresh string, err error) {
	path := "/api/v2/auth/access_token/get"
	ts := time.Now().Unix()
	base := fmt.Sprintf("%d%s%d", c.PartnerID, path, ts)
	sg := sign(c.PartnerKey, base)
	u := fmt.Sprintf("%s%s?partner_id=%d&timestamp=%d&sign=%s", c.Host, path, c.PartnerID, ts, sg)
	body, _ := json.Marshal(map[string]interface{}{
		"refresh_token": refreshToken,
		"partner_id":    c.PartnerID,
		"shop_id":       shopID,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out struct {
		Error        string `json:"error"`
		Message      string `json:"message"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(raw, &out)
	if out.AccessToken == "" {
		msg := strings.TrimSpace(out.Message)
		if msg == "" {
			msg = strings.TrimSpace(out.Error)
		}
		if msg == "" {
			msg = string(raw)
		}
		return "", "", fmt.Errorf("refresh token gagal: %s", msg)
	}
	return out.AccessToken, out.RefreshToken, nil
}

// ExchangeAuthCode menukar code callback otorisasi Shopee (redirect portal) menjadi access & refresh token.
// Penukaran dilakukan dulu; baru baris callback dicatat dan token disimpan ke baris itu.
// Jika penukaran gagal, token lama tidak tersentuh.
func ExchangeAuthCode(ctx context.Context, db *sql.DB, code string, shopID int) error {
	c := activeCfg()
	code = strings.TrimSpace(code)
	if c.PartnerKey == "" {
		return fmt.Errorf("partner_key Shopee belum diisi")
	}
	if code == "" || shopID <= 0 {
		return fmt.Errorf("code dan shop_id wajib diisi")
	}

	path := "/api/v2/auth/token/get"
	ts := time.Now().Unix()
	base := fmt.Sprintf("%d%s%d", c.PartnerID, path, ts)
	sg := sign(c.PartnerKey, base)
	u := fmt.Sprintf("%s%s?partner_id=%d&timestamp=%d&sign=%s", c.Host, path, c.PartnerID, ts, sg)
	body, _ := json.Marshal(map[string]interface{}{
		"code":       code,
		"shop_id":    shopID,
		"partner_id": c.PartnerID,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out struct {
		Error        string `json:"error"`
		Message      string `json:"message"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(raw, &out)
	if out.AccessToken == "" {
		msg := strings.TrimSpace(out.Message)
		if msg == "" {
			msg = strings.TrimSpace(out.Error)
		}
		if msg == "" {
			msg = string(raw)
		}
		return fmt.Errorf("tukar code gagal: %s", msg)
	}

	// Catat callback di SP lama (baris terbaru untuk LoadToken), lalu isi token ke baris tersebut.
	var jsonResult string
	rows, err := db.QueryContext(ctx, "xsp_app_shopee_auth_callback_insert",
		sql.Named("p_code", code),
		sql.Named("p_shop_id", strconv.Itoa(shopID)),
		sql.Named("bitparam", sql.Out{Dest: &jsonResult}))
	if err != nil {
		return fmt.Errorf("simpan callback gagal: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
	}
	var res map[string]interface{}
	if err := json.Unmarshal([]byte(jsonResult), &res); err != nil || fmt.Sprint(res["responseCode"]) != "2002500" {
		return fmt.Errorf("simpan callback gagal: %s", strings.TrimSpace(jsonResult))
	}

	if err := saveTokens(ctx, db, out.AccessToken, out.RefreshToken); err != nil {
		return fmt.Errorf("gagal simpan token: %w", err)
	}
	return nil
}

// GetJSON calls a shop-level GET API and returns parsed JSON map.
func GetJSON(ctx context.Context, db *sql.DB, apiPath string, query url.Values) (map[string]interface{}, error) {
	c := activeCfg()
	access, shopID, err := EnsureAccessToken(ctx, db)
	if err != nil {
		return nil, err
	}
	ts := time.Now().Unix()
	base := fmt.Sprintf("%d%s%d%s%d", c.PartnerID, apiPath, ts, access, shopID)
	sg := sign(c.PartnerKey, base)
	if query == nil {
		query = url.Values{}
	}
	query.Set("partner_id", strconv.Itoa(c.PartnerID))
	query.Set("timestamp", strconv.FormatInt(ts, 10))
	query.Set("access_token", access)
	query.Set("shop_id", strconv.Itoa(shopID))
	query.Set("sign", sg)
	u := c.Host + apiPath + "?" + query.Encode()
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
	var out map[string]interface{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("parse shopee response: %w", err)
	}
	if errMsg, _ := out["error"].(string); strings.TrimSpace(errMsg) != "" {
		msg, _ := out["message"].(string)
		if strings.TrimSpace(msg) == "" {
			msg = errMsg
		}
		return out, fmt.Errorf("shopee: %s", msg)
	}
	return out, nil
}

// AuthPartnerURL builds shop authorization URL for linking.
func AuthPartnerURL(redirect string) (string, error) {
	c := activeCfg()
	if c.PartnerKey == "" {
		return "", fmt.Errorf("partner key belum diisi")
	}
	path := "/api/v2/shop/auth_partner"
	ts := time.Now().Unix()
	base := fmt.Sprintf("%d%s%d", c.PartnerID, path, ts)
	sg := sign(c.PartnerKey, base)
	q := url.Values{}
	q.Set("partner_id", strconv.Itoa(c.PartnerID))
	q.Set("timestamp", strconv.FormatInt(ts, 10))
	q.Set("sign", sg)
	q.Set("redirect", redirect)
	return c.Host + path + "?" + q.Encode(), nil
}
