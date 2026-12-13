# AGENTS.md — Pamong Framework

Aturan ini selalu aktif (*always-on*) untuk seluruh sesi agen (Antigravity & coding agent lainnya) di repositori ini. Ukuran file ini dijaga ketat **< 24 KB** agar tidak pernah terpotong oleh batas konteks rule engine. Spesifikasi mendalam dan prosedur bertahap dimuat secara *progressive disclosure* melalui dokumen arsitektur di `docs/architecture/` dan Workspace Skills di `.agents/skills/`.

---

## 1. Konteks Proyek & Peta Rujukan Wajib

Pamong adalah backend framework ERP untuk pemerintah daerah (Provinsi & Kab/Kota) berbasis Go (Hexagonal Architecture, Modular Monolith, DB-per-tenant + DB Identity Sentral terpisah). Frontend menggunakan Frappe UI dengan adapter Go (REST/WebSocket). Tujuan utama framework: **menyediakan rails, bukan kebebasan** — convention over config, constraint bertingkat, dan enforcement lewat tooling, bukan sekadar dokumentasi.

**Dokumen rujukan wajib (baca sesuai area kerja):**
- `ROADMAP.md` — urutan phase, sub-phase, daftar PR/jobs, Definition of Done (termasuk **Aturan 11 & 12**), dan backlog utang teknis (`DEFERRED`).
- `docs/CODING_PHILOSOPHY.md` — *mengapa* di balik keputusan teknis dan hierarki prioritas saat prinsip berkonflik (Keamanan & Integritas Data > Kebenaran > Auditabilitas > Predictability > DX > Performa > Keringkasan).
- `docs/CODE_CONVENTION.md` — standar konkret penulisan kode Go (termasuk aturan penanda §9).
- `docs/DOCUMENTATION_CONVENTION.md` — cara menulis PRD, ADR (`Amends` vs `Supersedes`), komentar godoc, dan panduan komponen lokal (`AGENTS.md`/`CLAUDE.md`).
- `docs/GIT_WORKFLOW.md` — alur Git HYBRID (review sebelum push, history `main` wajib linear `--ff-only`).
- `docs/DB_SCHEMA.md` & `docs/DB_CHANGELOG.md` — struktur DB aktual saat ini & riwayat perubahannya (**wajib baca sebelum menyentuh DDL/migrasi/repo, dan perbarui keduanya di PR yang sama**).
- `docs/security/REVIEW_BACKLOG.md` — peta status keamanan (`HARDENED`, `OPEN`, `TERTUTUP`, `DEFERRED`).
- **Spesifikasi Arsitektur Mendalam** (hasil modularisasi penuh `CLAUDE.md` tanpa pengurangan substansi):
  - `docs/architecture/HEXAGONAL_AND_CONVENTIONS.md` — aturan Hexagonal, 4 kategori port wajib, struktur monorepo & modul, konfigurasi `GOV_*`, dan konvensi penamaan (Go, DB, Event, Permission).
  - `docs/architecture/IDENTITY_AND_AUTH.md` — pemisahan Person/Employment/Persona (`citizen` vs `employee`), model role 2 lapisan (sentral global/scoped + tenant) + delegasi, 3 alur login, struktur JWT, event sync clone, `UserResolver` & `AuthContext`.
  - `docs/architecture/FLEXIBILITY_AND_DATA_LIFECYCLE.md` — Use Case vs Workflow, 3 mekanisme fleksibilitas (Strategy, Workflow as data, Expression DSL), 7 titik ekstensi (Open/Closed), Entity Tiers (Tier 1–3 progressive eject), Modular Monolith, Data Integrity (idempotency, optimistic locking, bulk), Klasifikasi Data & Enkripsi Field (`DataClass`, blind index, AAD), Data Lifecycle (`annual_cutoff` vs `continuous`), Tenant Tier 1–3, dan Pipeline Migrasi.

**Panduan Lokal Komponen:** Tiap komponen memiliki `AGENTS.md` (dan `CLAUDE.md` identik) yang otomatis dimuat Antigravity saat bekerja di sub-direktori tersebut, serta umumnya `PRD.md` (sub-komponen seperti `tenantrole/` & `delegation/` merujuk `core/permission/PRD.md`; modul referensi `modules/surat_masuk/` sengaja tanpa PRD). Saat bekerja di satu komponen, baca panduan lokalnya + PRD terkait + port di `port/`.

