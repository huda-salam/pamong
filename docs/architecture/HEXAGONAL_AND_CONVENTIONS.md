# Arsitektur, Monorepo, Konfigurasi & Konvensi Penamaan

Dokumen ini memuat spesifikasi permanen arsitektur Hexagonal, struktur monorepo, sistem konfigurasi (`GOV_*`), dan konvensi penamaan Pamong Framework. Dimigrasikan utuh dari `CLAUDE.md` §1–§4 agar selalu tersedia lengkap tanpa terpotong batas ukuran file rule agen.

---

## 1. Arsitektur: Hexagonal (Ports & Adapters)

Seluruh domain — termasuk modul bisnis dan core services — WAJIB mengikuti
pola hexagonal architecture. Ini tidak opsional.

```
┌─────────────────────────────────────────────────────┐
│                    Domain Core                       │
│   Entity · Use Case · Domain Service · Port          │
└──────────────┬──────────────────┬───────────────────┘
               │                  │
        (Port / Interface)  (Port / Interface)
               │                  │
   ┌───────────▼──────┐  ┌────────▼──────────┐
   │  Driving Adapter │  │  Driven Adapter    │
   │  (HTTP handler,  │  │  (DB repo, event   │
   │   CLI, scheduler)│  │   bus, storage,    │
   └──────────────────┘  │   metrics, cache)  │
                         └───────────────────┘
```

### Aturan hexagonal yang tidak boleh dilanggar

**Domain core tidak boleh tahu detail infrastruktur.**
Tidak ada import `database/sql`, driver DB, HTTP client, atau library eksternal
di dalam package domain (`domain/`, `service/`, `usecase/`).

**Komunikasi masuk ke domain hanya lewat Port (interface).**
HTTP handler, scheduler, dan CLI adalah *driving adapter* yang memanggil
use case lewat interface. Handler tidak boleh memanggil repository langsung.

**Komunikasi keluar dari domain hanya lewat Port (interface).**
Domain mendefinisikan interface (port), infrastruktur mengimplementasi.
Domain tidak pernah bergantung pada implementasi konkret.

**Empat port kategori wajib untuk setiap modul:**

```go
// 1. Repository port — didefinisikan di domain, diimplementasi di infra/db
type SuratMasukRepository interface {
    FindByID(ctx context.Context, id uuid.UUID) (*SuratMasuk, error)
    Save(ctx context.Context, s *SuratMasuk) error
    // ...
}

// 2. EventPublisher port — didefinisikan di domain, diimplementasi di infra/eventbus
type EventPublisher interface {
    Publish(ctx context.Context, event domain.Event) error
}

// 3. StoragePort — didefinisikan di domain, diimplementasi di infra/storage
type StoragePort interface {
    Upload(ctx context.Context, key string, r io.Reader, meta StorageMeta) error
    Download(ctx context.Context, key string) (io.ReadCloser, error)
    Delete(ctx context.Context, key string) error
}

// 4. MetricsPort — didefinisikan di domain, diimplementasi di infra/observability
type MetricsPort interface {
    RecordDuration(name string, d time.Duration, tags map[string]string)
    IncrCounter(name string, tags map[string]string)
    SetGauge(name string, v float64, tags map[string]string)
}
```

### Struktur direktori wajib per modul (hexagonal)

```
modules/{nama_modul}/
├── domain/                  # Inti — zero external dependency
│   ├── entity.go            # Struct domain, value object
│   ├── service.go           # Domain service (pure business logic)
│   ├── errors.go            # Domain-specific error types
│   └── ports.go             # Semua interface (repository, publisher, dll)
│
├── usecase/                 # Orchestrator — hanya bergantung pada domain/ports
│   ├── create_{entity}.go   # Satu file per use case
│   └── ...
│
├── adapter/
│   ├── http/                # Driving adapter
│   │   └── handler.go
│   ├── db/                  # Driven adapter — implementasi repository port
│   │   └── repository.go
│   └── event/               # Driven adapter — consumer event dari luar
│       └── consumer.go
│
├── manifest.go              # Registrasi modul ke framework
├── bootstrap.go             # Wiring DI: bind port ke adapter konkret
└── migrations/
    └── 001_create_{name}.sql
```

