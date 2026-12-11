package controllers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"GOamsAPI/database"
	"GOamsAPI/shopee"
)

const dgsShopeeTO = 90 * time.Second

func dgsShopeeCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), dgsShopeeTO)
}

func dgsShopeeDateUnix(s string, endOfDay bool) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("tanggal kosong")
	}
	layouts := []string{"2006-01-02", "02/01/2006", "2006-01-02 15:04:05"}
	var t time.Time
	var err error
	for _, l := range layouts {
		t, err = time.ParseInLocation(l, s, time.Local)
		if err == nil {
			break
		}
	}
	if err != nil {
		return 0, fmt.Errorf("format tanggal tidak valid: %s", s)
	}
	if endOfDay && len(s) <= 10 {
		t = t.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
	}
	return t.Unix(), nil
}

// DgsShopeeTokenStatusHandler — GET /dgs/mp/shopee/token-status
func DgsShopeeTokenStatusHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsShopeeCtx(r)
		defer cancel()
		tok, err := shopee.LoadToken(ctx, database.Instance)
		if err != nil {
			dgsSQLErr(w, "shopee token", err)
			return
		}
		authURL := ""
		if tok.StatusAuth != "yes" || tok.StatusToken == "TOKEN EXPIRED" {
			if u, e := shopee.AuthPartnerURL("https://portal.amscorp.id/dgs/dashboard"); e == nil {
				authURL = u
			}
		}
		dgsOK(w, map[string]interface{}{
			"status_auth":  tok.StatusAuth,
			"status_token": tok.StatusToken,
			"shop_id":      tok.ShopID,
			"age_minutes":  tok.AgeMinutes,
			"has_refresh":  strings.TrimSpace(tok.RefreshToken) != "",
			"auth_url":     authURL,
		}, nil)
	})
}

