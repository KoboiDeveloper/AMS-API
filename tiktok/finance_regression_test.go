package tiktok

import (
	"math"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// Baseline aggregates from official Income (1–6 Dec 2026) after PASS regression.
const (
	baselineMatchCount   = 369
	baselineSettlement   = 76267211.0
	baselineRevenue      = 112862402.0
	baselineTotalFees    = -28121191.0
	baselineAdjustment   = -8474000.0
	baselineNominalCols  = 68
	baselineCompareCells = 25092
)

func regressionDataDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Join(filepath.Dir(file), "..", "testdata", "tiktok_finance_regression")
}

func loadSheetRows(t *testing.T, path, preferSheet string) [][]string {
	t.Helper()
	f, err := excelize.OpenFile(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	sheet := preferSheet
	idx, _ := f.GetSheetIndex(sheet)
	if sheet == "" || idx < 0 {
		list := f.GetSheetList()
		if len(list) == 0 {
			t.Fatalf("no sheets in %s", path)
		}
		sheet = list[0]
	}
	rows, err := f.GetRows(sheet)
	if err != nil {
		t.Fatalf("rows %s: %v", path, err)
	}
	if len(rows) < 2 {
		t.Fatalf("%s has no data rows", path)
	}
	return rows
}

func headerIndex(header []string) map[string]int {
	out := make(map[string]int, len(header))
	for i, h := range header {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		if _, ok := out[h]; !ok {
			out[h] = i
		}
	}
	return out
}

func cell(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

func parseNum(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" || s == "—" {
		return 0, true
	}
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "Rp", "")
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

func rowKey(id, typ string) string {
	return strings.TrimSpace(id) + "|" + strings.TrimSpace(typ)
}

func almostEq(a, b float64) bool {
	if a == b {
		return true
	}
	diff := math.Abs(a - b)
	if diff < 0.005 {
		return true
	}
	scale := math.Max(math.Abs(a), math.Abs(b))
	return scale > 0 && diff/scale < 1e-9
}

// TestFinanceRegressionBaseline compares AMS export vs official Income Excel.
// Protects mapping / sign / fee-shipping math that already passed full regression.
func TestFinanceRegressionBaseline(t *testing.T) {
	dir := regressionDataDir(t)
	appRows := loadSheetRows(t, filepath.Join(dir, "app_export.xlsx"), "Transaksi")
	offRows := loadSheetRows(t, filepath.Join(dir, "official_income.xlsx"), "Detail")

	appH := headerIndex(appRows[0])
	offH := headerIndex(offRows[0])

	idColApp, ok1 := appH["ID Pesanan/Penyesuaian"]
	typeColApp, ok2 := appH["Jenis transaksi"]
	idColOff, ok3 := offH["ID Pesanan/Penyesuaian"]
	typeColOff, ok4 := offH["Jenis transaksi"]
	if !ok1 || !ok2 || !ok3 || !ok4 {
		t.Fatal("missing ID/Jenis transaksi headers")
	}

	// Nominal columns = intersection of headers present in both files that parse as numbers
	// on at least one matched row, excluding pure metadata text fields.
	metaSkip := map[string]bool{
		"ID Pesanan/Penyesuaian": true,
		"Jenis transaksi":        true,
		"Waktu pemesanan":        true,
		"Waktu pembayaran pesanan": true,
		"Mata uang":              true,
		"ID pesanan terkait":     true,
		"Perkiraan berat paket":  true,
		"Berat paket yang bisa dikenai biaya": true,
		"Detail produk terjual":  true,
		"Sumber pesanan":         true,
	}

	var nominal []string
	for name := range appH {
		if metaSkip[name] {
			continue
		}
		if _, ok := offH[name]; ok {
			nominal = append(nominal, name)
		}
	}
	if len(nominal) < baselineNominalCols {
		t.Fatalf("nominal columns=%d want >= %d", len(nominal), baselineNominalCols)
	}

	offByKey := map[string][]string{}
	for _, r := range offRows[1:] {
		k := rowKey(cell(r, idColOff), cell(r, typeColOff))
		if strings.TrimPrefix(k, "|") == "" || k == "|" {
			continue
		}
		offByKey[k] = r
	}

	var (
		matched                                           int
		sumSettle, sumRev, sumFee, sumAdj                 float64
		compareCells, mismatches                          int
		firstMismatch                                     string
	)

	for _, r := range appRows[1:] {
		id := cell(r, idColApp)
		typ := cell(r, typeColApp)
		if id == "" {
			continue
		}
		k := rowKey(id, typ)
		orow, ok := offByKey[k]
		if !ok {
			// fallback: ID only if unique in official file
			found := 0
			var cand []string
			prefix := id + "|"
			for key, row := range offByKey {
				if strings.HasPrefix(key, prefix) {
					found++
					cand = row
				}
			}
			if found == 1 {
				orow = cand
				ok = true
			}
		}
		if !ok {
			t.Errorf("order %s type %s missing in official income", id, typ)
			continue
		}
		matched++

		for _, name := range nominal {
			av, aok := parseNum(cell(r, appH[name]))
			ov, ook := parseNum(cell(orow, offH[name]))
			if !aok || !ook {
				continue
			}
			compareCells++
			if !almostEq(av, ov) {
				mismatches++
				if firstMismatch == "" {
					firstMismatch = name + " id=" + id + " app=" + strconv.FormatFloat(av, 'f', -1, 64) + " off=" + strconv.FormatFloat(ov, 'f', -1, 64)
				}
			}
		}

		if v, ok := parseNum(cell(r, appH["Jumlah penyelesaian pembayaran"])); ok {
			sumSettle += v
		}
		if v, ok := parseNum(cell(r, appH["Total Pendapatan"])); ok {
			sumRev += v
		}
		if v, ok := parseNum(cell(r, appH["Total Biaya"])); ok {
			sumFee += v
		}
		if v, ok := parseNum(cell(r, appH["Jumlah penyesuaian"])); ok {
			sumAdj += v
		}
	}

	if matched != baselineMatchCount {
		t.Errorf("matched=%d want=%d", matched, baselineMatchCount)
	}
	if mismatches > 0 {
		t.Errorf("nominal mismatches=%d first=%s", mismatches, firstMismatch)
	}
	if compareCells < baselineCompareCells {
		t.Errorf("compareCells=%d want >= %d (nominalCols~%d)", compareCells, baselineCompareCells, len(nominal))
	}
	if !almostEq(sumSettle, baselineSettlement) {
		t.Errorf("settlement sum=%.0f want=%.0f", sumSettle, baselineSettlement)
	}
	if !almostEq(sumRev, baselineRevenue) {
		t.Errorf("revenue sum=%.0f want=%.0f", sumRev, baselineRevenue)
	}
	if !almostEq(sumFee, baselineTotalFees) {
		t.Errorf("fees sum=%.0f want=%.0f", sumFee, baselineTotalFees)
	}
	if !almostEq(sumAdj, baselineAdjustment) {
		t.Errorf("adjustment sum=%.0f want=%.0f", sumAdj, baselineAdjustment)
	}
}