**`bootstrap.go`** adalah satu-satunya tempat di mana domain port di-bind
ke implementasi konkret. Tidak ada wiring DI di tempat lain.

```go
func (m *Module) Bootstrap(ctx context.Context, app *core.App) error {
    // Ambil driven adapters dari framework
    db     := app.DB()
    bus    := app.EventBus()
    store  := app.Storage()
    metric := app.Metrics()

    // Buat implementasi port
    repo := db_adapter.NewSuratMasukRepo(db)
    pub  := event_adapter.NewPublisher(bus)

    // Inject ke use case
    createUC := usecase.NewCreateSuratMasuk(repo, pub, metric)

    // Daftarkan handler ke gateway
    app.Router().POST("/surat-masuk", http_adapter.NewHandler(createUC).Create)
    return nil
}
```

---

## 2. Struktur monorepo

```
pamong/
├── core/                          # Framework core — ubah hanya via ADR
│   ├── domain/                    # Engine: registry, schema, entity, hook
│   ├── workflow/                  # State machine, SLA, guard DSL, definition store (DB)
│   ├── strategy/                  # Strategy registry: daftar varian ber-key per titik
│   ├── rules/                     # Tiered constraint, versioning
│   ├── permission/                # RBAC+ABAC, hierarki OPD, delegasi
│   ├── config/                    # Tenant config ber-scope + resolver (paling spesifik menang)
│   ├── customization/             # Tenant customization layer (custom field, label, override)
│   ├── audit/                     # Immutable trail, hash chain, diff
│   ├── scheduler/                 # Cron, job queue, deadline-aware
│   ├── notification/              # Channel abstraction
│   └── fiscal/                    # Periode fiskal, status open/soft/hard-closed, enforcement Lockable
│
├── port/                          # Port (interface) lintas modul — READ-ONLY dari modul
│   ├── eventbus.go                # EventPublisher, EventSubscriber
│   ├── storage.go                 # StoragePort
│   ├── metrics.go                 # MetricsPort
│   ├── messaging.go               # MessagingPort (notifikasi async)
│   └── repository.go             # Base repository generics
│
├── infra/                         # Driven adapter implementasi port
│   ├── db/                        # Postgres adapter, query builder
│   ├── eventbus/                  # NATS / Redis Streams driver
│   ├── storage/                   # MinIO / S3-compat driver
│   ├── cache/                     # Redis cache adapter
│   ├── messaging/                 # WhatsApp, email, push adapter
│   └── observability/             # OTEL, Prometheus, Loki adapter
│
├── gateway/                       # Driving adapter: HTTP API
│   ├── middleware/                # Auth, rate limit, tenant resolver, CORS
│   ├── router/                    # Route aggregator dari semua modul
│   └── context.go                 # gateway.Context — carrier auth+tenant+trace
│
├── identity/                      # Modul user sentral (bukan tenant-local)
│   ├── domain/
│   ├── usecase/
│   ├── adapter/
│   └── sync/                      # Sinkronisasi user ke tenant (clone engine)
│
├── tenantrole/                    # Role tenant (Lapisan 2) — master data + resolusi, di tenant DB
├── delegation/                    # Delegasi/PLT intra-tenant (Lapisan 3) — subset permission berwaktu
│
├── modules/                       # Modul bisnis pluggable
│   └── surat_masuk/               # Modul referensi — baca sebelum buat modul baru
│
├── cmd/                           # Entry point binary
│   └── server/main.go             # Satu-satunya tempat modul dipasang (app.Register)
│
├── ui/                            # Admin web (Frappe UI + Go adapter)
│   ├── src/
│   └── adapter/
│
├── tools/
│   ├── pamongctl/                 # CLI: scaffold, generate, lint, migrate
│   └── linter/                    # Custom Go analyzer
│
├── testkit/                       # Mock, fixture, helper testing
│
├── config/                        # Konfigurasi & konvensi (lihat bagian Konfigurasi)
│   ├── default.yaml
│   └── schema.go                  # Config struct + validation
│
├── .agents/                       # Customizations Antigravity (rules, skills, hooks)
└── docs/
    ├── adr/                       # Architecture Decision Records
    ├── architecture/              # Spesifikasi arsitektur mendalam (pecahan CLAUDE.md)
    └── contracts/                 # API contract & event schema
```