**Workspace Skills (`.agents/skills/`, aktif *on-demand*):**
- `pamong-dod-and-pr` — Checklist 12 butir sebelum commit, template PR, CI gates, 14 rule linter, dan pemeriksaan batas durabilitas.
- `pamong-new-module` — Prosedur baku 10 langkah menambah modul bisnis baru + standar piramida testing & coverage per-layer.
- `pamong-db-and-migration` — Prosedur perubahan DDL, migrasi append-only (up+down), enkripsi `_enc`/`_bidx`, serta sinkronisasi `DB_SCHEMA.md` & `DB_CHANGELOG.md`.
- `pamong-adr` — Aturan dan template pembuatan/amandemen Architecture Decision Record (`docs/adr/`).
- `pamong-security-review` — Prosedur adversarial security review berbasis `docs/security/REVIEW_BACKLOG.md` & permukaan sensitif (`identity/`, `crypto/`, `permission/`).

---

## 2. Invariant Arsitektur & Konvensi Inti

1. **Hexagonal Murni:** Package di bawah `domain/` dan `usecase/` **dilarang keras** mengimport `infra/`, `adapter/`, `database/sql`, driver DB, HTTP client, atau library eksternal selain stdlib Go dan `port/` (pengecualian tipe nilai murni sesuai `CODE_CONVENTION.md`, mis. `uuid`, `decimal` untuk uang — tidak pernah `float64` untuk uang). Wiring DI hanya boleh terjadi di `bootstrap.go` (tingkat modul) dan `cmd/server/` (composition root).
2. **Modular Monolith & Batas Modul:**
   - Satu binary (`cmd/server/main.go`), batas modul sekuat service.
   - **Dilarang** import internal package lintas modul dan **dilarang** `JOIN` tabel lintas schema modul (`no-cross-module-import`, `no-cross-schema-join`). Komunikasi lintas modul wajib lewat `port/` atau `EventBus` (read projection).
   - Dependency keras di `Manifest.DependsOn` wajib membentuk DAG.
3. **Database & Multi-Tenancy:**
   - **DB-per-tenant, schema-per-module** (`{schema}.{entity_plural}`). Tabel framework tenant di schema `gov.*`; tabel scheduler platform ber-residensi sentral (`gov.scheduled_jobs`, `gov.job_runs`, `gov.job_locks` di DB sentral, ADR-023); tabel identity sentral di DB terpisah (`id.*`).
   - Modul bisnis **dilarang** mengakses DB tenant lain, **dilarang** query `id.*` langsung, **dilarang** query `gov.user_profiles` langsung (wajib lewat `port.UserResolver`), dan **dilarang** mengubah data user di tenant (read-only clone; mutasi identitas hanya lewat `identity/` → event → clone).
   - Modul bisnis **dilarang** decode JWT sendiri (baca klaim dari `gateway.Context`) dan wajib memeriksa `IsCitizen()` bila melayani publik & internal. Atribut identitas pada dokumen historis (surat, SPM) wajib **di-snapshot** saat pembuatan, bukan di-join live.
4. **Tidak Ada Kode Eksekusi di Database:** DB hanya menyimpan identifier strategy (`"fifo"`), struktur definisi workflow, atau expression DSL boolean sempit tanpa side-effect. Logika eksekusi selalu kode Go yang ter-compile dan ter-test.
5. **Penamaan Ringkas:**
   - Event: `{modul}.{entity}.{kejadian_past_tense}` (titik, mis. `surat_masuk.surat.diterima`).
   - Permission: `{modul}:{entity}:{aksi}` (titik dua, mis. `surat_masuk:surat:buat`). Pemakaian permission modul lain wajib dideklarasikan di `Manifest.Permissions.Imports` (dan `Exports` di modul asal).
   - Strategy key: `{modul}.{titik}.{varian}` · Workflow template key: `{modul}.{alur}.{varian}` · Notification template key: `{modul}.{kejadian}`.
   - Env var: prefix `GOV_{SECTION}_{KEY}`. Modul bisnis **dilarang** memanggil `os.Getenv` langsung (terima config via `Bootstrap` / deklarasi `Manifest.Config`).

---

