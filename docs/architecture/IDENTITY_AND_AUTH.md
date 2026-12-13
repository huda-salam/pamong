# Arsitektur Identity, Role, Persona & Auth Flow

Dokumen ini memuat spesifikasi arsitektur identitas sentral, pemisahan person/employment/persona, model role dua lapisan, alur login (employee sentral, employee daerah, citizen publik), kontrak JWT, event sinkronisasi clone, serta aturan pengembangan modul bisnis terkait identity. Dimigrasikan utuh dari `CLAUDE.md` §5.

> **Catatan Skema Aktual:** Skema SQL konseptual di bawah menggambarkan relasi logis domain identity. Di implementasi aktual (sejak PR-3.8.5a & PR-3.8.6, ADR-009/017), kolom berklasifikasi `personal_id` (`nik`, `nip`, `no_hp`, `email`, `cred_value`) disimpan terenkripsi dalam pasangan kolom `{field}_enc` + `{field}_bidx` (blind index). Selalu rujuk **`docs/DB_SCHEMA.md`** sebelum menyentuh query atau migrasi.

---

## Prinsip dasar

User (NIP/NIK) adalah entitas sentral yang tidak dimiliki oleh satu tenant.
Identity DB berdiri sendiri, terpisah dari semua tenant DB.

```
┌──────────────────────────────────────────────────────┐
│              Identity DB (sentral)                    │
│  id.persons · id.employments · id.credentials      │
│  id.central_roles · id.tenant_assignments           │
└────────────────────┬─────────────────────────────────┘
                     │  sync via event / clone engine
          ┌──────────┴──────────┐
    ┌─────▼──────┐        ┌─────▼──────┐
    │  Tenant A  │        │  Tenant B  │
    │  (Pemprov) │        │  (Pemkot)  │
    │ gov.user_profiles │        │ gov.user_profiles │
    │ gov.tenant_roles │        │ gov.tenant_roles │
    └────────────┘        └────────────┘
```

---

## Konsep inti: person, employment, persona

Identitas dimodelkan dalam tiga lapis yang harus dibedakan dengan tegas:

**Person** — satu manusia, satu baris `id.persons`. Anchor identitas adalah NIK,
karena setiap warga negara memiliki NIK. Ini adalah akar dari semua identitas.

**Employment** — relasi kepegawaian, OPSIONAL. Tidak semua person adalah pegawai.
- ASN → punya NIP (employment dengan `status = 'asn'`)
- Non-ASN (kontrak/PPPK) → tanpa NIP (employment dengan `status = 'non_asn'`)
- Masyarakat tanpa kepegawaian → tidak punya record employment sama sekali

**Persona / konteks akses** — bagaimana person mengakses sistem pada satu sesi:
- `citizen` — **selalu tersedia untuk semua person**. Setiap orang adalah masyarakat.
- `employee` — tersedia jika person punya employment aktif + tenant assignment.

**Prinsip kunci: ASN juga masyarakat.** Seorang ASN adalah person yang memiliki
employment, tapi tetap memiliki persona `citizen`. Person yang sama bisa:
- Login ke portal publik sebagai warga (persona `citizen`) menggunakan NIK/email/no HP
- Login ke sistem internal sebagai ASN (persona `employee`) menggunakan NIP

Keduanya menunjuk ke `id.persons` yang sama. Tidak ada duplikasi identitas.

### Credential & jalur login

Satu person bisa punya beberapa credential. Semua resolve ke person yang sama.

| Credential | Dipakai untuk persona | Keterangan |
|---|---|---|
| NIP | `employee` (internal) | Hanya person dengan employment ASN |
| NIK | `citizen` (publik) atau `employee` (non-ASN internal) | Anchor identitas |
| Email | `citizen` (publik) | Verifikasi OTP/password |
| No HP | `citizen` (publik) | Verifikasi OTP |

**Penentuan persona ditentukan oleh portal/jalur masuk, bukan oleh tipe orang:**
- Portal publik → selalu menghasilkan persona `citizen`, untuk siapapun
- Portal internal → menghasilkan persona `employee`, hanya jika person punya
  employment aktif dan tenant assignment. Jika tidak, akses ditolak.

Tidak ada lagi konsep `user_type` pada level person. Yang ada adalah employment
(opsional) dan persona (ditentukan saat login).

---

## Model role — dua lapisan

