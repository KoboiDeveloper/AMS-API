package tiktok

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ExportColumn — header Bahasa Indonesia (Seller Center) + key di flat_json.
type ExportColumn struct {
	Header string
	Key    string
}

// FinanceExportColumns urutan kolom unduh sesuai kebutuhan admin.
var FinanceExportColumns = []ExportColumn{
	{Header: "ID Pesanan/Penyesuaian", Key: "id_ref"},
	{Header: "Jenis transaksi", Key: "transaction_type"},
	{Header: "Waktu pemesanan", Key: "order_create_time"},
	{Header: "Waktu pembayaran pesanan", Key: "order_pay_time"},
	{Header: "Mata uang", Key: "currency"},
	{Header: "Jumlah penyelesaian pembayaran", Key: "settlement_amount"},
	{Header: "Total Pendapatan", Key: "revenue_amount"},
	{Header: "Subtotal setelah diskon penjual", Key: "subtotal_after_seller_discount"},
	{Header: "Subtotal sebelum diskon", Key: "subtotal_before_discount_amount"},
	{Header: "Diskon penjual", Key: "seller_discount_amount"},
	{Header: "Biaya produk sesuai jarak dari Program Horison+", Key: "distant_item_fee_amount"},
	{Header: "Total pengembalian dana setelah diskon", Key: "refund_subtotal_after_discount"},
	{Header: "Total pengembalian dana sebelum diskon", Key: "refund_subtotal_before_discount_amount"},
	{Header: "Pengembalian dana diskon penjual", Key: "seller_discount_refund_amount"},
	{Header: "Total Biaya", Key: "total_biaya"},
	{Header: "Biaya komisi platform", Key: "platform_commission_amount"},
	{Header: "Biaya layanan pre-order", Key: "pre_order_service_fee_amount"},
	{Header: "Biaya layanan Mall", Key: "mall_service_fee_amount"},
	{Header: "Biaya Pembayaran", Key: "transaction_fee_amount"},
	{Header: "Credit card installment - Handling fee", Key: "credit_card_handling_fee_amount"},
	{Header: "Ongkir", Key: "shipping_cost_amount"},
	{Header: "Ongkir yang ditalangi penyedia jasa logistik", Key: "actual_shipping_fee_amount"},
	{Header: "Ongkir penggantian (ditanggung pembeli)", Key: "replacement_shipping_fee_amount"},
	{Header: "Ongkir penukaran (ditanggung pembeli)", Key: "exchange_shipping_fee_amount"},
	{Header: "Ongkir yang ditanggung platform", Key: "platform_shipping_fee_discount_amount"},
	{Header: "Ongkir yang ditanggung pembeli", Key: "customer_shipping_fee"},
	{Header: "Pengembalian ongkir yang dibayar pembeli", Key: "refunded_customer_shipping_fee_amount"},
	{Header: "Ongkir pengembalian barang (yang ditanggung pembeli)", Key: "return_shipping_fee_amount"},
	{Header: "Subsidi ongkir", Key: "shipping_fee_subsidy_amount"},
	{Header: "Biaya pengiriman sesuai jarak dari Program Horison+", Key: "distant_shipping_fee_amount"},
	{Header: "Biaya layanan logistik", Key: "logistics_service_fee"},
	{Header: "Penggantian biaya asuransi", Key: "shipping_fee_guarantee_reimbursement"},
	{Header: "Komisi Afiliasi", Key: "affiliate_commission_amount"},
	{Header: "Komisi mitra afiliasi", Key: "affiliate_partner_commission_amount"},
	{Header: "Komisi Iklan Toko afiliasi", Key: "affiliate_ads_commission_amount"},
	{Header: "Deposit komisi afiliasi", Key: "affiliate_commission_deposit"},
	{Header: "Pengembalian dana komisi afiliasi", Key: "affiliate_commission_release"},
	{Header: "Komisi Mitra TikTok Shop", Key: "tsp_commission_amount"},
	{Header: "Komisi iklan toko Mitra Afiliasi", Key: "tap_shop_ads_commission"},
	{Header: "Biaya layanan Program Bebas Ongkir", Key: "sfp_service_fee_amount"},
	{Header: "Komisi dinamis", Key: "dynamic_commission_amount"},
	{Header: "Biaya layanan Program Growth Xtra", Key: "bonus_cashback_service_fee_amount"},
	{Header: "Biaya layanan Khusus LIVE", Key: "live_specials_fee_amount"},
	{Header: "Biaya layanan Growth Xtra Program Super", Key: "voucher_xtra_service_fee_amount"},
	{Header: "Biaya pemrosesan pesanan", Key: "vn_fix_infrastructure_fee"},
	{Header: "Biaya layanan Program EAMS", Key: "external_affiliate_marketing_fee_amount"},
	{Header: "Biaya layanan Brands Crazy Deal/Flash Sale", Key: "flash_sales_service_fee_amount"},
	{Header: "Biaya Dilayani Tokopedia", Key: "dt_service_fee_amount"},
	{Header: "Biaya penanganan Dilayani Tokopedia", Key: "dt_handling_fee_amount"},
	{Header: "Biaya program PayLater", Key: "seller_paylater_handling_fee_amount"},
	{Header: "Biaya sumber daya campaign", Key: "campaign_resource_fee"},
	{Header: "Biaya layanan penginstalan", Key: "installation_service_fee"},
	{Header: "PPh Pasal 22 dipungut", Key: "article_22_income_tax_withheld"},
	{Header: "Biaya layanan khusus platform", Key: "platform_special_service_fee_amount"},
	{Header: "Biaya iklan GMV Max", Key: "gmv_max_ad_fee_amount"},
	{Header: "Voucher GMV Max", Key: "gmv_max_coupon_fee"},
	{Header: "Pajak penjualan atas voucher GMV Max", Key: "cps_shop_ads_commission_tax_amount"},
	{Header: "Program layanan terkelola (Pajak penjualan)", Key: "platform_semi_managed_commission_fee_tax"},
	{Header: "Program layanan terkelola (Biaya per pesanan)", Key: "platform_semi_managed_commission_fee"},
	{Header: "Ongkir pesanan gagal kirim", Key: "failed_delivery_shipping_fee"},
	{Header: "Ongkir pengembalian barang karena kesalahan pembeli", Key: "buyer_fault_return_shipping_fee"},
	{Header: "Biaya asuransi", Key: "insurance_fee"},
	{Header: "Biaya pemasaran Autopilot Bisnis AI", Key: "auto_post_shoppable_video_commission_fee"},
	{Header: "Jumlah penyesuaian", Key: "adjustment_amount"},
	{Header: "ID pesanan terkait", Key: "related_order_id"},
	{Header: "Pembayaran oleh pembeli", Key: "customer_payment_amount"},
	{Header: "Pengembalian dana pembeli", Key: "customer_refund_amount"},
	{Header: "Diskon voucher yang ditanggung penjual", Key: "seller_cofunded_discount_amount"},
	{Header: "Pengembalian dana diskon voucher yang ditanggung penjual", Key: "seller_cofunded_discount_refund_amount"},
	{Header: "Diskon platform", Key: "platform_discount_amount"},
	{Header: "Pengembalian dana diskon platform", Key: "platform_discount_refund_amount"},
	{Header: "Diskon voucher yang ditanggung platform", Key: "platform_cofunded_discount_amount"},
	{Header: "Pengembalian dana diskon voucher yang ditanggung platform", Key: "platform_cofunded_discount_refund_amount"},
	{Header: "Diskon ongkir dari penjual", Key: "seller_shipping_fee_discount_amount"},
	{Header: "Perkiraan berat paket", Key: "estimated_package_weight"},
	{Header: "Berat paket yang bisa dikenai biaya", Key: "billable_package_weight"},
	{Header: "Detail produk terjual", Key: "product_detail"},
	{Header: "Sumber pesanan", Key: "order_source"},
}

