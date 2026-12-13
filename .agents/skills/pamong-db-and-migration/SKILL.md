---
name: pamong-db-and-migration
description: >-
  Prosedur wajib perubahan struktur database di Pamong Framework: aturan migrasi append-only (up & down), residensi tabel (Identity DB vs Central DB vs Tenant DB), enkripsi field & blind index (_enc + _bidx), DDL ensure-schema-on-write, serta kewajiban pembaruan docs/DB_SCHEMA.md dan docs/DB_CHANGELOG.md. Gunakan skill ini setiap kali menyentuh SQL, DDL, migrasi, atau repository.
---

# Perubahan Struktur Database & Migrasi

Baca `docs/DB_SCHEMA.md` dan `docs/DB_CHANGELOG.md` **sebelum** menulis satu baris DDL atau migrasi.

---

## 1. Apa Saja yang Dihitung Sebagai "Perubahan Struktur DB"

Semua perubahan di bawah ini **wajib** diikuti pembaruan `docs/DB_CHANGELOG.md` + `docs/DB_SCHEMA.md` pada PR yang sama:
1. File migrasi `.sql` di `identity/migrations/`, `core/*/migrations/`, atau `modules/*/migrations/`.
2. DDL *ensure-schema-on-write* di kode Go (mis. konstanta `CREATE TABLE IF NOT EXISTS ...` / `ALTER TABLE ... ADD COLUMN IF NOT EXISTS` yang dijalankan via `db.EnsureSchemaLocked` / `SchemaMemo`).
3. Perubahan generator DDL (`infra/db/ddl.go`).
4. Perubahan index, `UNIQUE`, `CHECK`, foreign key, atau `DEFAULT` — bukan hanya penambahan tabel/kolom.
5. Perubahan **cara/jalur** skema diterapkan (mis. runner `pamongctl migrate`, `--central`, provisioning).

---

## 2. Residensi Database — Pastikan Tabel Berada di DB yang Tepat

| Database & Schema | Isi & Pembaca | Jalur Migrasi |
|---|---|---|
| **Identity DB** (`id.*`) | Master identitas sentral (`persons`, `employments`, `credentials`, `central_roles`, `tenant_assignments`, `tenant_registry`, `data_keys`, `revoked_tokens`, `audit_logs` sentral). | `identity/migrations/` |
| **Central Platform DB** (`gov.*` di DB sentral, ADR-005 & ADR-023) | Data referensi `ResidencyCentral` dan tabel proses-lebar tanpa konteks tenant (`gov.scheduled_jobs`, `gov.job_runs`, `gov.job_locks`). | `pamongctl migrate --central` |
| **Tenant DB** (`gov.*` & `{modul}.*` per DB pemda) | Tabel framework per-tenant (`gov.user_profiles`, `gov.tenant_roles`, `gov.delegations`, `gov.audit_logs`, `gov.workflow_*`, `gov.notification_*`, `gov.tenant_configs`, `gov.idempotency_keys`, `gov.sequences`, `gov.outbox_events`) dan tabel bisnis `{modul}.{entity_plural}`. | `pamongctl migrate` per-tenant / DDL modul |

**Larangan keras:**
- Tidak boleh ada `JOIN` atau foreign key lintas schema modul bisnis (`no-cross-schema-join`), dan tidak mungkin ada FK lintas database (antara `gov.*` tenant dengan `id.*` sentral).
- Jangan pernah menambahkan kolom password/secret/credential ke tabel clone `gov.user_profiles` di tenant DB.

---

## 3. Aturan Penulisan DDL & Migrasi

1. **Append-only:** Jangan pernah mengedit file migrasi yang sudah pernah di-commit. Selalu buat nomor urut baru.
2. **Pasangan Up & Down Wajib:** Setiap migrasi naik harus punya pasangan rollback (`down`) yang valid (`migration-needs-down`).
3. **Backward-Compatible:** Kode aplikasi baru harus tetap aman berjalan selama jendela rollout migrasi lintas tenant; perubahan breaking (hapus/rename kolom) membutuhkan 2 tahap rilis.
4. **Kolom Standar Entity Framework:** Entity yang memakai `SQLRepository` mengelola `id UUID PRIMARY KEY`, `version INT NOT NULL DEFAULT 1` (optimistic locking), `created_at TIMESTAMPTZ`, `updated_at TIMESTAMPTZ`, dan `deleted_at TIMESTAMPTZ` (soft delete).
5. **Klasifikasi Data Terenkripsi (ADR-009, 015, 016, 017):**
   - Field berklasifikasi `personal_id` atau `specific` **tidak boleh** punya kolom plaintext.
   - Bentuk fisiknya adalah `{field}_enc BYTEA` (ciphertext AEAD ber-AAD mengikat `(realm, purpose, key_version, row_id)`) ditambah `{field}_bidx BYTEA` (HMAC blind index, hanya bila butuh equality lookup atau constraint `UNIQUE`).
   - Kolom terenkripsi dilarang masuk daftar `EntityDef.Searchable` (`ILIKE` mustahil atas ciphertext).
6. **Concurrency pada Ensure-on-Write:** Bila komponen framework masih memakai DDL *ensure-on-write*, wajib memakai `db.EnsureSchemaLocked` / `db.SchemaMemo` (advisory lock transaksi `pg_advisory_xact_lock`), karena `CREATE SCHEMA/TABLE IF NOT EXISTS` di Postgres tidak bebas dari race condition `23505` pada katalog sistem.

---

## 4. Prosedur Pembaruan `DB_CHANGELOG.md` & `DB_SCHEMA.md`

1. **Salin persis dari DDL sumber:** Jangan mengarang tipe kolom, panjang `VARCHAR`, `DEFAULT`, atau nama constraint. Salin apa adanya dari file `.sql` atau konstanta DDL Go.
2. **`docs/DB_CHANGELOG.md` (riwayat, append di paling atas):** Tambahkan entri baru mengikuti format header & penanda jalur (A/B/C) yang berlaku di kepala file — jelaskan *apa* yang berubah, *mengapa*, dan apakah *reversibel*.
3. **`docs/DB_SCHEMA.md` (keadaan akhir saat ini):** Mutakhirkan definisi tabel/index/penjelasan agar mencerminkan keadaan terbaru tanpa menumpuk cerita histori di dalamnya. Bila tabel baru sebelumnya tercatat di §7 ("tabel yang direncanakan tapi belum ada"), pindahkan dari §7 ke bagian tabel aktif.
4. **Jalankan Integration Test:** Uji terhadap Postgres test (`docker start pamong-test-pg`, lalu `PAMONG_TEST_DB_DSN="postgres://pamong:pamong@127.0.0.1:5433/pamong_test?sslmode=disable" go test -tags=integration -race -count=1 -p 1 ./...`).
