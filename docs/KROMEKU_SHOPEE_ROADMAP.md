# Kromeku — Shopee Scraper Feature Roadmap

Tujuan: membuat alur **Shopee → katalog → WooCommerce** tahan perubahan halaman, jelas statusnya, dan layak dipakai harian.

Prinsip: tidak menembus CAPTCHA/anti-bot; pengambilan data tetap dari halaman publik yang dibuka pengguna atau fetch normal dengan rate limit.

## Status implementasi 2026-11-29

| Item | Status |
|---|---|
| 2.1 Parser Shopee extension (embedded state, item/shop id, varian, error code) | Selesai, diuji fixture; belum live |
| 2.2 Normalisasi varian | Selesai (ekstraksi + publish variable product) |
| 2.3 Listing Shopee (`-i.` links, deteksi halaman) | Sebagian; auto-scroll ada, loop pagination khusus belum |
| 2.4 Error taxonomy | Sebagian (kode challenge/layout/rate-limit di klien & backend; pacing per-proses per host, belum distributed bucket) |
| 2.5 Adapter health + fixture | Selesai (tabel health, endpoint, halaman Connectors) |
| 3.1 Review queue | Selesai |
| 3.2 Publish preflight | Selesai (belum ada diff harga remote) |
| 3.3 Aturan harga per store | Selesai (markup + pembulatan) |
| 3.4 Saran kategori | Selesai (token overlap) |
| 3.5 Scheduled re-scrape + price history | Sebagian (interval tenant + snapshot harga/stok, termasuk edit manual; belum auto-publish) |
| 3.6 Variable product publishing | Selesai terhadap mock; real store belum diverifikasi |
| 4 Onboarding wizard | Diperbarui dengan langkah WooCommerce, review, publish |
| 4 Job center | Sudah ada retry/cancel/pause |
| 4 Watchlist + auto-sync + remote diff | Selesai (hourly watch refresh, notification, auto-sync per store, read-only diff) |
| 4 Rollback/unpublish | Selesai: remote product kembali ke draft, mapping `unpublished` |

## 1. Kondisi saat ini (jujur)

| Area | Kondisi |
|---|---|
| Adapter Shopee backend | DOM + JSON-LD generik, deteksi anti-bot, koreksi harga micro-unit |
| Extension Shopee | Adapter host + ekstraksi generik (JSON-LD/DOM), belum ada parser khusus item Shopee |
| Varian Shopee | Belum dinormalisasi khusus (nama varian, harga per varian, stok per varian) |
| Listing Shopee | Belum ada ekstraksi listing khusus Shopee (pagination/infinite scroll) |
| Verifikasi | Fixture/unit test; belum ada uji live per domain (ID/MY/SG/PH/TH/VN/TW/BR/MX) |
| Sinkronisasi harga/stok | Manual re-publish/sync, belum terjadwal per sumber |
| Kualitas data | Ada quality score, belum ada review queue atau alasan field hilang yang terlihat |

## 2. Prioritas P0 — membuat scraping Shopee benar-benar jalan

### 2.1 Parser Shopee khusus di extension (bukan generic)
- Ambil `item_id`, `shop_id`, `shop_name`, `sold`, `rating`, `likes`, `stock`, `variants` dari embedded state/JSON halaman.
- Deteksi halaman: produk, listing toko, pencarian, flash sale.
- Simpan `warnings` bila field hanya berasal dari tebakan DOM.
- **Effort:** 3–5 hari · **Dampak:** tinggi

### 2.2 Normalisasi varian Shopee
- Model varian: `name`, `option groups` (warna/ukuran), `price`, `original_price`, `stock`, `image`, `sku`.
- Samakan dengan skema varian katalog yang sudah ada.
- **Effort:** 2–3 hari · **Dampak:** tinggi (banyak produk Shopee bervarian)

### 2.3 Listing Shopee + batas aman
- Ekstraksi kartu listing, dedupe by `item_id`, pagination/auto-scroll dengan batas item dan batas halaman.
- Hormati jeda antar-request; tidak ada paralel agresif per domain.
- **Effort:** 3–4 hari · **Dampak:** tinggi

### 2.4 Rate limit & klasifikasi error per domain
- Bucket per domain (Shopee ID/MY/...), backoff saat 429/anti-bot challenge.
- Error taxonomy: `challenge`, `not_found`, `layout_changed`, `rate_limited`, `requires_login`.
- Tampilkan aksi yang tepat: "buka lewat extension", "tunggu", "perbaiki selector".
- **Effort:** 2–3 hari · **Dampak:** tinggi