// DgsShopeeAuthCodeHandler — POST /dgs/mp/shopee/auth-code {code, shop_id}
// Dipanggil portal setelah Shopee redirect ke /dgs/dashboard?code=&shop_id=.
func DgsShopeeAuthCodeHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsShopeeCtx(r)
		defer cancel()
		var body struct {
			Code   string `json:"code"`
			ShopID string `json:"shop_id"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
			dgsBad(w, "body tidak valid")
			return
		}
		code := strings.TrimSpace(body.Code)
		shopID, err := strconv.Atoi(strings.TrimSpace(body.ShopID))
		if code == "" || err != nil || shopID <= 0 {
			dgsBad(w, "code dan shop_id wajib diisi")
			return
		}
		if err := shopee.ExchangeAuthCode(ctx, database.Instance, code, shopID); err != nil {
			dgsFail(w, "5022500", err.Error())
			return
		}
		dgsOK(w, map[string]interface{}{
			"status_auth": "yes",
			"shop_id":     shopID,
		}, nil)
	})
}

// DgsShopeeOrdersHandler — GET /dgs/mp/shopee/orders?from=&to=&status=
func DgsShopeeOrdersHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsShopeeCtx(r)
		defer cancel()
		q := r.URL.Query()
		fromStr := strings.TrimSpace(q.Get("from"))
		toStr := strings.TrimSpace(q.Get("to"))
		if fromStr == "" || toStr == "" {
			dgsBad(w, "from dan to wajib (YYYY-MM-DD)")
			return
		}
		timeFrom, err := dgsShopeeDateUnix(fromStr, false)
		if err != nil {
			dgsBad(w, err.Error())
			return
		}
		timeTo, err := dgsShopeeDateUnix(toStr, true)
		if err != nil {
			dgsBad(w, err.Error())
			return
		}
		if timeTo < timeFrom {
			dgsBad(w, "to harus >= from")
			return
		}
		// Shopee limit: max 15 hari per request — potong otomatis ke 15 hari terakhir dari to.
		if timeTo-timeFrom > 15*24*3600 {
			timeFrom = timeTo - 15*24*3600
		}
		status := strings.TrimSpace(q.Get("status"))
		if status == "" || status == "0" || strings.EqualFold(status, "ALL") {
			status = ""
		}

		var orderSNs []string
		statuses := []string{status}
		if status == "" {
			statuses = []string{
				"UNPAID", "READY_TO_SHIP", "PROCESSED", "SHIPPED",
				"COMPLETED", "IN_CANCEL", "CANCELLED", "INVOICE_PENDING",
			}
		}
		seen := map[string]struct{}{}
		for _, st := range statuses {
			p := url.Values{}
			p.Set("page_size", "50")
			p.Set("time_range_field", "update_time")
			p.Set("time_from", strconv.FormatInt(timeFrom, 10))
			p.Set("time_to", strconv.FormatInt(timeTo, 10))
			p.Set("response_optional_fields", "order_status")
			p.Set("order_status", st)
			cursor := ""
			for page := 0; page < 10; page++ {
				if cursor != "" {
					p.Set("cursor", cursor)
				}
				raw, err := shopee.GetJSON(ctx, database.Instance, "/api/v2/order/get_order_list", p)
				if err != nil {
					dgsFail(w, "5022500", err.Error())
					return
				}
				resp, _ := raw["response"].(map[string]interface{})
				if resp == nil {
					break
				}
				list, _ := resp["order_list"].([]interface{})
				for _, it := range list {
					m, _ := it.(map[string]interface{})
					sn, _ := m["order_sn"].(string)
					if sn == "" {
						continue
					}
					if _, ok := seen[sn]; ok {
						continue
					}
					seen[sn] = struct{}{}
					orderSNs = append(orderSNs, sn)
				}
				more, _ := resp["more"].(bool)
				next, _ := resp["next_cursor"].(string)
				if !more || next == "" {
					break
				}
				cursor = next
			}
		}

		details := make([]interface{}, 0, len(orderSNs))
		for i := 0; i < len(orderSNs); i += 50 {
			end := i + 50
			if end > len(orderSNs) {
				end = len(orderSNs)
			}
			batch := strings.Join(orderSNs[i:end], ",")
			dq := url.Values{}
			dq.Set("order_sn_list", batch)
			dq.Set("response_optional_fields",
				"buyer_username,item_list,buyer_cancel_reason,cancel_by,cancel_reason,shipping_carrier,payment_method,total_amount,ship_by_date,update_time")
			raw, err := shopee.GetJSON(ctx, database.Instance, "/api/v2/order/get_order_detail", dq)
			if err != nil {
				dgsFail(w, "5022500", err.Error())
				return
			}
			resp, _ := raw["response"].(map[string]interface{})
			if resp == nil {
				continue
			}
			list, _ := resp["order_list"].([]interface{})
			details = append(details, list...)
		}

		dgsOK(w, map[string]interface{}{
			"count":  len(details),
			"orders": details,
			"from":   fromStr,
			"to":     toStr,
			"status": q.Get("status"),
		}, nil)
	})
}

// DgsShopeeReturnsHandler — GET /dgs/mp/shopee/returns?from=&to=&page_size=
func DgsShopeeReturnsHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsShopeeCtx(r)
		defer cancel()
		q := r.URL.Query()
		fromStr := strings.TrimSpace(q.Get("from"))
		toStr := strings.TrimSpace(q.Get("to"))
		if fromStr == "" || toStr == "" {
			// default 15 hari
			to := time.Now()
			from := to.AddDate(0, 0, -14)
			fromStr = from.Format("2006-01-02")
			toStr = to.Format("2006-01-02")
		}
		timeFrom, err := dgsShopeeDateUnix(fromStr, false)
		if err != nil {
			dgsBad(w, err.Error())
			return
		}
		timeTo, err := dgsShopeeDateUnix(toStr, true)
		if err != nil {
			dgsBad(w, err.Error())
			return
		}
		pageSize := strings.TrimSpace(q.Get("page_size"))
		if pageSize == "" {
			pageSize = "50"
		}
		params := url.Values{}
		params.Set("page_no", "1")
		params.Set("page_size", pageSize)
		params.Set("create_time_from", strconv.FormatInt(timeFrom, 10))
		params.Set("create_time_to", strconv.FormatInt(timeTo, 10))
		raw, err := shopee.GetJSON(ctx, database.Instance, "/api/v2/returns/get_return_list", params)
		if err != nil {
			dgsFail(w, "5022500", err.Error())
			return
		}
		resp, _ := raw["response"].(map[string]interface{})
		list := []interface{}{}
		if resp != nil {
			if l, ok := resp["return"].([]interface{}); ok {
				list = l
			} else if l, ok := resp["return_list"].([]interface{}); ok {
				list = l
			}
		}
		dgsOK(w, map[string]interface{}{
			"count":   len(list),
			"returns": list,
			"from":    fromStr,
			"to":      toStr,
			"raw":     resp,
		}, nil)
	})
}

// DgsShopeeEscrowHandler — GET /dgs/mp/shopee/escrow?order_sn=
func DgsShopeeEscrowHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsShopeeCtx(r)
		defer cancel()
		orderSN := strings.TrimSpace(r.URL.Query().Get("order_sn"))
		if orderSN == "" {
			dgsBad(w, "order_sn wajib")
			return
		}
		params := url.Values{}
		params.Set("order_sn", orderSN)
		raw, err := shopee.GetJSON(ctx, database.Instance, "/api/v2/payment/get_escrow_detail", params)
		if err != nil {
			dgsFail(w, "5022500", err.Error())
			return
		}
		dgsOK(w, raw["response"], nil)
	})
}

// DgsShopeeItemsHandler — GET /dgs/mp/shopee/items?offset=&page_size=
func DgsShopeeItemsHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsShopeeCtx(r)
		defer cancel()
		q := r.URL.Query()
		offset := strings.TrimSpace(q.Get("offset"))
		if offset == "" {
			offset = "0"
		}
		pageSize := strings.TrimSpace(q.Get("page_size"))
		if pageSize == "" {
			pageSize = "50"
		}
		params := url.Values{}
		params.Set("offset", offset)
		params.Set("page_size", pageSize)
		params.Set("item_status", "NORMAL")
		raw, err := shopee.GetJSON(ctx, database.Instance, "/api/v2/product/get_item_list", params)
		if err != nil {
			dgsFail(w, "5022500", err.Error())
			return
		}
		resp, _ := raw["response"].(map[string]interface{})
		itemIDs := []string{}
		if resp != nil {
			if items, ok := resp["item"].([]interface{}); ok {
				for _, it := range items {
					m, _ := it.(map[string]interface{})
					switch v := m["item_id"].(type) {
					case float64:
						itemIDs = append(itemIDs, strconv.FormatInt(int64(v), 10))
					case string:
						itemIDs = append(itemIDs, v)
					}
				}
			}
		}
		var details interface{}
		if len(itemIDs) > 0 {
			// max 50
			if len(itemIDs) > 50 {
				itemIDs = itemIDs[:50]
			}
			dq := url.Values{}
			dq.Set("item_id_list", strings.Join(itemIDs, ","))
			draw, err := shopee.GetJSON(ctx, database.Instance, "/api/v2/product/get_item_base_info", dq)
			if err == nil {
				if dresp, ok := draw["response"].(map[string]interface{}); ok {
					details = dresp["item_list"]
				}
			}
		}
		dgsOK(w, map[string]interface{}{
			"list":    resp,
			"details": details,
		}, nil)
	})
}