---

## 3. Konfigurasi & konvensi

### Format dan lokasi

Konfigurasi menggunakan YAML. Urutan precedence (tinggi ke rendah):

```
1. Environment variable          GOV_DB_HOST=...
2. File config lokal             config/local.yaml   (tidak di-commit)
3. File config environment       config/{env}.yaml   (staging.yaml, prod.yaml)
4. Default                       config/default.yaml (di-commit, nilai aman)
```

### Konvensi environment variable

Semua env var framework diawali prefix `GOV_`. Format: `GOV_{SECTION}_{KEY}`.

```bash
GOV_ENV=production
GOV_TENANT_ID=pemkot-surabaya         # hanya single-tenant / CLI; di server multi-tenant
                                      # tenant berasal dari request, bukan config (ADR-004)

# Default/SHARED koneksi tenant DB (ADR-004). BUKAN "satu tenant DB": host & nama DB
# per-tenant berasal dari id.tenant_registry saat runtime. Di sini hanya kredensial +
# pool bersama + host default Tier 1. GOV_DB_NAME cuma fallback single-tenant/dev.
GOV_DB_HOST=localhost                 # host default Tier 1 (shared); per-tenant dari registry
GOV_DB_PORT=5432
GOV_DB_NAME=pamong                    # fallback single-tenant/dev; per-tenant dari registry
GOV_DB_USER=govapp
GOV_DB_PASSWORD=...
GOV_DB_POOL_MAX=25
GOV_DB_POOL_IDLE=5

# Identity DB (sentral — koneksi PENUH; registry tenant hidup di sini, dibaca saat bootstrap)
GOV_IDENTITY_DB_HOST=...
GOV_IDENTITY_DB_PORT=5432
GOV_IDENTITY_DB_NAME=gov_identity
GOV_IDENTITY_DB_USER=...
GOV_IDENTITY_DB_PASSWORD=...
GOV_IDENTITY_DB_POOL_MAX=10
GOV_IDENTITY_DB_POOL_IDLE=2

# Provisioning tenant DB (ADR-006) — kredensial ADMIN ber-CREATEDB, TERPISAH dari GOV_DB_*
# (runtime, least-privilege). Dipakai HANYA oleh `pamongctl tenant provision`: connect ke
# GOV_PROVISION_DB_MAINTENANCE pada host target lalu CREATE DATABASE ... OWNER <GOV_DB_USER>.
# Host target & port dari registry + GOV_DB_PORT. Kosongkan jika tidak melakukan provisioning.
GOV_PROVISION_DB_USER=...             # role ber-CREATEDB
GOV_PROVISION_DB_PASSWORD=...
GOV_PROVISION_DB_MAINTENANCE=postgres # DB tempat connect saat CREATE DATABASE

# Event bus
GOV_EVENTBUS_DRIVER=nats             # nats | redis | memory (testing only)
GOV_EVENTBUS_URL=nats://localhost:4222
GOV_EVENTBUS_STREAM=pamong

# Storage
GOV_STORAGE_DRIVER=minio             # minio | s3 | local (testing only)
GOV_STORAGE_ENDPOINT=http://minio:9000
GOV_STORAGE_BUCKET=pamong
GOV_STORAGE_ACCESS_KEY=...
GOV_STORAGE_SECRET_KEY=...

# Crypto / KMS (ADR-009/010) — enkripsi field selektif. Driver ber-registry (pluggable).
GOV_CRYPTO_KMS_DRIVER=static         # static (pilihan PRODUKSI Tier 1/2, KMS-alike bawaan) |
                                     # local (dev/test, DITOLAK di luar development) |
                                     # vault | aws-kms | gcp-kms | bssn ...
                                     # default.yaml membiarkannya KOSONG = belum dipilih:
                                     # boot tetap jalan, penolakan terjadi saat kripto dipakai
GOV_CRYPTO_KMS_ENDPOINT=...          # untuk driver eksternal (vault/aws-kms/...)
# Driver `static`: master KEK dari secret (JANGAN commit; JANGAN di default.yaml). Ber-versi
# untuk rotasi. DEK ter-wrap disimpan sentral di id.data_keys.
GOV_CRYPTO_MASTER_KEY=...            # base64 32-byte; atau via file/secret manager
# GOV_CRYPTO_MASTER_KEY_V2=...       # versi berikutnya saat rotasi (V1 tetap utk unwrap lama;
#                                    # versi tertinggi yang terisi = versi aktif)
GOV_CRYPTO_DEK_CACHE_TTL=5m          # umur DEK ter-decrypt di cache in-process (0 = 5m)
# Custody KEK ditetapkan per-tenant (key_custody: platform|tenant) di id.tenant_registry,
# BUKAN env global — lihat ADR-010. Mode `tenant` belum punya driver (PR-3.8.8): tenant
# ber-custody 'tenant' DITOLAK, tidak jatuh ke platform.

# Cache
GOV_CACHE_DRIVER=redis               # redis | memory
GOV_CACHE_URL=redis://localhost:6379
GOV_CACHE_TTL_DEFAULT=300            # detik

# Observability
GOV_OTEL_ENDPOINT=http://otel-collector:4317
GOV_METRICS_ENABLED=true
GOV_TRACING_ENABLED=true
GOV_LOG_LEVEL=info                   # debug | info | warn | error
GOV_LOG_FORMAT=json                  # json | text (text hanya untuk dev)

# Auth
# Token SSO EKSTERNAL (verifikasi token dari IdP lain).
GOV_AUTH_JWKS_URL=https://sso.gov.example/jwks
GOV_AUTH_ISSUER=https://sso.gov.example
GOV_AUTH_AUDIENCE=pamong
# Token INTERNAL (diterbitkan & diverifikasi Pamong sendiri, HS256; ADR-007).
GOV_AUTH_TOKEN_SECRET=...            # kunci HMAC; wajib & ≥32 karakter di production
GOV_AUTH_TOKEN_TTL=3600              # umur token internal (detik); 0 = default 1 jam
# Pagar ukuran token (ADR-020): token di atas ambang DITOLAK saat login — bukan diterbitkan lalu
# ditolak proxy (login 200, lalu SEMUA request 400 tanpa jejak di log aplikasi). 0/kosong =
# default aman 6144 byte, di bawah batas header nginx 8 KiB. Naikkan hanya bila proxy di depan
# memang lebih longgar (ALB 16 KiB). Tak ada nilai yang mematikan pagar; <1024 dan >65536 ditolak
# saat boot. Nilai EFEKTIF ikut di-log saat boot — env yang tak bisa di-parse (mis. "16k")
# diabaikan loader secara sengaja, jadi periksa log itu bila setelan terasa tak berpengaruh.
GOV_AUTH_TOKEN_MAX_BYTES=0

# Scheduler (ADR-023) — loop eksekusi job terjadwal. Tabel gov.scheduled_jobs/job_runs/job_locks
# hidup di DB SENTRAL, bukan tenant DB: pembacanya (Runner.RunDue) adalah loop proses-lebar tanpa
# tenant. Migrasinya karena itu lewat jalur terpisah: `pamongctl migrate --central`.
# SENGAJA tanpa flag enabled — menjalankan lebih dari satu instance aman karena lock ber-sewa.
GOV_SCHEDULER_INTERVAL=30            # detik; periode polling jadwal jatuh tempo (0 = default 30)
GOV_SCHEDULER_LOCK_TTL=300           # detik; masa sewa lock per job, HARUS > durasi job terpanjang
                                     # yang wajar (sewa habis saat job jalan = job bisa jalan ganda)

# Rate limiting
GOV_RATELIMIT_ENABLED=true
GOV_RATELIMIT_RPS=100
GOV_RATELIMIT_BURST=20
```