Role dipisah tegas antara **sentral** (disimpan di identity DB) dan **tenant**
(disimpan di tenant DB). Keduanya tidak saling tahu secara langsung, komunikasi
lewat event dan token claim. (Lihat juga ADR-019 & ADR-021 mengenai provenance lapisan role dan containment wewenang.)

### Lapisan 1 — Role sentral (identity DB)

Dikelola oleh admin platform / kementerian. Ada dua sub-tipe:

**Global role** — berlaku di semua tenant tanpa terkecuali:
```
super_admin          — akses penuh seluruh sistem dan semua tenant
platform_helpdesk    — read-only lintas semua tenant untuk support
platform_auditor     — akses audit log lintas tenant
```

**Scoped role** — berlaku hanya di tenant yang di-scope-kan, diassign bersama
`tenant_scope` (bisa satu tenant, bisa array, bisa wildcard per provinsi):
```
regional_helpdesk    — helpdesk kementerian untuk Jatim saja
regional_supervisor  — supervisor yang bisa monitor beberapa kab/kota
```

### Lapisan 2 — Role tenant (tenant DB)

Dikelola oleh admin tenant (Sekda, BKD, dll). Hanya berlaku di dalam tenant tersebut.
Tidak dikenal di luar tenant. Nama role bebas sesuai kebutuhan OPD, tapi mengikuti
konvensi `snake_case`:
```
bendahara_pengeluaran
ppk_opd
verifikator_keuangan
operator_surat
pimpinan_opd
admin_kepegawaian
```

### Kombinasi sentral + tenant

Seorang user bisa punya role sentral **dan** role tenant secara bersamaan.
Contoh: helpdesk kementerian yang scoped ke Jatim, sekaligus ditetapkan sebagai
verifikator di Pemkot Surabaya.

Aturan prioritas saat konflik permission:
- Role sentral **global** selalu menang atas role apapun
- Role sentral **scoped** setara dengan role tenant di tenant yang di-scope
- Jika ada konflik antar role tenant, permission yang lebih permisif yang berlaku
  (union, bukan intersection) — kecuali permission yang di-mark `strict: true` (ADR-014)

---

## Skema konseptual database identity (schema `id`, DB terpisah)

*(Rujuk `docs/DB_SCHEMA.md` untuk DDL fisik terkini ber-enkripsi `_enc`/`_bidx`.)*

