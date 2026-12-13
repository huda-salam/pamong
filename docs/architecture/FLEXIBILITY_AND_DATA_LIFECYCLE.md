# Fleksibilitas, Titik Ekstensi, Entity Tiers & Siklus Hidup Data

Dokumen ini memuat spesifikasi pembeda Use Case vs Workflow, 3 mekanisme fleksibilitas terkontrol, 7 titik ekstensi (Open/Closed), Entity Tiers (Progressive Eject), Modular Monolith, Data Integrity, Klasifikasi Data & Enkripsi Field, Data Lifecycle, Tenant Tier & Portabilitas, serta Strategi & Pipeline Migrasi. Dimigrasikan utuh dari `CLAUDE.md` §6–§16.

---

## 1. Use case vs workflow

Dua konsep ini sering tertukar. Membedakannya dengan tegas adalah fondasi
fleksibilitas framework. Aturan pembeda: **bila sesuatu bisa "menunggu" aksi
orang lain, itu workflow; bila selalu selesai dalam satu request, itu use case.**

| Aspek | Use case | Workflow |
|---|---|---|
| Level | Satu transaksi atomik | Orkestrasi banyak transaksi |
| Durasi | Milidetik, sinkron | Bisa berhari-hari, bertahan |
| Aktor | Satu pemanggil | Banyak aktor lintas waktu |
| State | Tidak menyimpan state alur | State tersimpan & ber-versi |
| Wujud | Kode Go (`usecase/`) | Data (DB) + seed YAML |
| Berubah lewat | Deploy + review | Konfigurasi per-tenant |
| Contoh | "Terbitkan SPM" | "Alur persetujuan SPM 3 tahap" |

Yang berubah pada use case adalah *apa yang terjadi di dalam satu langkah*
(itu strategy bila punya varian — lihat bawah). Yang berubah pada workflow adalah
*langkah apa saja, urutannya, syaratnya, dan notifikasinya*.

Contoh konkret beda tenant pada alur yang sama:
```
Tenant A:  diajukan → validasi_x → validasi_y → selesai (notify: pengaju)
Tenant B:  diajukan → validasi_x → validasi_y → pengesahan_z → selesai
                                                 (notify: pengaju, x, y)
```
Kedua tenant menjalankan use case `validasiPengajuan` dan `sahkanPengajuan` yang
identik. Yang berbeda hanya definisi workflow-nya. Tidak ada business logic yang
digandakan.

---

## 2. Fleksibilitas & titik ekstensi

Framework ini menyediakan fleksibilitas terkontrol lewat mekanisme berbeda
untuk jenis kebutuhan yang berbeda. Semuanya configurable dan berkonstrain ketat:

| Jenis fleksibilitas | Contoh | Disimpan di DB sebagai | Dieksekusi sebagai |
|---|---|---|---|
| Pemilihan algoritma/kebijakan | FIFO vs average, aset vs beban | identifier (`"fifo"`) | strategy Go ter-registry |
| Susunan & syarat langkah | alur approval A vs B | definisi workflow | workflow engine |
| Kondisi boolean | guard transisi, batas anggaran | expression string | DSL boolean tanpa side-effect |

Prinsip yang mendasari semuanya: **tidak ada satu baris logika yang dieksekusi
tersimpan sebagai kode di database.** Yang di DB hanyalah pilihan (identifier),
susunan (struktur), atau kondisi (boolean expression). Logika sesungguhnya selalu
kode Go yang ter-compile, ter-test, dan ter-review. Ini keputusan keamanan sadar
untuk konteks pemerintahan — menutup vektor "kode arbitrary di DB" sepenuhnya.

### Mekanisme 1 — Selectable Strategy (registry pattern)

Untuk titik keputusan yang punya beberapa varian algoritma/kebijakan sah.