### Struct konfigurasi

Config tidak dibaca langsung dari env di dalam modul. Selalu lewat struct yang
di-inject oleh framework saat bootstrap.

```go
// Modul menerima config lewat parameter Bootstrap, bukan os.Getenv
func (m *Module) Bootstrap(ctx context.Context, app *core.App) error {
    cfg := app.Config()          // *config.AppConfig — sudah diparse & divalidasi
    dbCfg := app.Config().DB     // field spesifik
    // ...
}
```

Modul bisnis tidak boleh membaca environment variable sendiri.
Jika modul butuh konfigurasi tambahan, deklarasikan di manifest:

```go
Config: domain.ConfigSpec{
    Fields: []domain.ConfigField{
        {Key: "max_lampiran_mb", Type: "int", Default: "10", Required: false},
    },
},
```

Nilai akan diambil dari `GOV_MODULE_{NAMA_MODUL}_{KEY}` atau dari UI admin tenant.

---

## 4. Konvensi penamaan

### Go

| Konteks | Konvensi | Contoh |
|---|---|---|
| Package | `snake_case`, singular | `surat_masuk`, `unit_kerja` |
| Interface | `PascalCase`, tanpa prefix `I` | `Repository`, `EventPublisher` |
| Port interface | suffix `Port` jika lintas layer | `StoragePort`, `MetricsPort` |
| Use case struct | `{Verb}{Entity}` | `CreateSuratMasuk`, `ApprovePengajuan` |
| Struct domain | `PascalCase` | `SuratMasuk`, `NomorSurat` |
| Error var | `Err{Deskripsi}` | `ErrSuratTidakDitemukan` |
| Konstanta error code | `SCREAMING_SNAKE` | `ERR_PERMISSION_DENIED` |
| File use case | `{verb}_{entity}.go` | `create_surat_masuk.go` |
| File workflow seed | `{nama_alur}.yaml` | `disposisi.yaml` (baseline, di-load ke DB) |
| Strategy key | `{modul}.{titik}.{varian}` | `keuangan.persediaan.fifo` |
| Workflow template key | `{modul}.{alur}.{varian}` | `pengadaan.approval.tiga_tahap` |
| Notification template key | `{modul}.{kejadian}` | `surat_masuk.surat_selesai` |
| File template notifikasi | `notifications/{modul}.yaml` | `notifications/surat_masuk.yaml` |

