# CLAUDE.md — Pamong Framework (Dialihkan ke Struktur Modular Antigravity)

> **PEMBERITAHUAN MIGRASI:** Instruksi utama proyek ini telah dimodularisasi ke standar **Antigravity (`AGENTS.md` + `.agents/` + `docs/architecture/`)** agar mematuhi batas ukuran konteks *always-on rules* (< 24 KB per file) dan memanfaatkan *progressive disclosure* tanpa mengurangi satu pun substansi asli.
>
> **Jika Anda adalah coding agent (Antigravity, Claude Code, atau lainnya), BACA `AGENTS.md` DI ROOT REPO INI TERLEBIH DAHULU.**

---

## Peta Pemetaan 100% Substansi `CLAUDE.md` Lama → Struktur Baru

Seluruh 26 bagian dari `CLAUDE.md` sebelumnya tetap hidup utuh dan terorganisasi di lokasi berikut:

1. **Invariant Inti, Konteks Proyek, 11 Aturan Wajib Pengembangan, Batas Kerja Core, & Disiplin Sesi Agen** *(selalu aktif di setiap sesi)*:
   - [`AGENTS.md`](./AGENTS.md)
2. **Aturan Permukaan Sensitif (`identity/`, `crypto/`, `permission/`, `tenantrole/`, `delegation/`)**:
   - [`.agents/rules/sensitive-surfaces.md`](./.agents/rules/sensitive-surfaces.md)
3. **Arsitektur Hexagonal, 4 Port Kategori Wajib, Struktur Monorepo, Konfigurasi `GOV_*`, & Konvensi Penamaan (Go, DB, Event, Permission)** *(eks §1–§4)*:
   - [`docs/architecture/HEXAGONAL_AND_CONVENTIONS.md`](./docs/architecture/HEXAGONAL_AND_CONVENTIONS.md)
4. **Identity Sentral, Person/Employment/Persona, Model Role 2 Lapisan, Skema Konseptual & Clone, 3 Alur Login, JWT, Event Sync, `UserResolver`/`AuthContext`, & Aturan Identity** *(eks §5)*:
   - [`docs/architecture/IDENTITY_AND_AUTH.md`](./docs/architecture/IDENTITY_AND_AUTH.md)
5. **Use Case vs Workflow, 3 Mekanisme Fleksibilitas, 7 Titik Ekstensi (Open/Closed), Entity Tiers (Progressive Eject), Modular Monolith, Data Integrity, Klasifikasi Data & Enkripsi Field, Data Lifecycle, Tenant Tier & Portabilitas, Migration Strategy, & Legacy Import Pipeline** *(eks §6–§16)*:
   - [`docs/architecture/FLEXIBILITY_AND_DATA_LIFECYCLE.md`](./docs/architecture/FLEXIBILITY_AND_DATA_LIFECYCLE.md)
6. **Prosedur Operasional & Gerbang Kualitas (Workspace Skills — dimuat *on-demand*):**
   - Definition of Done (Aturan 11 & 12), Checklist 11 Butir Pre-Commit, CI/CD Gates, 14 Rule Custom Linter, Git HYBRID & Template PR *(eks §19–§21, §25)* → [`.agents/skills/pamong-dod-and-pr/SKILL.md`](./.agents/skills/pamong-dod-and-pr/SKILL.md)
   - Urutan 10 Langkah Menambah Modul Baru, Piramida Testing, Penamaan Test, `testkit` vs Stub Lokal, & Target Coverage *(eks §17–§18, §22)* → [`.agents/skills/pamong-new-module/SKILL.md`](./.agents/skills/pamong-new-module/SKILL.md)
   - Perubahan DDL, Migrasi Append-Only, Residensi 3 DB, Enkripsi `_enc`/`_bidx`, & Sinkronisasi `DB_SCHEMA.md` + `DB_CHANGELOG.md` *(eks §12, §15, §26)* → [`.agents/skills/pamong-db-and-migration/SKILL.md`](./.agents/skills/pamong-db-and-migration/SKILL.md)
   - Pembuatan, `Supersedes`, & `Amends` Architecture Decision Record *(eks §24)* → [`.agents/skills/pamong-adr/SKILL.md`](./.agents/skills/pamong-adr/SKILL.md)
   - Adversarial Security Review berbasis `docs/security/REVIEW_BACKLOG.md` → [`.agents/skills/pamong-security-review/SKILL.md`](./.agents/skills/pamong-security-review/SKILL.md)
7. **Panduan Lokal Per-Komponen:**
   - Setiap komponen memiliki pasangan `{komponen}/AGENTS.md` (symlink ke `{komponen}/CLAUDE.md`) yang otomatis dimuat sesuai direktori kerja.