### 2.5 Selector health & fixture per locale
- Fixture HTML/JSON Shopee per domain (minimal ID + satu domain lain).
- Tes regresi adapter di CI; alert saat success rate turun.
- Halaman admin "Adapter health": versi, domain, last success, error rate.
- **Effort:** 3–4 hari + maintenance · **Dampak:** tinggi

## 3. Prioritas P1 — membuat alur ke WooCommerce efisien

### 3.1 Review queue & quality gate
- Produk dengan field wajib hilang (judul/harga/gambar/kategori) masuk "Needs review" sebelum bisa publish.
- Tampilkan alasan per field dan sumbernya (JSON-LD vs DOM vs embedded).
- **Effort:** 2–3 hari · **Dampak:** tinggi

### 3.2 Publish preflight
- Validasi sebelum enqueue: judul, harga > 0, mata uang, SKU unik per store, gambar minimal 1, kategori ter-map.
- Tampilkan diff untuk update: harga lama → baru, stok, deskripsi, gambar.
- **Effort:** 2–3 hari · **Dampak:** tinggi

### 3.3 Aturan harga per store
- Markup/margin (%), pembulatan (mis. ke 1.000), konversi mata uang, override per kategori.
- Simpan aturan per store; tampilkan harga akhir di preview.
- **Effort:** 2–3 hari · **Dampak:** tinggi (fitur yang langsung dipakai seller)

### 3.4 Kategori & atribut mapping yang lebih pintar
- Saran kategori WooCommerce berdasarkan nama kategori Shopee + judul.
- Mapping brand/tag dasar; default category per store.
- **Effort:** 3–5 hari · **Dampak:** sedang–tinggi

### 3.5 Sinkronisasi terjadwal + price/stock history
- Jadwal re-scrape per sumber/tenant (harian/6 jam), hanya URL Shopee yang disimpan.
- Simpan snapshot harga/stok; tampilkan perubahan dan alert.
- Publish update hanya jika ada perubahan (hindari API call sia-sia).
- **Effort:** 4–6 hari · **Dampak:** tinggi

### 3.6 Variabel product publishing
- Publish varian Shopee menjadi WooCommerce variable product + variations.
- Fallback ke simple product bila varian tidak lengkap.
- **Effort:** 5–8 hari · **Dampak:** tinggi untuk katalog fashion

## 4. Prioritas P2 — operasional & komersial

- **Onboarding wizard**: tempel URL Shopee → preview → import → connect WooCommerce → publish draft.
- **Bulk paste & scrape selection**: tempel banyak link, atau pilih kartu di listing.
- **Job center**: progress per item, retry satu item, error yang bisa ditindaklanjuti.
- **Per-store publishing dashboard**: success rate, error teratas, waktu publish terakhir.
- **Rollback/unpublish**: tarik produk dari store tanpa menghapus katalog.
- **API publik**: endpoint scrape/publish yang sama dengan dashboard, dengan scope.
- **Usage & quota UX**: tampilkan sisa kredit dan batas store sebelum operator kena 402.
- **Template deskripsi/judul**: bersihkan emoji/HTML, batas panjang, pola judul.

## 5. Ide pembeda (moat)

1. **Change detection** — bukan sekadar scrape, tapi "produk ini berubah harga/stok, mau update store?".
2. **Confidence-aware extraction** — setiap field punya keyakinan dan sumber; tidak menebak.
3. **Adapter health publik/internal** — operasi tahu kapan Shopee berubah sebelum pelanggan komplain.
4. **Publish diff + rollback** — seller berani update massal karena bisa melihat dan membatalkan.
5. **Selector playground** — uji selector pada URL nyata sebelum menyimpan source.

## 6. Urutan sprint yang disarankan

| Sprint | Isi | Estimasi |
|---|---|---|
| 1 | Parser Shopee extension + varian + error taxonomy | 1–1.5 minggu |
| 2 | Review queue + publish preflight + aturan harga | 1 minggu |
| 3 | Listing Shopee + scheduled re-scrape + price history | 1.5–2 minggu |
| 4 | Variable product publishing + category suggestions | 2 minggu |
| 5 | Adapter health, job center, onboarding wizard | 1.5 minggu |

## 7. Metrik keberhasilan

- Success rate ekstraksi Shopee per domain (target > 95% untuk halaman yang dibuka via extension).
- Waktu dari URL → produk siap publish (< 60 detik).
- Persentase publish yang lolos preflight tanpa intervensi.
- Jumlah publish gagal yang berhasil di-retry.
- Rasio produk "needs review" yang akhirnya dipublish.