```sql
-- Master identitas — satu baris per manusia, anchor di NIK
CREATE TABLE id.persons (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    nik          VARCHAR(16) UNIQUE NOT NULL,  -- anchor global (fisik: nik_enc + nik_bidx)
    nama_lengkap VARCHAR(255) NOT NULL,
    tgl_lahir    DATE,
    no_hp        VARCHAR(15),                  -- fisik: no_hp_enc + no_hp_bidx
    email        VARCHAR(255),                 -- fisik: email_enc + email_bidx
    is_active    BOOLEAN NOT NULL DEFAULT true,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Employment — relasi kepegawaian, opsional, bisa lebih dari satu sepanjang waktu
CREATE TABLE id.employments (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    person_id    UUID NOT NULL REFERENCES id.persons(id),
    status       VARCHAR(10) NOT NULL CHECK (status IN ('asn','non_asn')),
    nip          VARCHAR(18) UNIQUE,           -- wajib jika status = 'asn', NULL jika non_asn (fisik: nip_enc + nip_bidx)
    instansi_asal VARCHAR(255),                -- instansi induk pegawai
    is_active    BOOLEAN NOT NULL DEFAULT true,
    valid_from   TIMESTAMPTZ NOT NULL DEFAULT now(),
    valid_until  TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((status = 'asn' AND nip IS NOT NULL) OR (status = 'non_asn' AND nip IS NULL))
);

-- Credential login — banyak per person, semua resolve ke person yang sama
CREATE TABLE id.credentials (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    person_id    UUID NOT NULL REFERENCES id.persons(id),
    cred_type    VARCHAR(20) NOT NULL,         -- 'nip','nik','email','no_hp','oauth'
    cred_value   VARCHAR(255) NOT NULL,        -- identifier (fisik: cred_value_enc + cred_value_bidx)
    secret_hash  VARCHAR(255),                -- bcrypt hash, NULL jika SSO/OTP-only
    is_primary   BOOLEAN NOT NULL DEFAULT false,
    last_used_at TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (cred_type, cred_value)
);

-- Role sentral — global dan scoped
CREATE TABLE id.central_roles (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name         VARCHAR(100) UNIQUE NOT NULL, -- 'super_admin', 'regional_helpdesk'
    label        VARCHAR(255) NOT NULL,
    scope_type   VARCHAR(10) NOT NULL CHECK (scope_type IN ('global','scoped')),
    description  TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Grant role sentral -> permission (join table; bentuk RBAC kanonik, pola yang ditiru
-- tenant role & manifest). Hanya menyimpan string permission ({modul}:{entity}:{aksi});
-- DEFINISI permission tetap di manifest modul (kode), bukan di sini (PR-2.3.2).
CREATE TABLE id.central_role_permissions (
    role_id    UUID NOT NULL REFERENCES id.central_roles(id) ON DELETE CASCADE,
    permission VARCHAR(150) NOT NULL,
    PRIMARY KEY (role_id, permission)
);

-- Assignment role sentral ke person
CREATE TABLE id.central_role_assignments (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    person_id       UUID NOT NULL REFERENCES id.persons(id),
    role_id         UUID NOT NULL REFERENCES id.central_roles(id),
    -- untuk scoped role: array tenant_id yang berlaku. OTORITAS global vs scoped adalah
    -- central_roles.scope_type, BUKAN kekosongan kolom ini: role scoped dgn tenant_scope
    -- kosong → tak berlaku di mana pun (resolver fail-closed, cegah eskalasi). SENGAJA tanpa
    -- FK ke tenant_registry: agar token region (mis. 'prov:jatim') bisa masuk kelak untuk
    -- wildcard provinsi tanpa ubah skema (ditunda; lihat CentralRoleAssignment.AppliesTo).
    tenant_scope    VARCHAR(100)[],
    assigned_by     UUID NOT NULL REFERENCES id.persons(id),
    valid_from      TIMESTAMPTZ NOT NULL DEFAULT now(),
    valid_until     TIMESTAMPTZ,              -- NULL = permanen
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Assignment employment ke tenant (persona employee). Citizen TIDAK perlu baris ini.
-- Cross-tenant: satu employment ditugaskan ke tenant berbeda dari instansi asalnya.
CREATE TABLE id.tenant_assignments (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    employment_id   UUID NOT NULL REFERENCES id.employments(id),
    tenant_id       VARCHAR(100) NOT NULL,
    is_home_tenant  BOOLEAN NOT NULL DEFAULT true,   -- false = penugasan cross-tenant
    assigned_by     UUID NOT NULL REFERENCES id.persons(id),
    -- assigned_by wajib punya permission identity:assignment:cross_tenant
    -- jika is_home_tenant = false (contoh: PJ Bupati dari Pemprov)
    valid_from      TIMESTAMPTZ NOT NULL DEFAULT now(),
    valid_until     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (employment_id, tenant_id, valid_from)
);
```

Catatan penting: tenant assignment menempel pada **employment**, bukan langsung pada
person. Persona `citizen` tidak memerlukan tenant assignment — akses publik tersedia
untuk semua person tanpa kaitan tenant. Hanya persona `employee` yang butuh assignment.

## Skema konseptual tabel clone di tenant DB (schema `gov`)

*(Rujuk `docs/DB_SCHEMA.md` untuk DDL fisik terkini ber-enkripsi `_enc`/`_bidx`.)*

```sql
-- Clone read-only dari id.persons + employment, di-sync via event.
-- Hanya person dengan persona employee (punya tenant assignment) yang di-clone ke sini.
CREATE TABLE gov.user_profiles (
    id                UUID PRIMARY KEY,   -- sama persis dengan id.persons.id
    person_id         UUID NOT NULL,      -- = id (eksplisit untuk kejelasan)
    employment_status VARCHAR(10) NOT NULL, -- 'asn' | 'non_asn'
    nip               VARCHAR(18),        -- fisik: nip_enc + nip_bidx (PR-3.8.5a)
    nik               VARCHAR(16) NOT NULL, -- fisik: nik_enc + nik_bidx (PR-3.8.5a)
    nama_lengkap      VARCHAR(255) NOT NULL,
    assignment_id     UUID NOT NULL,      -- referensi ke id.tenant_assignments
    is_cross_tenant   BOOLEAN NOT NULL DEFAULT false,
    synced_at         TIMESTAMPTZ NOT NULL,
    -- Kolom tambahan spesifik tenant — boleh ditambah modul kepegawaian
    jabatan_lokal     VARCHAR(255),
    unit_kerja_id     UUID
    -- JANGAN tambah kolom credential atau password di sini
);

-- Role tenant — dikelola admin tenant, tidak ada di identity DB
CREATE TABLE gov.tenant_roles (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name        VARCHAR(100) NOT NULL,   -- 'bendahara_pengeluaran', 'ppk_opd'
    label       VARCHAR(255) NOT NULL,
    description TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (name)
);

-- Assignment role tenant ke user (hanya berlaku di tenant ini)
CREATE TABLE gov.user_role_assignments (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES gov.user_profiles(id),
    role_id       UUID NOT NULL REFERENCES gov.tenant_roles(id),
    unit_kerja_id UUID,                  -- scope ke unit kerja tertentu, NULL = seluruh tenant
    assigned_by   UUID NOT NULL,
    valid_from    TIMESTAMPTZ NOT NULL DEFAULT now(),
    valid_until   TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

---

## Auth flow & login

Persona ditentukan oleh portal tempat login, bukan oleh tipe orang.
Satu person yang sama bisa melewati alur internal maupun publik.

### Alur 1 — Persona employee, user sentral / kementerian

```
[Login via portal sentral atau via app — menggunakan NIP]
        │
        ▼