## 3. Sebelas Aturan Pengembangan — WAJIB Diikuti

1. **Mulai dari `manifest.go`, bukan dari kode.** Lengkapi entity, permission (groups/exports/imports), event (produces/consumes), workflow ref (`embed.FS`), dan notification ref (`embed.FS` — setiap `notify.template` di YAML workflow wajib punya default). Pastikan `pamongctl validate modules` lulus sebelum menulis use case/handler.
2. **Handler hanya boleh parse, delegate, respond.** Dilarang `db.Query(...)` atau `repo.FindByID(...)` di `adapter/http/handler.go` (`handler-no-direct-repo`).
3. **Permission check wajib di baris pertama handler / pintu eksekusi** (`ctx.RequirePermission(PermKonstanta)`), sebelum `Bind`, sebelum log, sebelum apapun (`handler-must-check-permission`).
4. **Event publish hanya lewat port terdaftar dengan konstanta** dari `domain/events.go` modul sendiri (`event-must-use-const`), dengan schema terdaftar di `Manifest.Events.Produces` dan di-wire ke `SchemaRegistry`. Payload event dilarang memuat `personal_id` mentah (ADR-018).
5. **Deklarasi `Audit` dan `Lockable` pada `EntityDef` selalu eksplisit.** Tidak ada zero-value valid: wajib `domain.Audited{}` atau `domain.NotAudited{Reason: "..."}`, serta `domain.Lockable{FiscalField: "..."}` atau `domain.NotLockable{}` (`entity-explicit-auditable`). Klasifikasi data `FieldDef.Class` (`public`, `internal`, `personal`, `personal_id`, `specific`) menentukan enkripsi otomatis & blind index di lapis repository (ADR-009/015/016).
6. **Raw SQL hanya dengan anotasi eksplisit:** `// gov:raw-ok reason=<alasan> query=<nama>` (`raw-sql-must-annotate`). Repo Tier 3 dilarang menyentuh kolom `_enc` mentah tanpa helper framework (`encrypted-field-no-raw-query`).
7. **Workflow mengorkestrasi use case, tidak berisi business logic.** Bila bisa "menunggu" aksi orang lain = workflow; bila selesai dalam satu request atomik = use case. Action dalam workflow **hanya** memanggil use case via `port.WorkflowAction` bertipe (ADR-022), tidak akses DB langsung, tidak menghitung (`workflow-action-no-logic`). Workflow berbicara dalam **peran** (bukan orang konkret).
8. **Tidak ada hardcode string permission atau role.** Selalu definisikan dan gunakan konstanta bernama.
9. **Domain & use case nol import `infra/`.** Dijaga ketat oleh analyzer `domainnoinfra`.
10. **Varian algoritma/kebijakan = Strategy Registry ber-key, bukan `if tenant.x == ...`** (`tenant-branch-must-be-strategy`, `strategy-key-must-be-registered`).
11. **Batas durabilitas & kontrak sambungan wajib diperiksa mekanis (DoD Aturan 11 & 12):**
    - **Tidak ada komponen "selesai tapi dorman" (Aturan 11):** Setiap adapter, middleware, use case ber-handler, subscriber, job, atau store **wajib dirakit hidup di composition root (`cmd/server` atau `pamongctl`) pada PR yang sama**, lengkap dengan test atas **rakitannya** (bukan hanya unit test komponen). Bila terhalang dependensi yang belum ada, tandai `SEBAGIAN` + `// DEFERRED(Phase-X.Y | PR-X.Y.Z): ...` + entri backlog `ROADMAP.md` (jangan beri ✅).
    - **Periksa urutan tulisan durable:** Untuk jalur yang menulis durable >1×, daftarkan tulisannya berurutan, tandai titik commit, dan nyatakan akibat kegagalan sesudahnya. **Efek yang tak bisa dibatalkan (email/pesan keluar, pihak ketiga, tulisan ke DB lain) DILARANG mendahului commit baris otoritatifnya.** Tulisan durable ke dua DB berbeda dalam satu jalur wajib memiliki ADR (ADR-024).
    - **Kontrak sambungan sebelum komponen kedua (Aturan 12):** Bila sambungan (a) melintasi batas durabilitas, (b) melintasi batas tenant/DB, atau (c) komponen ditulis sebelum pemanggilnya ada, **wajib** tulis kontrak sambungannya di PRD atau doc comment port (siapa memanggil siapa, sinkron/asinkron, ber-retry atau tidak, semantik gagal di tiap sisi). PR yang me-wire komponen wajib mengonfirmasi atau meng-amend asumsi pemanggil tersebut secara eksplisit.

