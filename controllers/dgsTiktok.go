package controllers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"GOamsAPI/database"
	"GOamsAPI/tiktok"
)

const dgsTiktokTO = 120 * time.Second

func dgsTiktokCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), dgsTiktokTO)
}

func dgsTiktokDateUnix(s string, endOfDay bool) (int64, error) {
	return dgsShopeeDateUnix(s, endOfDay)
}

// DgsTiktokTokenStatusHandler — GET /dgs/mp/tiktok/token-status
func DgsTiktokTokenStatusHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsTiktokCtx(r)
		defer cancel()
		sum, err := tiktok.TokenStatusSummary(ctx, database.Instance)
		if err != nil {
			dgsSQLErr(w, "tiktok token", err)
			return
		}
		dgsOK(w, sum, nil)
	})
}

// DgsTiktokAuthExchangeHandler — POST /dgs/mp/tiktok/auth/exchange {code}
func DgsTiktokAuthExchangeHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsTiktokCtx(r)
		defer cancel()
		code := strings.TrimSpace(r.URL.Query().Get("code"))
		if code == "" {
			raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			var body struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(raw, &body)
			code = strings.TrimSpace(body.Code)
		}
		if code == "" {
			dgsBad(w, "code wajib")
			return
		}
		shops, err := tiktok.ExchangeCode(ctx, database.Instance, code)
		if err != nil {
			dgsFail(w, "5022500", err.Error())
			return
		}
		list := make([]map[string]interface{}, 0, len(shops))
		for _, s := range shops {
			list = append(list, map[string]interface{}{
				"shop_id":      s.ShopID,
				"shop_name":    s.ShopName,
				"brand_label":  s.BrandLabel,
				"status_token": s.StatusToken,
			})
		}
		dgsOK(w, map[string]interface{}{
			"shop_count": len(list),
			"shops":      list,
		}, nil)
	})
}

// DgsTiktokShopsHandler — GET /dgs/mp/tiktok/shops
func DgsTiktokShopsHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsTiktokCtx(r)
		defer cancel()
		shops, err := tiktok.ListShops(ctx, database.Instance)
		if err != nil {
			dgsSQLErr(w, "tiktok shops", err)
			return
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
		dgsOK(w, map[string]interface{}{"shops": list, "count": len(list)}, nil)
	})
}

// DgsTiktokOrdersHandler — GET /dgs/mp/tiktok/orders?shop_id=&from=&to=&status=
func DgsTiktokOrdersHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsTiktokCtx(r)
		defer cancel()
		q := r.URL.Query()
		shopID := strings.TrimSpace(q.Get("shop_id"))
		if shopID == "" {
			dgsBad(w, "shop_id wajib")
			return
		}
		fromStr := strings.TrimSpace(q.Get("from"))
		toStr := strings.TrimSpace(q.Get("to"))
		if fromStr == "" || toStr == "" {
			dgsBad(w, "from dan to wajib (YYYY-MM-DD)")
			return
		}
		timeFrom, err := dgsTiktokDateUnix(fromStr, false)
		if err != nil {
			dgsBad(w, err.Error())
			return
		}
		timeTo, err := dgsTiktokDateUnix(toStr, true)
		if err != nil {
			dgsBad(w, err.Error())
			return
		}
		if timeTo < timeFrom {
			dgsBad(w, "to harus >= from")
			return
		}
		// TTS typically allows ~30 days window; clamp to 30 days from to.
		if timeTo-timeFrom > 30*24*3600 {
			timeFrom = timeTo - 30*24*3600
		}
		status := strings.TrimSpace(q.Get("status"))
		orders := make([]interface{}, 0)
		pageToken := ""
		for page := 0; page < 20; page++ {
			raw, err := tiktok.SearchOrders(ctx, database.Instance, shopID, timeFrom, timeTo, status, pageToken, 50)
			if err != nil {
				dgsFail(w, "5022500", err.Error())
				return
			}
			data, _ := raw["data"].(map[string]interface{})
			if data == nil {
				break
			}
			list, _ := data["orders"].([]interface{})
			orders = append(orders, list...)
			next, _ := data["next_page_token"].(string)
			if strings.TrimSpace(next) == "" {
				break
			}
			pageToken = next
		}
		dgsOK(w, map[string]interface{}{
			"count":   len(orders),
			"orders":  orders,
			"from":    fromStr,
			"to":      toStr,
			"status":  status,
			"shop_id": shopID,
		}, nil)
	})
}

