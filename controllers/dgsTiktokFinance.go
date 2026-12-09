package controllers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"GOamsAPI/database"
	"GOamsAPI/tiktok"

	"github.com/xuri/excelize/v2"
)

const dgsTiktokFinanceTO = 5 * time.Minute

func dgsTiktokFinanceCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), dgsTiktokFinanceTO)
}

func dgsFinanceParseRange(fromStr, toStr string) (fromUnix, toExclusive int64, err error) {
	fromStr = strings.TrimSpace(fromStr)
	toStr = strings.TrimSpace(toStr)
	if fromStr == "" || toStr == "" {
		return 0, 0, fmt.Errorf("from dan to wajib (YYYY-MM-DD)")
	}
	fromUnix, err = dgsTiktokDateUnix(fromStr, false)
	if err != nil {
		return 0, 0, fmt.Errorf("from tidak valid")
	}
	// exclusive upper bound = start of day after `to`
	toDay, err := dgsTiktokDateUnix(toStr, false)
	if err != nil {
		return 0, 0, fmt.Errorf("to tidak valid")
	}
	toExclusive = toDay + 24*3600
	if toExclusive <= fromUnix {
		return 0, 0, fmt.Errorf("to harus >= from")
	}
	if toExclusive-fromUnix > 32*24*3600 {
		return 0, 0, fmt.Errorf("rentang maksimal 31 hari per tarik")
	}
	return fromUnix, toExclusive, nil
}

// DgsTiktokFinanceSyncHandler — POST /dgs/mp/tiktok/finance/sync
func DgsTiktokFinanceSyncHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsTiktokFinanceCtx(r)
		defer cancel()

		shopID := strings.TrimSpace(r.URL.Query().Get("shop_id"))
		fromStr := strings.TrimSpace(r.URL.Query().Get("from"))
		toStr := strings.TrimSpace(r.URL.Query().Get("to"))
		if r.Body != nil {
			raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			if len(raw) > 0 {
				var body struct {
					ShopID string `json:"shop_id"`
					From   string `json:"from"`
					To     string `json:"to"`
				}
				if json.Unmarshal(raw, &body) == nil {
					if shopID == "" {
						shopID = strings.TrimSpace(body.ShopID)
					}
					if fromStr == "" {
						fromStr = strings.TrimSpace(body.From)
					}
					if toStr == "" {
						toStr = strings.TrimSpace(body.To)
					}
				}
			}
		}
		if shopID == "" {
			dgsBad(w, "shop_id wajib")
			return
		}
		fromUnix, toUnix, err := dgsFinanceParseRange(fromStr, toStr)
		if err != nil {
			dgsBad(w, err.Error())
			return
		}
		res, err := tiktok.SyncFinanceStatements(ctx, database.Instance, shopID, fromUnix, toUnix)
		if err != nil {
			dgsFail(w, "5022500", err.Error())
			return
		}
		dgsOK(w, res, nil)
	})
}

// DgsTiktokFinanceTransactionsHandler — GET /dgs/mp/tiktok/finance/transactions
func DgsTiktokFinanceTransactionsHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsTiktokFinanceCtx(r)
		defer cancel()
		q := r.URL.Query()
		shopID := strings.TrimSpace(q.Get("shop_id"))
		if shopID == "" {
			dgsBad(w, "shop_id wajib")
			return
		}
		fromStr := strings.TrimSpace(q.Get("from"))
		toStr := strings.TrimSpace(q.Get("to"))
		var fromUnix, toUnix int64
		if fromStr != "" && toStr != "" {
			var err error
			fromUnix, toUnix, err = dgsFinanceParseRange(fromStr, toStr)
			if err != nil {
				dgsBad(w, err.Error())
				return
			}
		}
		page, _ := strconv.Atoi(q.Get("page"))
		size, _ := strconv.Atoi(q.Get("page_size"))
		if page < 1 {
			page = 1
		}
		if size < 1 {
			size = 20
		}
		rows, total, sumSettle, sumRev, sumFee, err := tiktok.QueryFinanceTransactions(
			ctx, database.Instance, shopID,
			q.Get("q"), q.Get("type"),
			fromUnix, toUnix, page, size,
			q.Get("sort"), q.Get("dir"),
		)
		if err != nil {
			dgsSQLErr(w, "tiktok finance list", err)
			return
		}
		list := make([]map[string]interface{}, 0, len(rows))
		for _, r0 := range rows {
			idRef := r0.OrderID
			if idRef == "" && r0.Flat != nil {
				idRef = r0.Flat["id_ref"]
			}
			list = append(list, map[string]interface{}{
				"shop_id":            r0.ShopID,
				"statement_id":       r0.StatementID,
				"transaction_id":     r0.TransactionID,
				"order_id":           r0.OrderID,
				"id_ref":             idRef,
				"transaction_type":   r0.TransactionType,
				"currency":           r0.Currency,
				"order_create_unix":  r0.OrderCreateUnix,
				"settlement_unix":    r0.SettlementUnix,
				"settlement_amount":  r0.SettlementAmt,
				"revenue_amount":     r0.RevenueAmt,
				"fee_tax_amount":     r0.FeeTaxAmt,
				"shipping_cost_amount": r0.ShippingAmt,
				"adjustment_amount":  r0.AdjustmentAmt,
				"product_detail":     r0.ProductDetail,
				"flat":               r0.Flat,
			})
		}
		dgsOK(w, map[string]interface{}{
			"rows":  list,
			"count": len(list),
			"summary": map[string]interface{}{
				"settlement_amount": sumSettle,
				"revenue_amount":    sumRev,
				"fee_tax_amount":    sumFee,
			},
		}, map[string]interface{}{
			"total":     total,
			"page":      page,
			"page_size": size,
			"shop_id":   shopID,
			"from":      fromStr,
			"to":        toStr,
		})
	})
}