---

## 4. Batas Kerja dengan Core Framework

- **BOLEH:** Import interface dari `port/`; implement interface framework; daftar modul lewat `Bootstrap()`; subscribe event modul lain & pakai permission modul lain lewat deklarasi `Manifest` (`Consumes`, `Exports`/`Imports`).
- **TIDAK BOLEH:** Mengubah `core/` atau `port/` tanpa ADR; mem-bypass domain registry; mengakses DB tenant lain; import internal modul lain; publish event tak terdaftar; memutasi `gov.user_profiles` dari modul bisnis; memanggil identity DB langsung dari modul bisnis.

---

## 5. Disiplin Kerja Agen (Testing, Git, & Aturan Sesi)

- **Baca konteks lokal dulu:** Sebelum menyentuh kode modul/komponen, selalu baca `manifest.go` + `domain/ports.go` (untuk modul) atau `AGENTS.md` lokal + `PRD.md` (untuk komponen core/infra). Gunakan `modules/surat_masuk/` sebagai struktur referensi modul (dengan tetap mematuhi aturan `db.NewRepository` & `OutboxStore` terbaru).
- **Use case + test berpasangan & mock port:** Saat membuat use case baru, tulis unit test-nya (minimal: 1 happy path, 1 permission-denied, 1 validasi gagal) sebelum pindah tugas. Target coverage per-layer: `domain/` ≥ 90%, `usecase/` ≥ 85%, `adapter/db/` ≥ 70%, `adapter/http/` ≥ 60%. Setiap menambah port generik baru di `port/`, sediakan mock-nya di `testkit/` (`testkit` dilarang mengimport domain modul bisnis spesifik — gunakan stub lokal di `_test.go` untuk port spesifik modul).
- **Larangan placeholder & aturan penanda (`CODE_CONVENTION.md` §9):** Jangan pernah menulis `// TODO: implement` — tulis implementasi minimal yang benar atau tanya ke developer. Setiap penanda wajib ber-referensi: `TODO(PR-X.Y.Z | #issue)`, `FIXME(#issue)`, `DEFERRED(Phase-X.Y | PR-X.Y.Z)` (dan `DEFERRED` wajib punya entri padanan di backlog `ROADMAP.md`).
- **Migrasi & Skema DB:** File migrasi bersifat **append-only** (jangan edit migrasi yang sudah ada; buat nomor urut baru + wajib punya pasangan `down`). Setiap perubahan DDL (`.sql`, *ensure-schema-on-write* di Go, atau `infra/db/ddl.go`) **wajib** menambah entri `docs/DB_CHANGELOG.md` dan menyelaraskan `docs/DB_SCHEMA.md` (salin tipe/constraint persis dari DDL sumber, jangan mengarang).
- **Disiplin Scope & Konfirmasi:**
  - Bila instruksi satu kali dari developer bertentangan dengan aturan di `AGENTS.md` / `CODING_PHILOSOPHY.md`, **tanyakan konfirmasi** sebelum mengikutinya.
  - Bila menemukan pelanggaran konvensi di file luar scope tugas yang sedang dikerjakan, **catat di respons** tetapi jangan ubah di luar scope.
  - **Permukaan SENSITIF (`identity/`, `infra/crypto/`, `core/permission/`, `tenantrole/`, `delegation/`):** Selalu beri peringatan (*flag*) eksplisit ke developer bahwa perubahan ini sensitif dan memerlukan adversarial security review ekstra sebelum commit/push.
- **Git & Verifikasi Sebelum Commit/Push:** Ikuti `docs/GIT_WORKFLOW.md` (format `{type}({scope}): {deskripsi lowercase}`, type valid: `feat|fix|refactor|test|docs|chore|perf|sec`, history `main` linear). Pastikan `gofmt`, `go vet ./...`, `go build ./...`, `go test -race ./...`, dan `pamongctl lint ./...` lulus, lalu jalankan checklist di skill `pamong-dod-and-pr`.