### Database

**DB-per-tenant, schema-per-module.** Setiap tenant punya database sendiri (bukan schema
di DB bersama). Di dalam tenant DB, setiap modul punya schema Postgres sebagai namespace.

> **Penting:** Untuk struktur tabel fisik aktual yang berlaku saat ini (termasuk kolom `_enc` dan `_bidx`), selalu rujuk `docs/DB_SCHEMA.md` dan `docs/DB_CHANGELOG.md`.

```
Postgres instance (atau beberapa instance untuk Tier 2/3)
├── db: gov_identity              ← sentral, satu-satunya yang shared
├── db: gov_pemkot_surabaya       ← tenant, fully isolated
│   ├── schema: gov               ← tabel framework (audit, workflow, config, fiscal)
│   ├── schema: penatausahaan     ← modul
│   │   └── spms, spps, sp2ds
│   ├── schema: kepegawaian
│   │   └── pegawais, jabatans
│   └── schema: aset
│       └── asets, penyusutans
└── db: gov_pemkot_malang         ← tenant lain, DB terpisah total

# Nama tabel: {schema}.{entity_plural}
penatausahaan.spms
penatausahaan.sp2ds
kepegawaian.pegawais
kepegawaian.jabatan_histories
aset.asets

# Tabel framework
gov.tenants
gov.modules
gov.permissions
gov.audit_logs
gov.workflow_definitions
gov.workflow_instances
gov.rule_versions
gov.tenant_configs
gov.tenant_customizations
gov.fiscal_periods
gov.migration_history

# Tabel platform ber-residensi SENTRAL (ADR-023) — schema `gov` di DB sentral, BUKAN tenant DB.
# Pembacanya adalah loop scheduler proses-lebar yang tak berada di dalam tenant mana pun.
gov.scheduled_jobs
gov.job_runs
gov.job_locks

# Tabel identity sentral (DB terpisah: gov_identity)
id.persons
id.employments
id.credentials
id.central_roles
id.central_role_assignments
id.tenant_assignments
id.tenant_registry
```