[Identity service: verifikasi credential → resolve person + employment]
        │
        ▼
[Cek central_role_assignments person ini]
   Issue token sementara berisi: person_id, persona=employee,
   central_roles[] (global), scoped_roles[] + tenant_scope[]
        │
        ├── Via portal sentral:
        │       Tampilkan tenant dalam scope → pilih tenant → pilih app/modul
        │       (atau urutan dibalik: pilih app dulu, lalu tenant)
        │       → Issue scoped token dengan tenant_id
        │
        └── Via app/modul langsung:
                Tampilkan tenant dalam scope → pilih tenant
                → Issue scoped token dengan tenant_id
```

### Alur 2 — Persona employee, user daerah (ASN / non-ASN)

```
[Login via portal tenant atau via app — NIP (ASN) atau NIK (non-ASN)]
        │
        ▼
[Identity service: verifikasi → resolve person + employment]
   Tolak jika tidak ada employment aktif (orang biasa tidak bisa masuk internal)
        │
        ▼
[Cek tenant_assignments untuk employment ini]
        │
        ├── Hanya 1 tenant → langsung issue token dengan tenant_id
        │
        └── >1 tenant (ada cross-tenant assignment, mis. PJ Bupati) →
                Tampilkan daftar tenant → pilih → issue scoped token
        │
        ▼
[Token: person_id, persona=employee, tenant_id, tenant_roles[],
        scoped_central_roles[]]
        │
        ▼
[Tampilkan daftar app/modul yang diizinkan di tenant tersebut]
```

### Alur 3 — Persona citizen (portal publik, untuk SIAPAPUN termasuk ASN)

```
[Portal publik — TERPISAH dari sistem internal]
        │
        ▼
[Login dengan NIK / no HP / email]
   Berlaku untuk semua person, termasuk ASN yang sedang mengakses
   sebagai warga (bukan dalam kapasitas kepegawaian)
        │
        ▼
[Identity service: resolve person → verifikasi OTP/password]
   TIDAK mengecek employment — persona citizen tidak butuh kepegawaian
        │
        ▼
[Token: person_id, persona=citizen — permission scope publik saja]
        │
        ▼
[Modul publik — berinteraksi ke modul internal via service port]
   Tidak ada akses langsung ke DB internal.
   Interaksi lewat API yang di-expose modul internal sebagai port publik.
