---
name: pamong-security-review
description: >-
  Prosedur adversarial security review khusus Pamong Framework berbasis docs/security/REVIEW_BACKLOG.md: isolasi multi-tenant, containment wewenang & provenance lapisan role, enkripsi field & blind index, penutupan jalur bocor samping, serta anti-oracle pada permukaan auth anonim. Gunakan skill ini sebelum commit/push pada identity, crypto, permission, gateway, atau saat diminta melakukan review keamanan.
---

# Adversarial Security Review — Pamong Framework

Saat melakukan review keamanan (terutama disarankan menggunakan subagent terpisah berkonteks bersih via `invoke_subagent` agar bebas dari bias penulis kode), periksa `docs/security/REVIEW_BACKLOG.md` terlebih dahulu:
- Item berstatus `HARDENED` / `TERTUTUP`: pastikan perubahan baru **tidak menimbulkan regresi** atas invarian yang sudah dikunci.
- Item berstatus `OPEN` / `SEBAGIAN DITUTUP`: periksa apakah kode yang disentuh beririsan dengan celah tersebut dan wajib ditutup sekarang (jangan mempromosikan kelemahan dorman menjadi permukaan serang HTTP hidup, seperti preseden brute-force login di PR-W1).

---

## Daftar Periksa 6 Vektor Utama Pamong

### 1. Isolasi Tenant & Routing Koneksi (`C1–C3`)
- Apakah `tenant_id` untuk operasi bisnis selalu berasal dari klaim token terverifikasi / `TenantResolver`, **tidak pernah** dari body/query parameter kiriman klien?
- Apakah cache atau state per-tenant di memori mengunci berdasarkan DB/pool atau `tenant_id` yang tepat dan tidak membocorkan data saat tenant berpindah DB (naik tier)?
- Apakah operasi lintas-DB (mis. `EscalationJob` atau `identity/sync`) memvalidasi kecocokan tenant sebelum membaca/menulis?

### 2. Otorisasi, Provenance Role & Containment (`B1–B9`, ADR-014, ADR-019, ADR-021)
- Apakah baris pertama setiap handler memanggil `RequirePermission` / `RequirePermissionInUnit`?
- Apakah evaluasi role mempertahankan **lapisan asal** (`LayerGlobal`, `LayerScoped`, `LayerTenant`) sehingga nama role tenant yang sama dengan nama role sentral tidak pernah mengalami eskalasi ke `LayerGlobal`?
- Pada mutasi pemberian role/delegasi/identitas: apakah ditegakkan **containment aktor → target** (aktor tenant/OPD tidak bisa memberi wewenang di luar tenant atau di luar pohon unit kerjanya)?
- Apakah permission `Strict: true` tetap tunduk pada resolusi intersection (bukan ter-bypass oleh delegasi atau union)?

### 3. Kriptografi Field, Blind Index & AAD (`H1–H7`, ADR-009/010/015/016/017)
- Apakah setiap kolom `personal_id` / `specific` menggunakan `PurposeOf` yang tepat dan mengikat **baris (`row_id`)** serta **realm kunci** (`_central` untuk tabel `id.*`, `tenant_id` untuk tabel tenant) di dalam AAD?
- Apakah konstruktor menolak `CryptoPort` nil (termasuk *typed-nil*) secara fail-fast, tidak pernah jatuh menyimpan plaintext diam-diam?
- Apakah tidak ada pencarian `ILIKE` atau eksposur blind index tanpa kunci HMAC?

### 4. Jalur Kebocoran Samping (`E2`, `H3`, ADR-009 §6, ADR-018)
Periksa ke-6 jalur samping setiap kali data `personal_id`/`specific` melewati suatu alur:
1. **Audit diff** (`gov.audit_logs` / `id.audit_logs`): apakah disegel dengan `SealAuditDiff` sebelum ditulis?
2. **Payload event** (`gov.outbox_events` / broker NATS/Redis): apakah bebas dari `personal_id` mentah?
3. **Cache idempotency** (`gov.idempotency_keys`): apakah badan respons tersimpan tersegel?
4. **Clone `gov.user_profiles`**: apakah pengenal terenkripsi dengan realm tenant tujuan dan bebas dari kolom `secret_hash`/credential?
5. **Log & Trace**: apakah log dan pesan error bebas dari NIK/NIP/OTP/token/password?
6. **Body Error HTTP 500**: apakah teks error infrastruktur internal (`pgx`, SQL, driver) disanitasi dan tidak bocor ke klien anonim (`A10`)?

### 5. Permukaan Auth Anonim & Anti-Oracle (`A1–A11`, ADR-007/008/020)
- **Timing & Status Oracle:** Apakah kegagalan "akun tidak ditemukan", "password salah", dan "kuota rate-limit lapis-2 per-akun habis" memakan biaya kerja bcrypt yang setara dan mengembalikan respons `401` yang identik (bukan `429` pada lapis-2)?
- **Concurrency & DoS:** Apakah bcrypt dilindungi `VerifyGate`, body request anonim dibatasi (`http.MaxBytesReader`), dan key rate-limiter tidak bisa dikendalikan bebas oleh penyerang anonim?
- **Pagar Ukuran Token:** Apakah penerbitan JWT melewati batas `MaxBytes` (ADR-020)?

### 6. Verifikasi Dua Arah (Mutation Check)
Untuk setiap penjaga keamanan yang ditambahkan/diperbaiki, buktikan secara nyata bahwa **memutasi/melepas penjaga tersebut membuat minimal satu test gagal**. Penjaga keamanan yang bila dihapus seluruh test tetap hijau belum teruji.
