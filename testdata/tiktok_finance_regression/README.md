# TikTok Finance Regression Baseline (stable)

Baseline permanen setelah regression PASS terhadap laporan Income resmi TikTok Shop
periode **1–6 Desember 2026** (shop Celcius Men / `7496211951673510435`).

## File

| File | Sumber |
|---|---|
| `app_export.xlsx` | Export portal AMS yang lulus PASS (`tiktok-transaksi-7496211951673510435-2026-12-01-2026-12-06`, sync setelah fix ongkir pembeli/return) |
| `official_income.xlsx` | Unduh Seller Center `income_20261208084907(UTC+7).xlsx` (sheet **Detail**) |

## Aggregate yang harus tetap cocok

| Metrik | Nilai |
|---|---:|
| Transaksi (match ID) | 369 |
| Total Settlement | 76267211 |
| Total Revenue | 112862402 |
| Total Fees (Total Biaya) | -28121191 |
| Total Adjustment | -8474000 |
| Titik banding nominal | 25092 (68 kolom × 369) |

## Source code stabil

Tag API: `tiktok-finance-stable-2026-12-08` (commit mapping ongkir/biaya yang lulus regression).

**Jangan ubah** business logic, financial calculation, sign handling, dan mapping nominal yang sudah benar tanpa menjalankan ulang tes ini.

## Metadata (pengembangan lanjut)

Kolom non-nominal (waktu pembayaran, berat paket, detail produk, sumber pesanan, ID terkait)
boleh dilengkapi **hanya jika field tersedia di Open API**. Jangan hardcode / mengarang nilai.

## Menjalankan tes

```bash
go test ./tiktok -run TestFinanceRegressionBaseline -v
```