Cara kerja: developer menulis interface (port) untuk titik keputusan, lalu beberapa
implementasi, masing-masing didaftarkan ke registry dengan key. Tenant menyimpan
hanya key pilihannya di config. Use case menanyakan ke registry strategy mana yang
aktif untuk tenant ini, lalu menjalankannya.

```
MetodePersediaan (port/interface)
├── "fifo"      → implementasi Go, ter-test
├── "lifo"      → implementasi Go, ter-test
└── "average"   → implementasi Go, ter-test

Config tenant: { "modul.persediaan.metode": "fifo" }   ← hanya key, bukan logika
```

Constraint yang melekat:
- Tenant hanya bisa memilih dari key yang terdaftar. Key tak dikenal → ditolak.
- Opsi yang tersedia untuk tenant = irisan:
  `ditulis developer ∩ diizinkan rule tier nasional ∩ diizinkan tier provinsi`.
  Contoh: bila rule nasional melarang LIFO, LIFO tak muncul sebagai opsi meski
  implementasinya ada.
- Mengubah pilihan = aksi ber-permission + ter-audit + ber-versi dengan effective
  date. Perubahan metode TIDAK retroaktif — berlaku untuk periode baru, tidak
  mengubah data periode yang sudah ditutup.
- Registry memvalidasi **koherensi kombinasi** (bukan hanya "key ada"),
  karena beberapa pilihan akuntansi saling bergantung. Lihat titik ekstensi #5.

Scope pilihan dirancang agar bisa berkembang: kunci config tidak diasumsikan selalu
`tenant_id → key`. Struktur key dibuat cukup kaya untuk mendukung scope masa depan
(per-unit-kerja, per-gudang, per-transaksi) tanpa mengubah skema — lihat titik
ekstensi #2.

### Mekanisme 2 — Workflow as data (template-based)

Untuk susunan langkah, urutan, syarat transisi, SLA, dan notifikasi yang berbeda
antar tenant.

Keputusan desain yang dipilih untuk framework ini:
- Definisi workflow disimpan sebagai **data di database**, bukan file kode. Ini
  yang membuatnya benar-benar changeable per-tenant tanpa redeploy.
- File YAML dalam modul berperan sebagai **seed/baseline** — tervalidasi,
  ter-version-control di Git, dikirim bersama modul. Saat bootstrap, seed di-load
  ke DB. Yang di Git jadi default; yang di DB jadi yang aktif & bisa di-override.
- **Tahap sekarang (hanya developer/admin platform yang menulis):** workflow
  disediakan sebagai **template ber-key**. Developer menulis beberapa template
  lengkap; tenant memilih salah satu (persis seperti strategy). Yang disimpan di
  config tenant: key template + parameter binding (siapa konkret "pejabat X" di
  tenant itu — yang sebenarnya hidup di layer permission, bukan di workflow).
- **Tahap masa depan (pemda menulis sendiri, dengan otorisasi):** menggunakan
  **engine yang sama**, hanya berbeda siapa penulisnya dan seberapa ketat gerbang
  validasinya. Template = workflow yang kebetulan ditulis developer; workflow tenant
  = workflow yang ditulis pemda. Tidak perlu mesin baru — lihat titik ekstensi #3.

Setiap definisi workflow di DB:
- Divalidasi terhadap schema yang sama dengan seed (syntax & struktur) di pintu masuk.
- Disimpan ber-versi dengan effective date; bisa rollback; tercatat siapa mengubah
  kapan dari apa ke apa.
- Perubahan definisi workflow itu sendiri adalah aksi ber-permission yang melewati
  workflow persetujuannya sendiri (bila dikonfigurasi demikian).

### Mekanisme 3 — Expression DSL (guard & kondisi)

Untuk kondisi boolean: boleh-tidaknya transisi, terpenuhi-tidaknya constraint rule.

- DSL sempit tanpa side-effect: hanya membaca konteks (actor, entity, tenant),
  mengevaluasi jadi boolean atau nilai. Tidak bisa akses sistem, tidak bisa loop
  liar, tidak bisa memutasi, hasilnya deterministik.