// DgsTiktokOrderDetailHandler — GET /dgs/mp/tiktok/orders/detail?shop_id=&order_id=
func DgsTiktokOrderDetailHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsTiktokCtx(r)
		defer cancel()
		q := r.URL.Query()
		shopID := strings.TrimSpace(q.Get("shop_id"))
		orderID := strings.TrimSpace(q.Get("order_id"))
		if shopID == "" {
			dgsBad(w, "shop_id wajib")
			return
		}
		if orderID == "" {
			dgsBad(w, "order_id wajib")
			return
		}
		raw, err := tiktok.GetOrdersByIDs(ctx, database.Instance, shopID, []string{orderID})
		if err != nil {
			dgsFail(w, "5022500", err.Error())
			return
		}
		data, _ := raw["data"].(map[string]interface{})
		var order interface{}
		if data != nil {
			if list, ok := data["orders"].([]interface{}); ok && len(list) > 0 {
				order = list[0]
			}
		}
		if order == nil {
			dgsFail(w, "4042500", "order tidak ditemukan")
			return
		}
		skuPrices := map[string]map[string]interface{}{}
		if ordMap, ok := order.(map[string]interface{}); ok {
			seenPID := map[string]bool{}
			if items, ok := ordMap["line_items"].([]interface{}); ok {
				for _, rawIt := range items {
					it, ok := rawIt.(map[string]interface{})
					if !ok {
						continue
					}
					pid := strings.TrimSpace(fmt.Sprint(it["product_id"]))
					if pid == "" || pid == "<nil>" || seenPID[pid] {
						continue
					}
					seenPID[pid] = true
					pRaw, err := tiktok.GetProduct(ctx, database.Instance, shopID, pid)
					if err != nil {
						continue
					}
					pData, _ := pRaw["data"].(map[string]interface{})
					if pData == nil {
						continue
					}
					skus, _ := pData["skus"].([]interface{})
					for _, rawSku := range skus {
						skuMap, ok := rawSku.(map[string]interface{})
						if !ok {
							continue
						}
						priceMap, _ := skuMap["price"].(map[string]interface{})
						if priceMap == nil {
							continue
						}
						entry := map[string]interface{}{
							"sale_price":          priceMap["sale_price"],
							"tax_exclusive_price": priceMap["tax_exclusive_price"],
							"currency":            priceMap["currency"],
						}
						if sid := strings.TrimSpace(fmt.Sprint(skuMap["id"])); sid != "" && sid != "<nil>" {
							skuPrices[sid] = entry
						}
						if ssku := strings.TrimSpace(fmt.Sprint(skuMap["seller_sku"])); ssku != "" && ssku != "<nil>" {
							skuPrices[ssku] = entry
						}
					}
				}
			}
		}
		dgsOK(w, map[string]interface{}{
			"order":      order,
			"sku_prices": skuPrices,
			"shop_id":    shopID,
		}, nil)
	})
}

var tiktokProductImgCache sync.Map // key: shopID + ":" + productID -> []interface{}

// enrichTiktokProductImages mengisi main_images tiap produk dari GetProduct (best-effort, concurrent, cached).
func enrichTiktokProductImages(ctx context.Context, shopID string, products []interface{}) {
	type job struct {
		pm  map[string]interface{}
		pid string
		key string
	}
	var jobs []job
	for _, raw := range products {
		pm, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		if imgs, ok := pm["main_images"].([]interface{}); ok && len(imgs) > 0 {
			continue
		}
		pid := strings.TrimSpace(fmt.Sprint(pm["id"]))
		if pid == "" || pid == "<nil>" {
			continue
		}
		key := shopID + ":" + pid
		if cached, ok := tiktokProductImgCache.Load(key); ok {
			pm["main_images"] = cached
			continue
		}
		jobs = append(jobs, job{pm: pm, pid: pid, key: key})
	}
	if len(jobs) == 0 {
		return
	}
	const maxWorkers = 8
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(jb job) {
			defer wg.Done()
			defer func() { <-sem }()
			res, err := tiktok.GetProduct(ctx, database.Instance, shopID, jb.pid)
			if err != nil {
				return
			}
			data, _ := res["data"].(map[string]interface{})
			if data == nil {
				return
			}
			if imgs, ok := data["main_images"].([]interface{}); ok && len(imgs) > 0 {
				tiktokProductImgCache.Store(jb.key, imgs)
				jb.pm["main_images"] = imgs
			}
		}(j)
	}
	wg.Wait()
}

