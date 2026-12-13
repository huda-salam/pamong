---
description: Aturan keamanan ekstra, kriptografi, blind-index, containment wewenang, dan kewajiban flag review sensitif saat menyentuh identity, crypto, permission, tenantrole, atau delegation.
---

# Aturan Permukaan Sensitif (Identity, Crypto, Permission & Tenancy)

Aturan ini aktif ketika tugas menyentuh paket atau desain terkait **`identity/`**, **`infra/crypto/`**, **`core/permission/`**, **`tenantrole/`**, **`delegation/`**, atau middleware otentikasi/otorisasi di **`gateway/`**:

1. **Wajib Flag Eksplisit ke Developer:** Setiap perubahan di `identity/`, kriptografi, atau evaluasi permission adalah **PERUBAHAN SENSITIF** (data sentral & batas isolasi tenant). Tandai secara terang-terangan kepada developer dan lakukan security review (gunakan skill `pamong-security-review` dan periksa `docs/security/REVIEW_BACKLOG.md`) sebelum commit/push.
2. **Containment Wewenang & Provenance Role (ADR-019 & ADR-021):**
   - Jangan pernah meratakan nama role tanpa memperhatikan lapisan asalnya (`LayerGlobal`, `LayerScoped`, `LayerTenant`). Role tenant yang kebetulan bernama `super_admin` tidak boleh pernah naik ke `LayerGlobal`.
   - Pemberian role/wewenang oleh aktor ber-scope wajib tunduk pada containment (aktor tidak boleh memberikan wewenang melebihi cakupan tenant/unit kerjanya sendiri).
   - Permission ber-flag `Strict: true` (ADR-014, SoD) dievaluasi dengan **intersection** pada role non-global, bukan union.
3. **Kriptografi Field, Blind Index & Jalur Samping (ADR-009, 010, 015, 016, 017, 018):**
   - Pengenal (`personal_id`: NIK, NIP, email, no_hp, cred_value) wajib disimpan sebagai pasangan `{kolom}_enc` + `{kolom}_bidx`. Jangan pernah menyimpan atau meng-index nilai mentahnya.
   - Ciphertext wajib mengikat kolom (`PurposeOf`, ADR-015) dan mengikat baris lewat AAD `(realm/tenant, purpose, key_version, row_id)` (ADR-016). Data sentral `identity/` memakai realm kunci sentral `_central` (ADR-017); clone tenant memakai realm tenant tujuan.
   - **Tutup semua jalur samping:** diff audit wajib disegel (`SealAuditDiff`), payload event dilarang membawa `personal_id` mentah (tarik lewat `CloneSource` yang membuktikan relasi person-employment), cache idempotency terenkripsi, dan log/error dilarang membocorkan nilai pengenal atau teks error infrastruktur ke body 500.
4. **Anti-Oracle pada Permukaan Anonim (ADR-008, ADR-020, PR-W1):**
   - Kegagalan login/verifikasi password wajib menjaga keseragaman biaya kerja (constant-work bcrypt + `VerifyGate` concurrency limiter) dan keseragaman kode/pesan HTTP (habisnya kuota limiter lapis-2 per-akun menjawab `401` seragam, bukan `429`, agar tidak menjadi orakel keberadaan akun).
   - Kuota rate-limiter pada input pengenal wajib di-key menggunakan hash/blind-index ber-kunci, bukan string mentah kiriman anonim.
   - Hormati pagar ukuran token (`GOV_AUTH_TOKEN_MAX_BYTES`, ADR-020): tolak penerbitan token oversize saat login, jangan biarkan lolos lalu gagal diam-diam di reverse proxy.
5. **Rujukan Penuh:** Baca `docs/architecture/IDENTITY_AND_AUTH.md` serta `AGENTS.md` lokal pada direktori komponen yang bersangkutan.