- Di-compile sekali saat workflow/rule di-load → syntax error ketahuan di pintu
  masuk, bukan saat runtime. Guard wajib menghasilkan boolean (divalidasi tipe).
- DSL bukan tempat algoritma. Bila guard butuh logika lebih rumit dari perbandingan
  + boolean + akses field, itu sinyal logikanya harus pindah ke use case (Go).
- Konservatif secara sengaja: tidak ada fungsi custom yang didefinisikan admin.
  Untuk pemerintahan, auditabilitas > ekspresivitas.

---

## 3. Titik ekstensi (open for extension, closed for modification)

Framework dirancang agar penambahan kemampuan ke depan **tidak menyentuh kode yang
sudah ada**. Semua mengikuti satu ide: menambah = mendaftarkan sesuatu yang baru,
bukan mengubah yang lama.

**#1 — Registry pattern (seragam untuk banyak hal).**
Strategy, workflow template, notification channel, rule evaluator, storage driver,
event bus driver, KMS driver — semuanya memakai bentuk yang sama: sebuah interface + registry
ber-key + fungsi `Register()`. Menambah varian baru = tulis implementasi + daftarkan
satu baris. Kode pemanggil tidak berubah karena ia bergantung pada interface, bukan
implementasi konkret.

**#2 — Config ber-scope yang bisa diperdalam.**
Kunci konfigurasi tenant tidak di-hardcode sebagai `tenant_id → value`. Ia memakai
struktur scope bertingkat (`tenant_id[/unit_kerja_id[/resource_id]]`) dengan resolusi
"paling spesifik menang". Saat ini hampir semua scope = tenant; tapi skema sudah siap
untuk per-unit-kerja, per-gudang, atau per-transaksi tanpa migrasi.

**#3 — Satu workflow engine, dua sumber penulis.**
Engine tidak membedakan workflow yang ditulis developer (template) dari yang ditulis
pemda. Yang berbeda hanya `authoring_source` dan gerbang validasi yang dilewati saat
disimpan. Saat fitur "pemda menulis workflow" diaktifkan nanti, yang ditambah hanya
validator yang lebih ketat + UI editor — engine eksekusi tidak berubah.

**#4 — Tenant customization layer terpisah dari module layer.**
Kustomisasi tenant (custom field, pilihan strategy, pilihan/override workflow, label,
tampilan) hidup di layer terpisah dari definisi modul inti. Upgrade framework tidak
menimpa kustomisasi tenant; kustomisasi tenant tidak mengotori modul inti.

**#5 — Hook validasi koherensi (combination validator).**
Selain validasi "key terdaftar", registry strategy menyediakan titik untuk
mendaftarkan validator kombinasi lintas-pilihan (mis. pendekatan beban + metode
tertentu = tidak koheren).

**#6 — Capability flags.**
Fitur masa depan di-gate lewat capability flag per-tenant, bukan lewat percabangan
kode yang menyebar. Fitur yang belum matang bisa hadir di kode (dormant) dan
diaktifkan per-tenant tanpa rilis terpisah. Mencegah long-lived feature branch.

**#7 — Versioned config dengan effective date (pola berulang).**
Rule, strategy choice, dan workflow definition semua memakai pola yang sama:
nilai berlaku per rentang tanggal, ada riwayat, bisa rollback, non-retroaktif untuk
periode terkunci.

Aturan untuk agen & developer: bila sebuah kebutuhan baru menggoda untuk
"mengubah kode yang sudah ada", periksa dulu apakah ia bisa diekspresikan sebagai
*registrasi* pada salah satu titik ekstensi di atas. Mengubah kode lama hanya
dibenarkan bila tidak ada titik ekstensi yang cocok — dan bila demikian, itu sinyal
perlu ADR untuk menambah titik ekstensi baru, bukan menambal ad-hoc.