```

Penting: persona `citizen` adalah konteks akses, bukan tipe orang. ASN yang login
ke portal publik mendapat token `persona=citizen` dan diperlakukan sebagai warga —
tanpa role kepegawaiannya. Pemisahan ini mencegah kebocoran wewenang internal
ke ranah layanan publik.

### Struktur JWT token

```json
{
  "sub": "uuid-person-id",
  "persona": "employee",                 // "employee" | "citizen"
  "employment_status": "asn",            // null jika persona = citizen
  "tenant_id": "pemkot-surabaya",        // null jika persona citizen atau belum pilih tenant
  "central_roles": ["platform_helpdesk"],
  "tenant_roles": ["verifikator_keuangan", "operator_surat"],
  "tenant_scope": ["pemkot-surabaya"],   // untuk scoped central role
  "is_cross_tenant": false,
  "iat": 1700000000,
  "exp": 1700003600,
  "jti": "uuid-token-id"                 // untuk revocation
}
```

Token tidak memuat password, NIK lengkap, atau data sensitif lain (ADR-018, ADR-020).
Modul bisnis membaca claim dari `gateway.Context`, tidak pernah decode token sendiri.

---

## Event sinkronisasi identity

```
identity.person.dibuat              → master person baru di identity DB
identity.person.diperbarui          → update gov.user_profiles di semua tenant aktif
identity.employment.dibuat          → person ini kini punya kepegawaian
identity.employment.ditugaskan      → buat gov.user_profiles di tenant tujuan
identity.employment.dicabut         → nonaktifkan gov.user_profiles di tenant
identity.central_role.diassign      → update token claim pada next login
identity.central_role.dicabut       → revoke token aktif person tersebut
```

Event sinkronisasi diproses oleh `identity/sync/` engine, bukan oleh modul bisnis.
Modul bisnis hanya subscribe event yang relevan untuk domainnya sendiri (misalnya
modul kepegawaian subscribe `identity.person.diperbarui` untuk update data jabatan).
Payload event tidak boleh membawa `personal_id` mentah (ADR-018: clone menarik dari `CloneSource`).

---

## Port yang disediakan framework untuk modul bisnis

```go
// Modul bisnis mengakses data user lewat port ini — tidak boleh query gov.user_profiles langsung
type UserResolver interface {
    ResolveByID(ctx context.Context, personID uuid.UUID) (*UserProfile, error)
    ResolveByNIP(ctx context.Context, nip string) (*UserProfile, error)
    ResolveByNIK(ctx context.Context, nik string) (*UserProfile, error)
    IsCrossTenant(ctx context.Context, personID uuid.UUID) (bool, error)
    HasCentralRole(ctx context.Context, personID uuid.UUID, role string) (bool, error)
}

// Untuk cek role/permission di use case — biasanya cukup lewat gateway.Context
type AuthContext interface {
    PersonID() uuid.UUID
    Persona() string                           // "employee" | "citizen"
    EmploymentStatus() string                  // "asn" | "non_asn" | "" (citizen)
    TenantID() string                          // "" jika persona citizen
    HasRole(role string) bool                  // cek tenant role ATAU central role
    HasCentralRole(role string) bool           // cek central role saja
    RequirePermission(perm string) error
    IsCitizen() bool                           // shortcut: Persona() == "citizen"
    IsCrossTenant() bool
}
```

---

## Aturan pengembangan terkait identity

- Modul bisnis **tidak boleh** query tabel di identity DB (schema `id.`) langsung
- Modul bisnis **tidak boleh** query `gov.user_profiles` langsung — gunakan `UserResolver` port
- Modul bisnis **tidak boleh** decode JWT sendiri — gunakan `gateway.Context`
- Modul bisnis **tidak boleh** mengasumsikan persona tertentu — selalu cek `IsCitizen()`
  bila modul melayani baik internal maupun publik
- Perubahan data inti person (NIK, nama) atau employment (NIP) hanya boleh oleh modul `identity/`
- Penambahan role tenant dilakukan lewat UI admin tenant — bukan lewat migration modul bisnis
- Role sentral baru hanya bisa ditambah admin platform lewat UI admin sentral atau migration `identity/`
- Modul publik yang butuh data internal **wajib** lewat service port yang di-expose modul internal,
  tidak boleh akses lintas-DB atau lintas-modul langsung
- **Atribut identitas pada dokumen di-snapshot saat pembuatan, bukan dibaca live.** Modul yang
  menyalin nama/jabatan/NIP ke dokumen bisnis (surat, SPM, dst) wajib menyimpan nilainya saat
  dokumen dibuat — bukan join/baca ke `gov.user_profiles` saat ditampilkan. Perubahan identitas
  (mis. penambahan gelar D3→S1→S2) **tidak retroaktif**: dokumen lama tetap memakai nama saat itu.
  `gov.user_profiles` adalah clone *hidup* (selalu nilai terbaru) untuk "siapa user ini sekarang",
  bukan sumber untuk dokumen historis.
- **Perubahan nama/identitas mengalir satu arah: identity → event → clone.** Nama person adalah
  data inti identity; perubahannya (termasuk gelar yang berasal dari kepegawaian) hanya boleh lewat
  use case identity yang ber-permission & ter-audit, lalu menerbitkan `identity.person.diperbarui`
  yang disinkronkan ke clone tenant. Modul kepegawaian **memicu** lewat command/event, tidak menulis
  nama langsung.
- Linter akan reject jika ada import package `identity/` dari modul bisnis manapun
  (akses hanya lewat port dan event)