// EnsureFinanceSchema creates finance tables if missing.
func EnsureFinanceSchema(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
IF OBJECT_ID(N'dbo.tiktok_finance_statement', N'U') IS NULL
BEGIN
  CREATE TABLE dbo.tiktok_finance_statement (
    shop_id varchar(64) NOT NULL,
    statement_id varchar(64) NOT NULL,
    statement_time datetime2 NULL,
    statement_time_unix bigint NULL,
    payment_status nvarchar(40) NULL,
    currency varchar(8) NULL,
    payable_amount decimal(18, 4) NULL,
    settlement_amount decimal(18, 4) NULL,
    revenue_amount decimal(18, 4) NULL,
    fee_tax_amount decimal(18, 4) NULL,
    shipping_cost_amount decimal(18, 4) NULL,
    adjustment_amount decimal(18, 4) NULL,
    reserve_amount decimal(18, 4) NULL,
    transaction_count int NULL,
    synced_at datetime2 NOT NULL CONSTRAINT DF_tiktok_fin_stmt_sync DEFAULT (SYSUTCDATETIME()),
    CONSTRAINT PK_tiktok_finance_statement PRIMARY KEY (shop_id, statement_id)
  );
END
IF OBJECT_ID(N'dbo.tiktok_finance_transaction', N'U') IS NULL
BEGIN
  CREATE TABLE dbo.tiktok_finance_transaction (
    shop_id varchar(64) NOT NULL,
    statement_id varchar(64) NOT NULL,
    transaction_id varchar(64) NOT NULL,
    order_id varchar(64) NULL,
    adjustment_id varchar(64) NULL,
    related_order_id varchar(64) NULL,
    transaction_type nvarchar(80) NULL,
    currency varchar(8) NULL,
    order_create_time datetime2 NULL,
    order_create_unix bigint NULL,
    settlement_time datetime2 NULL,
    settlement_unix bigint NULL,
    settlement_amount decimal(18, 4) NULL,
    revenue_amount decimal(18, 4) NULL,
    fee_tax_amount decimal(18, 4) NULL,
    shipping_cost_amount decimal(18, 4) NULL,
    adjustment_amount decimal(18, 4) NULL,
    product_detail nvarchar(1000) NULL,
    order_source nvarchar(200) NULL,
    flat_json nvarchar(max) NULL,
    raw_json nvarchar(max) NULL,
    synced_at datetime2 NOT NULL CONSTRAINT DF_tiktok_fin_txn_sync DEFAULT (SYSUTCDATETIME()),
    CONSTRAINT PK_tiktok_finance_transaction PRIMARY KEY (shop_id, statement_id, transaction_id)
  );
  CREATE INDEX IX_tiktok_fin_txn_shop_settle ON dbo.tiktok_finance_transaction (shop_id, settlement_unix);
  CREATE INDEX IX_tiktok_fin_txn_shop_order ON dbo.tiktok_finance_transaction (shop_id, order_id);
  CREATE INDEX IX_tiktok_fin_txn_type ON dbo.tiktok_finance_transaction (shop_id, transaction_type);
END`)
	return err
}

// ListStatements GET /finance/202309/statements
func ListStatements(ctx context.Context, db *sql.DB, shopID string, fromUnix, toUnix int64, pageToken string, pageSize int) (map[string]interface{}, error) {
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 50
	}
	q := map[string]string{
		"page_size":  strconv.Itoa(pageSize),
		"sort_field": "statement_time",
		"sort_order": "ASC",
	}
	if fromUnix > 0 {
		q["statement_time_ge"] = strconv.FormatInt(fromUnix, 10)
	}
	if toUnix > 0 {
		q["statement_time_lt"] = strconv.FormatInt(toUnix, 10)
	}
	if pageToken != "" {
		q["page_token"] = pageToken
	}
	return CallJSON(ctx, db, shopID, http.MethodGet, "/finance/202309/statements", q, nil)
}

// StatementTransactions GET /finance/202501/statements/{id}/statement_transactions
func StatementTransactions(ctx context.Context, db *sql.DB, shopID, statementID, pageToken string, pageSize int) (map[string]interface{}, error) {
	statementID = strings.TrimSpace(statementID)
	if statementID == "" {
		return nil, fmt.Errorf("statement_id wajib")
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 100
	}
	q := map[string]string{
		"page_size":  strconv.Itoa(pageSize),
		"sort_field": "order_create_time",
		"sort_order": "DESC",
	}
	if pageToken != "" {
		q["page_token"] = pageToken
	}
	path := "/finance/202501/statements/" + url.PathEscape(statementID) + "/statement_transactions"
	return CallJSON(ctx, db, shopID, http.MethodGet, path, q, nil)
}

func asMap(v interface{}) map[string]interface{} {
	if v == nil {
		return nil
	}
	if m, ok := v.(map[string]interface{}); ok {
		return m
	}
	return nil
}

func asSlice(v interface{}) []interface{} {
	if v == nil {
		return nil
	}
	if s, ok := v.([]interface{}); ok {
		return s
	}
	return nil
}

func strAny(v interface{}) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

func nestGet(m map[string]interface{}, path ...string) string {
	cur := m
	for i, p := range path {
		if cur == nil {
			return ""
		}
		if i == len(path)-1 {
			return strAny(cur[p])
		}
		cur = asMap(cur[p])
	}
	return ""
}

func parseAmt(s string) sql.NullFloat64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return sql.NullFloat64{}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: f, Valid: true}
}

func unixToTime(u int64) sql.NullTime {
	if u <= 0 {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: time.Unix(u, 0).UTC(), Valid: true}
}

func parseUnixAny(v interface{}) int64 {
	s := strAny(v)
	if s == "" {
		return 0
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		f, err2 := strconv.ParseFloat(s, 64)
		if err2 != nil {
			return 0
		}
		return int64(f)
	}
	return n
}

func fmtUnixLocal(u int64) string {
	if u <= 0 {
		return ""
	}
	return time.Unix(u, 0).In(time.FixedZone("WIB", 7*3600)).Format("02/01/2006 15:04:05")
}

// FlattenFinanceTransaction maps API transaction → flat_json + typed fields.
// statementCurrency is used when txn.currency is empty (common on statement API).
func FlattenFinanceTransaction(tx map[string]interface{}, statementTimeUnix int64, statementCurrency string) (flat map[string]string, meta FinanceTxnMeta) {
	flat = map[string]string{}
	put := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			flat[k] = v
		}
	}

	orderID := strAny(tx["order_id"])
	adjID := strAny(tx["adjustment_id"])
	txnID := strAny(tx["id"])
	txnType := strAny(tx["type"])
	idRef := orderID
	if idRef == "" {
		idRef = adjID
	}
	if idRef == "" {
		idRef = txnID
	}
	related := strAny(tx["adjustment_order_id"])
	if related == "" {
		related = nestGet(tx, "associated_order_id")
	}

	orderCreate := parseUnixAny(tx["order_create_time"])
	settleUnix := statementTimeUnix

	currency := strAny(tx["currency"])
	if currency == "" {
		currency = strings.TrimSpace(statementCurrency)
	}
	if currency == "" {
		currency = "IDR"
	}

	put("id_ref", idRef)
	put("transaction_type", txnType)
	put("order_create_time", fmtUnixLocal(orderCreate))
	put("order_pay_time", "") // tidak ada di statement transaction API
	put("currency", currency)
	put("settlement_amount", strAny(tx["settlement_amount"]))
	put("revenue_amount", strAny(tx["revenue_amount"]))
	put("fee_tax_amount", strAny(tx["fee_tax_amount"]))
	put("shipping_cost_amount", strAny(tx["shipping_cost_amount"]))
	put("adjustment_amount", strAny(tx["adjustment_amount"]))
	put("related_order_id", related)

	// Total Biaya (Seller Center) = fee_tax + shipping; jangan double-count komponen V:AE.
	feeTax := parseAmt(strAny(tx["fee_tax_amount"]))
	shipTot := parseAmt(strAny(tx["shipping_cost_amount"]))
	totalBiaya := 0.0
	hasBiaya := false
	if feeTax.Valid {
		totalBiaya += feeTax.Float64
		hasBiaya = true
	}
	if shipTot.Valid {
		totalBiaya += shipTot.Float64
		hasBiaya = true
	}
	if hasBiaya {
		put("total_biaya", strconv.FormatFloat(totalBiaya, 'f', -1, 64))
	}

	rev := asMap(tx["revenue_breakdown"])
	put("subtotal_before_discount_amount", nestGet(tx, "revenue_breakdown", "subtotal_before_discount_amount"))
	put("seller_discount_amount", nestGet(tx, "revenue_breakdown", "seller_discount_amount"))
	put("seller_discount_refund_amount", nestGet(tx, "revenue_breakdown", "seller_discount_refund_amount"))
	put("refund_subtotal_before_discount_amount", nestGet(tx, "revenue_breakdown", "refund_subtotal_before_discount_amount"))
	put("distant_item_fee_amount", nestGet(tx, "revenue_breakdown", "distant_item_fee_amount"))
	// Seller Center: after = before + discount (API already uses settlement sign; often negative for potongan).
	if rev != nil {
		before := parseAmt(strAny(rev["subtotal_before_discount_amount"]))
		disc := parseAmt(strAny(rev["seller_discount_amount"]))
		if before.Valid {
			after := before.Float64
			if disc.Valid {
				after += disc.Float64
			}
			put("subtotal_after_seller_discount", strconv.FormatFloat(after, 'f', -1, 64))
		}
		refBefore := parseAmt(strAny(rev["refund_subtotal_before_discount_amount"]))
		refDisc := parseAmt(strAny(rev["seller_discount_refund_amount"]))
		if refBefore.Valid {
			after := refBefore.Float64
			if refDisc.Valid {
				after += refDisc.Float64
			}
			put("refund_subtotal_after_discount", strconv.FormatFloat(after, 'f', -1, 64))
		}
	}

	ship := asMap(tx["shipping_cost_breakdown"])
	// actual_shipping_fee → kolom "Ongkir ditalangi logistik"; jangan pakai fbm untuk kolom itu.
	// Jangan export shipping_fee_discount_amount terpisah (sudah tercermin di platform_shipping_fee_discount).
	// Ongkir pengembalian barang (AB) → return_shipping_fee_amount (bukan return_shipping_fee_paid_buyer).
	shipKeys := []string{
		"actual_shipping_fee_amount", "replacement_shipping_fee_amount", "exchange_shipping_fee_amount",
		"customer_paid_shipping_fee_amount", "return_shipping_fee_amount", "return_shipping_fee_paid_buyer_amount",
		"distant_shipping_fee_amount", "logistics_service_fee", "shipping_fee_guarantee_reimbursement",
		"shipping_insurance_fee_amount", "failed_delivery_subsidy_amount",
	}
	for _, k := range shipKeys {
		put(k, nestGet(tx, "shipping_cost_breakdown", k))
	}
	if ship != nil {
		sup := asMap(ship["supplementary_component"])
		if sup != nil {
			for _, k := range []string{
				"platform_shipping_fee_discount_amount", "shipping_fee_subsidy_amount",
				"seller_shipping_fee_discount_amount",
				"refunded_customer_shipping_fee_amount", "customer_shipping_fee",
				"refund_customer_shipping_fee",
			} {
				put(k, strAny(sup[k]))
			}
		}
	}
	// Z: ongkir ditanggung pembeli = original customer_shipping_fee (jangan pakai net
	// customer_paid yang jadi 0 setelah full refund). Fallback ke customer_paid bila supplementary kosong.
	if flat["customer_shipping_fee"] == "" {
		put("customer_shipping_fee", flat["customer_paid_shipping_fee_amount"])
	}
	// AA: pengembalian ongkir pembeli
	if flat["refunded_customer_shipping_fee_amount"] == "" {
		put("refunded_customer_shipping_fee_amount", flat["refund_customer_shipping_fee"])
	}

	feeKeys := []string{
		"platform_commission_amount", "pre_order_service_fee_amount", "mall_service_fee_amount",
		"transaction_fee_amount", "credit_card_handling_fee_amount", "affiliate_commission_amount",
		"affiliate_partner_commission_amount", "affiliate_ads_commission_amount",
		"affiliate_commission_deposit", "affiliate_commission_release", "tsp_commission_amount",
		"tap_shop_ads_commission", "sfp_service_fee_amount", "dynamic_commission_amount",
		"voucher_xtra_service_fee_amount", "live_specials_fee_amount", "seller_growth_fee_amount",
		"external_affiliate_marketing_fee_amount", "flash_sales_service_fee_amount",
		"dt_handling_fee_amount", "seller_paylater_handling_fee_amount", "campaign_resource_fee",
		"installation_service_fee", "platform_special_service_fee_amount", "gmv_max_ad_fee_amount",
		"gmv_max_coupon_fee", "platform_semi_managed_commission_fee", "platform_semi_managed_commission_fee_tax",
		"failed_delivery_shipping_fee", "buyer_fault_return_shipping_fee", "insurance_fee",
		"auto_post_shoppable_video_commission_fee", "cofunded_promotion_service_fee_amount",
		"bonus_cashback_service_fee_amount", "smart_promotion_fee_amount",
		"vn_fix_infrastructure_fee",
	}
	for _, k := range feeKeys {
		put(k, nestGet(tx, "fee_tax_breakdown", "fee", k))
	}
	// Dilayani Tokopedia service fee — beberapa response pakai nama berbeda
	if flat["dt_service_fee_amount"] == "" {
		put("dt_service_fee_amount", nestGet(tx, "fee_tax_breakdown", "fee", "dt_service_fee_amount"))
	}

	taxKeys := []string{"article_22_income_tax_withheld", "cps_shop_ads_commission_tax_amount", "vat_amount", "pit_amount"}
	for _, k := range taxKeys {
		put(k, nestGet(tx, "fee_tax_breakdown", "tax", k))
	}

	supRoot := asMap(tx["fee_tax_breakdown"])
	_ = supRoot
	// supplementary di root transaksi (202501)
	rootSup := asMap(tx["supplementary_component"])
	if rootSup == nil {
		ft := asMap(tx["fee_tax_breakdown"])
		if ft != nil {
			rootSup = asMap(ft["supplementary_component"])
		}
	}
	if rootSup != nil {
		for _, k := range []string{
			"customer_payment_amount", "customer_refund_amount",
			"platform_discount_amount", "platform_discount_refund_amount",
			"seller_cofunded_discount_amount", "seller_cofunded_discount_refund_amount",
			"platform_cofunded_discount_amount", "platform_cofunded_discount_refund_amount",
		} {
			put(k, strAny(rootSup[k]))
		}
	}

	// product / source bila ada di payload
	put("product_detail", strAny(tx["product_name"]))
	if flat["product_detail"] == "" {
		put("product_detail", strAny(tx["sku_name"]))
	}
	put("order_source", strAny(tx["order_source"]))
	put("estimated_package_weight", strAny(tx["estimated_package_weight"]))
	put("billable_package_weight", strAny(tx["billable_weight"]))

	if txnID == "" {
		txnID = idRef + "|" + txnType
		if txnID == "|" {
			txnID = fmt.Sprintf("gen-%d", time.Now().UnixNano())
		}
	}

	meta = FinanceTxnMeta{
		TransactionID:   txnID,
		OrderID:         orderID,
		AdjustmentID:    adjID,
		RelatedOrderID:  related,
		TransactionType: txnType,
		Currency:        currency,
		OrderCreateUnix: orderCreate,
		SettlementUnix:  settleUnix,
		SettlementAmt:   parseAmt(strAny(tx["settlement_amount"])),
		RevenueAmt:      parseAmt(strAny(tx["revenue_amount"])),
		FeeTaxAmt:       parseAmt(strAny(tx["fee_tax_amount"])),
		ShippingAmt:     parseAmt(strAny(tx["shipping_cost_amount"])),
		AdjustmentAmt:   parseAmt(strAny(tx["adjustment_amount"])),
		ProductDetail:   flat["product_detail"],
		OrderSource:     flat["order_source"],
	}
	return flat, meta
}

// FinanceTxnMeta typed fields for DB.
type FinanceTxnMeta struct {
	TransactionID   string
	OrderID         string
	AdjustmentID    string
	RelatedOrderID  string
	TransactionType string
	Currency        string
	OrderCreateUnix int64
	SettlementUnix  int64
	SettlementAmt   sql.NullFloat64
	RevenueAmt      sql.NullFloat64
	FeeTaxAmt       sql.NullFloat64
	ShippingAmt     sql.NullFloat64
	AdjustmentAmt   sql.NullFloat64
	ProductDetail   string
	OrderSource     string
}

// UpsertFinanceStatement saves/updates statement header.
func UpsertFinanceStatement(ctx context.Context, db *sql.DB, shopID string, st map[string]interface{}) error {
	id := strAny(st["id"])
	if id == "" {
		id = strAny(st["statement_id"])
	}
	if id == "" {
		return fmt.Errorf("statement id kosong")
	}
	u := parseUnixAny(st["statement_time"])
	if u == 0 {
		u = parseUnixAny(st["create_time"])
	}
	brk := asMap(st["total_settlement_breakdown"])
	revenue := nestGet(st, "total_settlement_breakdown", "total_revenue_amount")
	fee := nestGet(st, "total_settlement_breakdown", "total_fee_tax_amount")
	ship := nestGet(st, "total_settlement_breakdown", "total_shipping_cost_amount")
	adj := nestGet(st, "total_settlement_breakdown", "total_adjustment_amount")
	_ = brk
	settlement := strAny(st["total_settlement_amount"])
	payable := strAny(st["payable_amount"])
	reserve := strAny(st["total_reserve_amount"])
	status := strAny(st["payment_status"])
	if status == "" {
		status = strAny(st["status"])
	}
	tc := 0
	if v := strAny(st["total_count"]); v != "" {
		tc, _ = strconv.Atoi(v)
	}

	_, err := db.ExecContext(ctx, `
MERGE dbo.tiktok_finance_statement AS t
USING (SELECT @shop_id AS shop_id, @statement_id AS statement_id) AS s
ON t.shop_id = s.shop_id AND t.statement_id = s.statement_id
WHEN MATCHED THEN UPDATE SET
  statement_time = @statement_time, statement_time_unix = @statement_time_unix,
  payment_status = @payment_status, currency = @currency,
  payable_amount = @payable_amount, settlement_amount = @settlement_amount,
  revenue_amount = @revenue_amount, fee_tax_amount = @fee_tax_amount,
  shipping_cost_amount = @shipping_cost_amount, adjustment_amount = @adjustment_amount,
  reserve_amount = @reserve_amount, transaction_count = @transaction_count,
  synced_at = SYSUTCDATETIME()
WHEN NOT MATCHED THEN INSERT (
  shop_id, statement_id, statement_time, statement_time_unix, payment_status, currency,
  payable_amount, settlement_amount, revenue_amount, fee_tax_amount, shipping_cost_amount,
  adjustment_amount, reserve_amount, transaction_count, synced_at
) VALUES (
  @shop_id, @statement_id, @statement_time, @statement_time_unix, @payment_status, @currency,
  @payable_amount, @settlement_amount, @revenue_amount, @fee_tax_amount, @shipping_cost_amount,
  @adjustment_amount, @reserve_amount, @transaction_count, SYSUTCDATETIME()
);`,
		sql.Named("shop_id", shopID),
		sql.Named("statement_id", id),
		sql.Named("statement_time", unixToTime(u)),
		sql.Named("statement_time_unix", nullInt64(u)),
		sql.Named("payment_status", nullStr(status)),
		sql.Named("currency", nullStr(strAny(st["currency"]))),
		sql.Named("payable_amount", parseAmt(payable)),
		sql.Named("settlement_amount", parseAmt(settlement)),
		sql.Named("revenue_amount", parseAmt(revenue)),
		sql.Named("fee_tax_amount", parseAmt(fee)),
		sql.Named("shipping_cost_amount", parseAmt(ship)),
		sql.Named("adjustment_amount", parseAmt(adj)),
		sql.Named("reserve_amount", parseAmt(reserve)),
		sql.Named("transaction_count", tc),
	)
	return err
}

func nullStr(s string) sql.NullString {
	s = strings.TrimSpace(s)
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func nullInt64(v int64) sql.NullInt64 {
	if v == 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: v, Valid: true}
}

// UpsertFinanceTransaction saves one flattened transaction.
func UpsertFinanceTransaction(ctx context.Context, db *sql.DB, shopID, statementID string, flat map[string]string, meta FinanceTxnMeta, raw map[string]interface{}) error {
	flatBytes, _ := json.Marshal(flat)
	rawBytes, _ := json.Marshal(raw)
	_, err := db.ExecContext(ctx, `
MERGE dbo.tiktok_finance_transaction AS t
USING (SELECT @shop_id AS shop_id, @statement_id AS statement_id, @transaction_id AS transaction_id) AS s
ON t.shop_id = s.shop_id AND t.statement_id = s.statement_id AND t.transaction_id = s.transaction_id
WHEN MATCHED THEN UPDATE SET
  order_id=@order_id, adjustment_id=@adjustment_id, related_order_id=@related_order_id,
  transaction_type=@transaction_type, currency=@currency,
  order_create_time=@order_create_time, order_create_unix=@order_create_unix,
  settlement_time=@settlement_time, settlement_unix=@settlement_unix,
  settlement_amount=@settlement_amount, revenue_amount=@revenue_amount, fee_tax_amount=@fee_tax_amount,
  shipping_cost_amount=@shipping_cost_amount, adjustment_amount=@adjustment_amount,
  product_detail=@product_detail, order_source=@order_source, flat_json=@flat_json, raw_json=@raw_json,
  synced_at=SYSUTCDATETIME()
WHEN NOT MATCHED THEN INSERT (
  shop_id, statement_id, transaction_id, order_id, adjustment_id, related_order_id, transaction_type, currency,
  order_create_time, order_create_unix, settlement_time, settlement_unix,
  settlement_amount, revenue_amount, fee_tax_amount, shipping_cost_amount, adjustment_amount,
  product_detail, order_source, flat_json, raw_json, synced_at
) VALUES (
  @shop_id, @statement_id, @transaction_id, @order_id, @adjustment_id, @related_order_id, @transaction_type, @currency,
  @order_create_time, @order_create_unix, @settlement_time, @settlement_unix,
  @settlement_amount, @revenue_amount, @fee_tax_amount, @shipping_cost_amount, @adjustment_amount,
  @product_detail, @order_source, @flat_json, @raw_json, SYSUTCDATETIME()
);`,
		sql.Named("shop_id", shopID),
		sql.Named("statement_id", statementID),
		sql.Named("transaction_id", meta.TransactionID),
		sql.Named("order_id", nullStr(meta.OrderID)),
		sql.Named("adjustment_id", nullStr(meta.AdjustmentID)),
		sql.Named("related_order_id", nullStr(meta.RelatedOrderID)),
		sql.Named("transaction_type", nullStr(meta.TransactionType)),
		sql.Named("currency", nullStr(meta.Currency)),
		sql.Named("order_create_time", unixToTime(meta.OrderCreateUnix)),
		sql.Named("order_create_unix", nullInt64(meta.OrderCreateUnix)),
		sql.Named("settlement_time", unixToTime(meta.SettlementUnix)),
		sql.Named("settlement_unix", nullInt64(meta.SettlementUnix)),
		sql.Named("settlement_amount", meta.SettlementAmt),
		sql.Named("revenue_amount", meta.RevenueAmt),
		sql.Named("fee_tax_amount", meta.FeeTaxAmt),
		sql.Named("shipping_cost_amount", meta.ShippingAmt),
		sql.Named("adjustment_amount", meta.AdjustmentAmt),
		sql.Named("product_detail", nullStr(meta.ProductDetail)),
		sql.Named("order_source", nullStr(meta.OrderSource)),
		sql.Named("flat_json", string(flatBytes)),
		sql.Named("raw_json", string(rawBytes)),
	)
	return err
}

// SyncFinanceStatements pulls statements + transactions for a shop/date range into DB.
func SyncFinanceStatements(ctx context.Context, db *sql.DB, shopID string, fromUnix, toUnix int64) (map[string]interface{}, error) {
	if err := EnsureFinanceSchema(ctx, db); err != nil {
		return nil, err
	}
	stmtCount, txnCount := 0, 0
	pageToken := ""
	for {
		raw, err := ListStatements(ctx, db, shopID, fromUnix, toUnix, pageToken, 50)
		if err != nil {
			return nil, err
		}
		data := asMap(raw["data"])
		if data == nil {
			break
		}
		list := asSlice(data["statements"])
		for _, it := range list {
			st := asMap(it)
			if st == nil {
				continue
			}
			if err := UpsertFinanceStatement(ctx, db, shopID, st); err != nil {
				return nil, fmt.Errorf("upsert statement: %w", err)
			}
			stmtCount++
			sid := strAny(st["id"])
			if sid == "" {
				sid = strAny(st["statement_id"])
			}
			stUnix := parseUnixAny(st["statement_time"])
			if stUnix == 0 {
				stUnix = parseUnixAny(st["create_time"])
			}
			stCurrency := strAny(st["currency"])
			n, err := syncStatementTransactions(ctx, db, shopID, sid, stUnix, stCurrency)
			if err != nil {
				return nil, err
			}
			txnCount += n
		}
		next := strAny(data["next_page_token"])
		if next == "" {
			break
		}
		pageToken = next
	}
	return map[string]interface{}{
		"shop_id":           shopID,
		"statement_count":   stmtCount,
		"transaction_count": txnCount,
		"from_unix":         fromUnix,
		"to_unix":           toUnix,
	}, nil
}

func syncStatementTransactions(ctx context.Context, db *sql.DB, shopID, statementID string, statementUnix int64, statementCurrency string) (int, error) {
	count := 0
	pageToken := ""
	for {
		raw, err := StatementTransactions(ctx, db, shopID, statementID, pageToken, 100)
		if err != nil {
			return count, fmt.Errorf("statement %s transactions: %w", statementID, err)
		}
		data := asMap(raw["data"])
		if data == nil {
			break
		}
		if statementCurrency == "" {
			statementCurrency = strAny(data["currency"])
		}
		list := asSlice(data["transactions"])
		if len(list) == 0 {
			list = asSlice(data["statement_transactions"])
		}
		for _, it := range list {
			tx := asMap(it)
			if tx == nil {
				continue
			}
			flat, meta := FlattenFinanceTransaction(tx, statementUnix, statementCurrency)
			if err := UpsertFinanceTransaction(ctx, db, shopID, statementID, flat, meta, tx); err != nil {
				return count, fmt.Errorf("upsert txn: %w", err)
			}
			count++
		}
		next := strAny(data["next_page_token"])
		if next == "" {
			break
		}
		pageToken = next
	}
	return count, nil
}

// FinanceTxnRow list/export row.
type FinanceTxnRow struct {
	ShopID          string
	StatementID     string
	TransactionID   string
	OrderID         string
	TransactionType string
	Currency        string
	OrderCreateUnix int64
	SettlementUnix  int64
	SettlementAmt   float64
	RevenueAmt      float64
	FeeTaxAmt       float64
	ShippingAmt     float64
	AdjustmentAmt   float64
	ProductDetail   string
	Flat            map[string]string
}

func financeSortClause(sortField, sortOrder string) string {
	col := map[string]string{
		"id_ref":            "ISNULL(NULLIF(order_id,''), ISNULL(adjustment_id, transaction_id))",
		"order_id":          "ISNULL(NULLIF(order_id,''), ISNULL(adjustment_id, transaction_id))",
		"transaction_type":  "transaction_type",
		"order_create_unix": "order_create_unix",
		"settlement_unix":   "settlement_unix",
		"settlement_amount": "settlement_amount",
		"revenue_amount":    "revenue_amount",
		"fee_tax_amount":    "fee_tax_amount",
	}[strings.TrimSpace(strings.ToLower(sortField))]
	if col == "" {
		col = "settlement_unix"
	}
	dir := "DESC"
	if strings.EqualFold(strings.TrimSpace(sortOrder), "ASC") {
		dir = "ASC"
	}
	return col + " " + dir + ", order_create_unix DESC"
}

// QueryFinanceTransactions reads saved rows with filters.
func QueryFinanceTransactions(ctx context.Context, db *sql.DB, shopID, orderKW, txnType string, fromUnix, toUnix int64, page, pageSize int, sortField, sortOrder string) (rows []FinanceTxnRow, total int, sumSettlement, sumRevenue, sumFee float64, err error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	if err := EnsureFinanceSchema(ctx, db); err != nil {
		return nil, 0, 0, 0, 0, err
	}
	orderKW = strings.TrimSpace(orderKW)
	txnType = strings.TrimSpace(txnType)
	if strings.EqualFold(txnType, "ALL") {
		txnType = ""
	}
	args := []interface{}{
		sql.Named("shop_id", shopID),
		sql.Named("from_u", fromUnix),
		sql.Named("to_u", toUnix),
		sql.Named("kw", orderKW),
		sql.Named("txn_type", txnType),
	}
	where := `
shop_id = @shop_id
AND (@from_u <= 0 OR ISNULL(settlement_unix,0) >= @from_u)
AND (@to_u <= 0 OR ISNULL(settlement_unix,0) < @to_u)
AND (@kw = '' OR order_id LIKE '%' + @kw + '%' OR adjustment_id LIKE '%' + @kw + '%'
     OR transaction_id LIKE '%' + @kw + '%' OR related_order_id LIKE '%' + @kw + '%')
AND (@txn_type = '' OR transaction_type = @txn_type)`

	sumQ := `SELECT COUNT(1),
		ISNULL(SUM(settlement_amount),0), ISNULL(SUM(revenue_amount),0), ISNULL(SUM(fee_tax_amount),0)
		FROM dbo.tiktok_finance_transaction WHERE ` + where
	err = db.QueryRowContext(ctx, sumQ, args...).Scan(&total, &sumSettlement, &sumRevenue, &sumFee)
	if err != nil {
		return nil, 0, 0, 0, 0, err
	}

	offset := (page - 1) * pageSize
	listArgs := append(append([]interface{}{}, args...), sql.Named("n", pageSize), sql.Named("off", offset))
	listQ := `
SELECT shop_id, statement_id, transaction_id, ISNULL(order_id,''), ISNULL(transaction_type,''), ISNULL(currency,''),
  ISNULL(order_create_unix,0), ISNULL(settlement_unix,0),
  ISNULL(settlement_amount,0), ISNULL(revenue_amount,0), ISNULL(fee_tax_amount,0),
  ISNULL(shipping_cost_amount,0), ISNULL(adjustment_amount,0), ISNULL(product_detail,''), ISNULL(flat_json,'{}')
FROM dbo.tiktok_finance_transaction
WHERE ` + where + `
ORDER BY ` + financeSortClause(sortField, sortOrder) + `
OFFSET @off ROWS FETCH NEXT @n ROWS ONLY`

	rs, err := db.QueryContext(ctx, listQ, listArgs...)
	if err != nil {
		return nil, 0, 0, 0, 0, err
	}
	defer rs.Close()
	rows = make([]FinanceTxnRow, 0, pageSize)
	for rs.Next() {
		var r FinanceTxnRow
		var flatStr string
		if err := rs.Scan(
			&r.ShopID, &r.StatementID, &r.TransactionID, &r.OrderID, &r.TransactionType, &r.Currency,
			&r.OrderCreateUnix, &r.SettlementUnix,
			&r.SettlementAmt, &r.RevenueAmt, &r.FeeTaxAmt, &r.ShippingAmt, &r.AdjustmentAmt,
			&r.ProductDetail, &flatStr,
		); err != nil {
			return nil, 0, 0, 0, 0, err
		}
		r.Flat = map[string]string{}
		_ = json.Unmarshal([]byte(flatStr), &r.Flat)
		rows = append(rows, r)
	}
	return rows, total, sumSettlement, sumRevenue, sumFee, rs.Err()
}

// QueryFinanceTransactionsAll for export (cap 50k).
func QueryFinanceTransactionsAll(ctx context.Context, db *sql.DB, shopID, orderKW, txnType string, fromUnix, toUnix int64) ([]FinanceTxnRow, error) {
	rows, _, _, _, _, err := QueryFinanceTransactions(ctx, db, shopID, orderKW, txnType, fromUnix, toUnix, 1, 200, "", "")
	if err != nil {
		return nil, err
	}
	all := append([]FinanceTxnRow{}, rows...)
	page := 2
	for len(rows) == 200 && len(all) < 50000 {
		rows, _, _, _, _, err = QueryFinanceTransactions(ctx, db, shopID, orderKW, txnType, fromUnix, toUnix, page, 200, "", "")
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			break
		}
		all = append(all, rows...)
		page++
	}
	return all, nil
}