**No-cross-schema-join rule:** modul tidak boleh JOIN tabel dari schema modul lain.
Butuh data modul lain → lewat port. Linter enforce dari nama schema di query.

### Event

Format nama event: `{modul}.{entity}.{kejadian_past_tense}`

```
surat_masuk.surat.diterima
surat_masuk.disposisi.dibuat
keuangan.spm.diterbitkan
keuangan.sp2d.dicairkan
kepegawaian.pegawai.dimutasi
identity.user.dibuat
identity.user.ditugaskan_ke_tenant
```

### Permission

Format: `{modul}:{entity}:{aksi}` — menggunakan titik dua sebagai pemisah
untuk membedakan dari nama event.

```
surat_masuk:surat:buat
surat_masuk:surat:baca
surat_masuk:surat:disposisi
keuangan:spm:terbitkan
keuangan:anggaran:ubah
kepegawaian:pegawai:mutasi
```

Permission dikelompokkan dalam `PermissionGroup` di manifest untuk kemudahan
assignment ke role:

```go
Permissions: domain.PermissionManifest{
    Groups: []domain.PermissionGroup{
        {
            Name:  "operator_surat",
            Label: "Operator Surat Masuk",
            Permissions: []domain.PermissionDef{
                {Name: "surat_masuk:surat:buat",  Label: "Buat surat masuk"},
                {Name: "surat_masuk:surat:baca",  Label: "Lihat surat masuk"},
            },
        },
        {
            Name:  "pimpinan_surat",
            Label: "Pimpinan (disposisi)",
            Permissions: []domain.PermissionDef{
                {Name: "surat_masuk:surat:baca",      Label: "Lihat surat masuk"},
                {Name: "surat_masuk:surat:disposisi", Label: "Buat disposisi"},
            },
        },
    },

    // Permission yang bisa diekspor untuk dipakai modul lain
    Exports: []string{
        "surat_masuk:surat:baca",  // modul lain bisa cek apakah user bisa baca surat
    },

    // Permission dari modul lain yang diimport
    Imports: []domain.PermissionImport{
        {From: "kepegawaian", Permission: "kepegawaian:jabatan:baca"},
    },
},
```

**Export/import permission antar modul:**
- Permission yang di-`Exports` dapat dirujuk oleh modul lain dalam guard workflow
  atau logic mereka, tanpa import Go package modul asal
- Permission yang di-`Imports` didaftarkan ke permission engine saat bootstrap,
  sehingga modul bisa check permission modul lain lewat `ctx.RequirePermission()`
- Linter akan reject jika modul menggunakan permission string dari modul lain
  yang tidak terdaftar di bagian `Imports`
