package controllers

import (
	"database/sql"
	"log"
	"net/http"
)

// --- Reports ---

func MarcommReportGift(w http.ResponseWriter, r *http.Request) {
	status := marcommQ(r, "status")
	if status == "" {
		status = "ALL"
	}
	kategori := marcommQ(r, "kategori")
	if kategori == "" {
		kategori = "ALL"
	}
	marcommList(w, r, "xsp_header_gift_marcomm_rpt_getrows",
		sql.Named("p_keywords", marcommQ(r, "keywords")),
		sql.Named("p_status", status),
		sql.Named("p_kategori", kategori),
	)
}

func MarcommReportGiftDetail(w http.ResponseWriter, r *http.Request) {
	status := marcommQ(r, "status")
	if status == "" {
		status = "ALL"
	}
	marcommList(w, r, "xsp_header_gift_marcomm_detail_rpt_getrows",
		sql.Named("p_id_voucher", marcommPathID(r)),
		sql.Named("p_status", status),
	)
}

func MarcommReportRedemption(w http.ResponseWriter, r *http.Request) {
	// reedem_rpt.aspx: ddlCategoryVoucher default "All Voucher"
	kategori := firstNonEmpty(marcommQ(r, "category"), marcommQ(r, "kategori"))
	if kategori == "" {
		kategori = "All Voucher"
	}
	marcommList(w, r, "XSP_APP_MEMBER_REEDEMPTION_REPORT",
		sql.Named("p_from_date", marcommQDate(r, "from_date")),
		sql.Named("p_to_date", marcommQDate(r, "to_date")),
		sql.Named("p_kategori", kategori),
	)
}

func MarcommReportBirthdayVoucher(w http.ResponseWriter, r *http.Request) {
	marcommList(w, r, "XSP_APP_MEMBER_BIRTHDAY_VOUCHER_REPORT",
		sql.Named("p_from_date", marcommQDate(r, "from_date")),
		sql.Named("p_to_date", marcommQDate(r, "to_date")),
	)
}

// MarcommReportVoucherNewMember — voucher BNS_10 (persentase) untuk member baru.
func MarcommReportVoucherNewMember(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := marcommPingPOS(ctx); err != nil {
		writeRbcaJSON(w, rbcaErrorJSON("5000001", "database unavailable"))
		return
	}
	status := marcommQ(r, "status")
	if status == "ALL" {
		status = ""
	}
	rows, err := marcommQuerySP(ctx, `
		SELECT
			b.ID_MEMBER_APPS AS id_member,
			CONVERT(varchar(10), b.TglMember, 23) AS tgl_member,
			b.Nama AS nama,
			CAST(A.NilaiVoucher AS varchar(20)) + '%' AS voucher,
			CONVERT(varchar(10), A.Tanggal_Expired, 23) AS expired,
			CASE A.Status_Penggunaan
				WHEN '1' THEN 'Terpakai'
				WHEN '0' THEN 'Belum terpakai'
				ELSE A.Status_Penggunaan
			END AS status_penggunaan,
			A.Store_ID_Penggunaan AS store_id_penggunaan,
			CONVERT(varchar(10), A.Tanggal_Penggunaan, 23) AS tanggal_penggunaan
		FROM SYS_MEMBER.dbo.DT_MEMBER_VOUCHER A
		INNER JOIN POS_SERVER.dbo.DT_MEMBER b
			ON b.ID_MEMBER = A.ID_MEMBER COLLATE Latin1_General_CI_AS
		WHERE A.promocode = 'BNS_10'
			AND A.CATEGORY = 'VCR'
			AND A.TIPE_POTONGAN = 'PERSENTASE'
			AND (@p_from_date = '' OR b.TglMember >= TRY_CONVERT(date, @p_from_date, 103))
			AND (@p_to_date = '' OR b.TglMember < DATEADD(day, 1, TRY_CONVERT(date, @p_to_date, 103)))
			AND (
				@p_keywords = ''
				OR b.ID_MEMBER_APPS LIKE '%' + @p_keywords + '%'
				OR b.Nama LIKE '%' + @p_keywords + '%'
			)
			AND (@p_status = '' OR A.Status_Penggunaan = @p_status)
		ORDER BY b.TglMember DESC, b.ID_MEMBER_APPS`,
		sql.Named("p_from_date", marcommQDate(r, "from_date")),
		sql.Named("p_to_date", marcommQDate(r, "to_date")),
		sql.Named("p_keywords", marcommQ(r, "keywords")),
		sql.Named("p_status", status),
	)
	if err != nil {
		log.Printf("marcomm voucher new member: %s", err.Error())
		writeRbcaJSON(w, rbcaErrorJSON("5000005", err.Error()))
		return
	}
	marcommWriteRowsOK(w, rows)
}

// --- Voucher reports / lists ---

func MarcommVoucherGenerated(w http.ResponseWriter, r *http.Request) {
	marcommList(w, r, "xsp_voucher_list_getrows",
		sql.Named("p_keywords", marcommQ(r, "keywords")),
		sql.Named("p_from_date", marcommQDateSlashYMD(r, "from_date")),
		sql.Named("p_to_date", marcommQDateSlashYMD(r, "to_date")),
	)
}

func MarcommVoucherReport(w http.ResponseWriter, r *http.Request) {
	marcommList(w, r, "xsp_header_vouchermarcomm_rpt_getrows",
		sql.Named("p_keywords", marcommQ(r, "keywords")),
		sql.Named("p_status", marcommQ(r, "status")),
	)
}

func MarcommVoucherReportDetail(w http.ResponseWriter, r *http.Request) {
	status := marcommQ(r, "status")
	if status == "" {
		status = "ALL"
	}
	marcommList(w, r, "xsp_header_vouchermarcomm_detail_rpt_getrows",
		sql.Named("p_id_voucher", marcommPathID(r)),
		sql.Named("p_status", status),
	)
}

func MarcommVoucherUsed(w http.ResponseWriter, r *http.Request) {
	store := marcommQ(r, "store")
	if store == "" {
		store = "ALL"
	}
	marcommList(w, r, "xsp_early_voucher_getrows",
		sql.Named("p_keywords", marcommQ(r, "keywords")),
		sql.Named("p_from_date", marcommQDateSlashYMD(r, "from_date")),
		sql.Named("p_to_date", marcommQDateSlashYMD(r, "to_date")),
		sql.Named("p_store", store),
	)
}