// DgsTiktokItemsHandler — GET /dgs/mp/tiktok/items?shop_id=&page_token=&status=
func DgsTiktokItemsHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsTiktokCtx(r)
		defer cancel()
		q := r.URL.Query()
		shopID := strings.TrimSpace(q.Get("shop_id"))
		if shopID == "" {
			dgsBad(w, "shop_id wajib")
			return
		}
		pageSize, _ := strconv.Atoi(strings.TrimSpace(q.Get("page_size")))
		status := strings.TrimSpace(q.Get("status"))
		raw, err := tiktok.SearchProducts(ctx, database.Instance, shopID, strings.TrimSpace(q.Get("page_token")), pageSize, status)
		if err != nil {
			dgsFail(w, "5022500", err.Error())
			return
		}
		data, _ := raw["data"].(map[string]interface{})
		products := []interface{}{}
		next := ""
		if data != nil {
			if list, ok := data["products"].([]interface{}); ok {
				products = list
			}
			next, _ = data["next_page_token"].(string)
		}
		enrichTiktokProductImages(ctx, shopID, products)
		dgsOK(w, map[string]interface{}{
			"products":        products,
			"count":           len(products),
			"next_page_token": next,
			"shop_id":         shopID,
			"status":          status,
		}, nil)
	})
}

// splitCSVIDs memecah "a, b,c" menjadi slice ID yang sudah di-trim dan tanpa kosong.
func splitCSVIDs(raw string) []string {
	out := []string{}
	for _, part := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// DgsTiktokReturnsHandler — GET /dgs/mp/tiktok/returns?shop_id=&from=&to=&order_id=&return_id=
// Jika order_id atau return_id diisi, periode diabaikan (lookup langsung).
func DgsTiktokReturnsHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsTiktokCtx(r)
		defer cancel()
		q := r.URL.Query()
		shopID := strings.TrimSpace(q.Get("shop_id"))
		if shopID == "" {
			dgsBad(w, "shop_id wajib")
			return
		}
		orderIDs := splitCSVIDs(q.Get("order_id"))
		returnIDs := splitCSVIDs(q.Get("return_id"))
		lookup := len(orderIDs) > 0 || len(returnIDs) > 0

		fromStr := strings.TrimSpace(q.Get("from"))
		toStr := strings.TrimSpace(q.Get("to"))
		var timeFrom, timeTo int64
		if !lookup {
			if fromStr == "" || toStr == "" {
				to := time.Now()
				from := to.AddDate(0, 0, -14)
				fromStr = from.Format("2006-01-02")
				toStr = to.Format("2006-01-02")
			}
			var err error
			timeFrom, err = dgsTiktokDateUnix(fromStr, false)
			if err != nil {
				dgsBad(w, err.Error())
				return
			}
			timeTo, err = dgsTiktokDateUnix(toStr, true)
			if err != nil {
				dgsBad(w, err.Error())
				return
			}
		}

		returns := make([]interface{}, 0)
		var totalCount interface{}
		pageToken := ""
		for page := 0; page < 10; page++ {
			raw, err := tiktok.SearchReturns(ctx, database.Instance, shopID, timeFrom, timeTo, orderIDs, returnIDs, pageToken, 50)
			if err != nil {
				dgsFail(w, "5022500", err.Error())
				return
			}
			data, _ := raw["data"].(map[string]interface{})
			if data == nil {
				break
			}
			if totalCount == nil {
				totalCount = data["total_count"]
			}
			list, _ := data["return_orders"].([]interface{})
			if list == nil {
				list, _ = data["returns"].([]interface{})
			}
			returns = append(returns, list...)
			next, _ := data["next_page_token"].(string)
			if strings.TrimSpace(next) == "" {
				break
			}
			pageToken = next
		}
		if totalCount == nil {
			totalCount = len(returns)
		}
		dgsOK(w, map[string]interface{}{
			"count":       len(returns),
			"total_count": totalCount,
			"returns":     returns,
			"from":        fromStr,
			"to":          toStr,
			"shop_id":     shopID,
			"order_id":    strings.Join(orderIDs, ","),
			"return_id":   strings.Join(returnIDs, ","),
		}, nil)
	})
}

// DgsTiktokSettlementHandler — GET /dgs/mp/tiktok/settlement?shop_id=&order_id=
func DgsTiktokSettlementHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsTiktokCtx(r)
		defer cancel()
		q := r.URL.Query()
		shopID := strings.TrimSpace(q.Get("shop_id"))
		orderID := strings.TrimSpace(q.Get("order_id"))
		if shopID == "" {
			dgsBad(w, "shop_id wajib")
			return
		}
		if orderID == "" {
			dgsBad(w, "order_id wajib")
			return
		}
		raw, err := tiktok.OrderSettlements(ctx, database.Instance, shopID, orderID)
		if err != nil {
			dgsFail(w, "5022500", err.Error())
			return
		}
		dgsOK(w, raw["data"], nil)
	})
}