---

## 4. Entity tiers — progressive eject

Tidak semua entity butuh jalur hexagonal lengkap. Framework menyediakan tiga tier
yang bisa di-"eject" secara incremental: mulai sederhana, naik kompleksitas saat perlu.

**Tier 1 — Generated penuh, zero Go code.** Untuk data master dan entity sederhana.
Didefinisikan via YAML (atau UI admin nanti), framework handle semuanya: tabel DB,
endpoint CRUD, form UI, permission, audit, validasi deklaratif, search, filter,
pagination, soft delete. Tidak ada file Go yang ditulis developer.

**Tier 2 — Generated + hook.** Butuh validasi/logika ringan di atas CRUD. Developer
menjalankan `pamongctl eject hooks --entity=X`, dapat SATU file hook — CRUD tetap
generated.

**Tier 3 — Full hexagonal.** Untuk entity dengan business logic berat (SPM, SPP).
Developer menjalankan `pamongctl eject usecase --entity=X`, dapat struktur hexagonal
lengkap. YAML tetap jadi source of truth untuk schema.

YAML selalu source of truth untuk field/schema — di tier manapun. Eject menambah,
tidak mengganti. Setiap eject satu arah, tidak bisa di-un-eject.

```bash
# Semua entity mulai dari sini — YAML saja
pamongctl define entity --module=penatausahaan --name=JenisBelanja

# Butuh hook? Eject hook saja
pamongctl eject hooks --entity=penatausahaan.JenisBelanja

# Butuh full use case? Eject use case
pamongctl eject usecase --entity=penatausahaan.SPM
```

Proporsi realistis: ~60-70% Tier 1, ~15-20% Tier 2, ~10-15% Tier 3.

---

## 5. Modular monolith & module packaging

Framework adalah **modular monolith**: satu binary, tapi module boundaries sekuat
service boundaries. Modul bukan plugin — ia di-compile bersama binary utama.

```go
// cmd/server/main.go — satu-satunya tempat modul "dipasang"
func main() {
    app := pamong.New(config.Load())
    app.Register(
        kepegawaian.Module{},
        persuratan.Module{},
    )
    app.Run()
}
```

Modul aktif/nonaktif per-tenant lewat capability flag — bukan unload binary.
Modul yang tidak aktif: route tidak ter-register, menu tidak muncul, event tidak
diproses.

**No-cross-module-join:** modul tidak boleh JOIN tabel dari schema modul lain dalam
satu query. Butuh data modul lain → lewat port. Kalau query butuh data dari dua
modul, itu sinyal: pakai port, atau buat read projection lewat event.

**Dependency antar modul harus DAG (directed acyclic graph).** Divalidasi dari
`DependsOn` di manifest oleh `pamongctl validate modules`. Siklus → reject.
Cara memutus siklus: tentukan modul yang "lebih rendah" (tidak import siapapun
di atas), arah balik selalu event + read projection.

Kesiapan microservice: hexagonal + event bus + no-cross-import + no-cross-join
sudah memberikan ~80% kesiapan. Yang belum ada: saga orchestrator dan data
replication. Dibangun kalau dan saat ada modul yang perlu di-extract.

---

## 6. Data integrity — konvensi framework

Tiga mekanisme ini WAJIB disediakan framework, bukan diserahkan ke developer modul:

**Idempotency.** Setiap use case yang memutasi data menerima idempotency key
dari caller. Framework menyimpan key + response di tabel `gov.idempotency_keys`
(TTL 24 jam). Request duplikat mendapat response yang sama tanpa efek samping.
Developer modul tidak menulis logika idempotency — framework yang handle di
middleware level.

**Optimistic locking.** Setiap entity punya field `version` (integer, auto-increment
saat update). Framework auto-check `WHERE version = expected_version` pada setiap
update. Conflict → `ErrConflict` dengan detail siapa yang mengubah lebih dulu.
Developer modul tidak menulis logika locking.