// DgsTiktokFinanceExportHandler — GET /dgs/mp/tiktok/finance/export
func DgsTiktokFinanceExportHandler() http.HandlerFunc {
	return requireDigitalSales(func(w http.ResponseWriter, r *http.Request, _ string) {
		ctx, cancel := dgsTiktokFinanceCtx(r)
		defer cancel()
		q := r.URL.Query()
		shopID := strings.TrimSpace(q.Get("shop_id"))
		if shopID == "" {
			dgsBad(w, "shop_id wajib")
			return
		}
		fromStr := strings.TrimSpace(q.Get("from"))
		toStr := strings.TrimSpace(q.Get("to"))
		var fromUnix, toUnix int64
		if fromStr != "" && toStr != "" {
			var err error
			fromUnix, toUnix, err = dgsFinanceParseRange(fromStr, toStr)
			if err != nil {
				dgsBad(w, err.Error())
				return
			}
		}
		rows, err := tiktok.QueryFinanceTransactionsAll(ctx, database.Instance, shopID, q.Get("q"), q.Get("type"), fromUnix, toUnix)
		if err != nil {
			dgsSQLErr(w, "tiktok finance export", err)
			return
		}

		fname := fmt.Sprintf("tiktok-transaksi-%s-%s-%s.xlsx", shopID, fromStr, toStr)
		if fromStr == "" {
			fname = fmt.Sprintf("tiktok-transaksi-%s.xlsx", shopID)
		}

		f := excelize.NewFile()
		defer func() { _ = f.Close() }()
		sheet := "Transaksi"
		_ = f.SetSheetName("Sheet1", sheet)
		headers := make([]interface{}, len(tiktok.FinanceExportColumns))
		for i, c := range tiktok.FinanceExportColumns {
			headers[i] = c.Header
		}
		_ = f.SetSheetRow(sheet, "A1", &headers)
		styleHeader, _ := f.NewStyle(&excelize.Style{
			Font:      &excelize.Font{Bold: true},
			Alignment: &excelize.Alignment{WrapText: true, Vertical: "center"},
		})
		_ = f.SetRowStyle(sheet, 1, 1, styleHeader)
		_ = f.SetRowHeight(sheet, 1, 22)

		for ri, row := range rows {
			rec := make([]interface{}, len(tiktok.FinanceExportColumns))
			for i, c := range tiktok.FinanceExportColumns {
				v := ""
				if row.Flat != nil {
					v = row.Flat[c.Key]
				}
				switch c.Key {
				case "id_ref":
					if v == "" {
						v = row.OrderID
					}
				case "transaction_type":
					if v == "" {
						v = row.TransactionType
					}
				case "currency":
					if v == "" {
						v = row.Currency
					}
				case "settlement_amount":
					if v == "" {
						v = strconv.FormatFloat(row.SettlementAmt, 'f', -1, 64)
					}
				case "revenue_amount":
					if v == "" {
						v = strconv.FormatFloat(row.RevenueAmt, 'f', -1, 64)
					}
				case "fee_tax_amount":
					if v == "" {
						v = strconv.FormatFloat(row.FeeTaxAmt, 'f', -1, 64)
					}
				case "shipping_cost_amount":
					if v == "" {
						v = strconv.FormatFloat(row.ShippingAmt, 'f', -1, 64)
					}
				case "total_biaya":
					if v == "" {
						v = strconv.FormatFloat(row.FeeTaxAmt+row.ShippingAmt, 'f', -1, 64)
					}
				case "product_detail":
					if v == "" {
						v = row.ProductDetail
					}
				}
				// Keep order IDs as text so Excel doesn't mangled them
				if c.Key == "id_ref" || c.Key == "related_order_id" {
					rec[i] = v
					continue
				}
				if f64, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && strings.TrimSpace(v) != "" {
					rec[i] = f64
				} else {
					rec[i] = v
				}
			}
			cell, _ := excelize.CoordinatesToCellName(1, ri+2)
			_ = f.SetSheetRow(sheet, cell, &rec)
		}
		_ = f.SetColWidth(sheet, "A", "A", 22)
		_ = f.SetColWidth(sheet, "B", "B", 16)
		_ = f.SetColWidth(sheet, "C", "E", 18)

		buf, err := f.WriteToBuffer()
		if err != nil {
			dgsFail(w, "5000005", "gagal membuat excel: "+err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", `attachment; filename="`+fname+`"`)
		w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
		_, _ = w.Write(buf.Bytes())
	})
}