**Bulk operations.** Framework menyediakan endpoint batch standar untuk approval,
update status, dan operasi lain yang sering dilakukan massal. Setiap item dalam
batch diproses lewat use case yang sama (menjaga validasi & permission), tapi
dalam satu DB transaction dengan partial-success reporting.

---

## 7. Klasifikasi data & enkripsi field (ADR-009/010)

Setiap `FieldDef` mendeklarasikan **`Class DataClass`** — satu sumbu klasifikasi yang
menurunkan perilaku enkripsi, audit, log, dan export lewat tabel kebijakan framework.
Bukan flag per-concern (`Encrypted`/`Sensitive`/`NoLog`) yang mudah salah dikombinasikan.

| Class | Contoh | Enkripsi at-rest |
|---|---|---|
| `public` (default) | nomor surat, status | – |
| `internal` | catatan internal | – |
| `personal` | nama, alamat, jabatan | – (harus dapat dicari) |
| `personal_id` | NIK, NIP, no HP, email, no rekening | **enc + blind index** |
| `specific` | data kesehatan/keuangan pribadi, biometrik | **enc, DEK terpisah** |

Aturan yang mengikat semua modul:

- **Enkripsi selektif, bukan "semua PII".** Hanya `personal_id` & `specific` dienkripsi.
  Nama/alamat tidak — kolom terenkripsi kehilangan `LIKE`/`ORDER BY`/range.
- **Enkripsi otomatis di lapis repository**, digerakkan `FieldDef.Class` — persis seperti
  audit & optimistic locking. **Bukan** dipanggil use case (developer pasti lupa).
- **Equality & `Unique` lewat blind index** (`{field}_bidx`, HMAC). Satu field terenkripsi
  → dua kolom fisik (`_enc` + `_bidx`). Field yang butuh partial/range search tak boleh
  diklasifikasi terenkripsi.
- **Pengikatan kolom & baris (ADR-015 & ADR-016):** Ciphertext diikat ke kolom lewat `PurposeOf` dan ke baris lewat AAD `(tenant, purpose, key_version, row_id)`.
- **Jalur samping wajib ikut ditutup** (ADR-009 §6, ADR-018): audit diff, payload event, cache
  idempotency, staging migrasi, log/trace, clone `gov.user_profiles`. Enkripsi satu kolom
  sambil membocorkan lewat jalur lain = teater keamanan.
- **Custom field tenant** wajib menyatakan class (default aman `internal`).
- Kripto masuk domain hanya lewat `port.CryptoPort` — domain/usecase nol-dependency kripto.
- **KMS pluggable, custody per-tenant (ADR-010).** KMS = driver ber-registry
  (`GOV_CRYPTO_KMS_DRIVER`); siapa pegang KEK = kebijakan per-tenant (`key_custody`).
  Pilihan KMS/custody konkret adalah konfigurasi saat onboarding, bukan keputusan arsitektur —
  driver produksi di-plug tanpa mengubah kode kripto.

Lapisan enkripsi lain (TLS in-transit, LUKS at-rest fisik, backup terenkripsi) adalah
tanggung jawab **ops**, bukan kode — bukan subjek konvensi ini.

---

## 8. Data lifecycle — annual cutoff vs continuous

Modul mendeklarasikan lifecycle datanya di manifest. Framework menyediakan mekanisme
untuk keduanya:

**annual_cutoff** — data dipecah per tahun fiskal (schema per tahun di dalam
tenant DB). Schema tahun lama menjadi read-only setelah hard-close. Modul wajib
mendefinisikan `CarryForwardSpec` (data apa yang dibawa ke tahun baru) dan
`AggregationSpec` (data apa yang dirangkum ke warehouse).

**continuous** — data di satu schema, semua tahun. Performa dijaga lewat Postgres
table partitioning by tahun. Query tahun berjalan cepat (satu partisi), query
lintas tahun tetap bisa.

Decision framework — tiga pertanyaan:
1. Apakah data periode lama masih dimutasi setelah tutup buku? Ya → continuous.
2. Apakah transaksi berjalan butuh data lama saat proses? Ya → continuous.
3. Apakah kehilangan akses cepat ke data lama berdampak operasional? Ya → continuous.

```yaml
# Di manifest modul
data_lifecycle: annual_cutoff    # atau: continuous
carry_forward:
  - entity: SisaPagu
    query: "SELECT rekening_id, sisa FROM pagu WHERE sisa > 0"
    target: pagu_awal
aggregation:
  - entity: RealisasiBulanan
    query: "SELECT bulan, sum(nilai) ..."
    target: warehouse.realisasi_tahunan
```

---

## 9. Tenant tier & portabilitas

Tenant bisa "naik level" tanpa mengubah kode aplikasi:

**Tier 1 — Shared server, DB per-tenant.** Default untuk onboarding. Semua tenant
DB di satu Postgres instance. Isolasi sudah penuh karena DB terpisah.

**Tier 2 — Dedicated DB server.** Tenant dipindah ke Postgres instance sendiri
(masih satu mesin fisik atau VM terpisah).

**Tier 3 — Dedicated server/VPS.** Postgres di server milik pemda sendiri.

Kode aplikasi tidak berubah — tenant resolver membaca `tenant_registry` di identity
DB untuk menentukan di mana DB tenant berada. Proses naik tier:
`pg_dump → transfer → pg_restore → update registry → verify`.

Identity DB selalu sentral, tidak pernah ikut tenant. Data identity di-clone ke
tenant via event.

---

## 10. Migration strategy

**Definisi migrasi hidup di kode modul** — `modules/{modul}/migrations/`.

**Tracking di dua tempat:**
- Tenant DB (`gov.migration_history`) — sumber kebenaran apa yang sudah jalan.
- Identity DB (`id.tenant_migrations`) — monitoring lintas tenant oleh admin platform.

**Backward-compatible migration wajib:** kode baru harus jalan di schema lama &
baru selama window migrasi. Breaking change butuh dua rilis.

**Rollout per-tenant:** canary dulu, batch sisanya, throttled, rollback per-tenant
independen.

**Dokumentasi struktur DB — dua file, wajib di PR yang sama:**
- `docs/DB_CHANGELOG.md` — **riwayat**: satu entri per PR yang mengubah struktur DB
  (apa berubah, kapan, kenapa, reversibel atau tidak). Append; entri lama tidak diedit.
- `docs/DB_SCHEMA.md` — **keadaan akhir**: satu file berisi seluruh skema yang berlaku
  sekarang (topologi, tiap tabel/kolom/index/constraint) plus penjelasannya.

Yang dihitung sebagai perubahan struktur DB bukan hanya file `.sql`: DDL
*ensure-schema-on-write* di kode Go (mis. `tenantrole/adapter/db/schema.go`), perubahan
generator DDL (`infra/db/ddl.go`), perubahan index/constraint/default, dan perubahan cara
skema diterapkan ikut dihitung. Detail konvensi: `docs/DOCUMENTATION_CONVENTION.md` §7.

---

## 11. Data migration pipeline (legacy import)

Import data dari sistem lama mengikuti pipeline bertahap:

```
File mentah (xlsx/csv) → Staging table (data apa adanya)
    → Mapping & transform (aturan konversi per-pemda, sebagai config)
    → Validasi (referensi, format, duplikat)
    → Dry-run report (preview, belum commit)
    → Commit ke production (dengan audit: "sumber: migrasi sistem X")
```

Staging table terpisah dari tabel production. Mapping rules sebagai konfigurasi
per-pemda, bukan kode. Dry-run wajib sebelum commit.
