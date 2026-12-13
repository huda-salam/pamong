---
name: pamong-dod-and-pr
description: >-
  Checklist wajib sebelum commit/push, Definition of Done (termasuk Aturan 11 live-wiring dan Aturan 12 kontrak sambungan & batas durabilitas), template deskripsi PR, CI/CD gates, daftar lengkap 14 rule custom linter, serta konvensi Git & branching Pamong Framework. Gunakan skill ini sebelum membuat commit, menyiapkan PR, atau melakukan code review.
---

# Definition of Done, Pre-Commit Gate, CI/Linter & Git Workflow

Gunakan prosedur dan daftar periksa ini setiap kali akan menutup pekerjaan satu job `ROADMAP.md`, membuat commit, atau me-review perubahan.

---

## 1. Pemeriksaan Mekanis Batas Durabilitas & Wiring (DoD Aturan 11 & 12)

Jalankan dua pemeriksaan ini **sebelum** menganggap implementasi selesai:

### A. Aturan 11 — Tidak Ada Komponen "Selesai tapi Dorman"
- **Wajib terpasang di composition root:** Adapter, middleware, subscriber, job scheduler, store, dan use case ber-handler **tidak boleh** dinyatakan selesai tanpa wiring-nya di `cmd/server` (atau `tools/pamongctl`) pada PR yang sama.
- **Test atas RAKITAN, bukan sekadar komponen:** Harus ada test yang menguji rakitan nyata (mis. pola `cmd/server/*_e2e_integration_test.go` dengan `buildServerHandler` + bus nyata), bukan hanya memanggil konstruktor komponen secara terisolasi.
- **Konfirmasi asumsi pemanggil:** Bila komponen sebelumnya ditulis sebelum pemanggilnya ada (sehingga doc comment port-nya mendeklarasikan asumsi pemanggil sinkron/asinkron, ber-retry/tidak), PR yang me-wire-nya **wajib mengonfirmasi atau meng-amend** pernyataan tersebut secara eksplisit, bukan mengabaikannya (pengetatan Aturan 11 DoD; preseden: `coreWf.TransitionNotifier` pernah menyatakan errornya dipropagasi *"agar caller async bisa retry"*, padahal caller async tidak pernah ada dan ia di-wire langsung ke handler HTTP sinkron tanpa pemeriksaan — melahirkan ADR-024).
- **Bila benar-benar terhalang dependensi masa depan:** Jangan tandai ✅. Beri status `SEBAGIAN`, pasang komentar `// DEFERRED(Phase-X.Y | PR-X.Y.Z): ...` di kode, dan catat entri padanannya di bagian Backlog `ROADMAP.md`.

### B. Pemeriksaan 5 Menit Batas Durabilitas & Aturan 12
1. **Untuk setiap jalur yang menulis durable > 1 kali:**
   - Daftarkan seluruh tulisan durable secara berurutan.
   - Tandai di mana titik `COMMIT` otoritatifnya.
   - Nyatakan apa yang terjadi bila langkah sesudahnya gagal.
   - **Invarian keras:** Efek yang tidak bisa dibatalkan (email/SMS keluar, panggilan pihak ketiga, tulisan ke DB lain) **dilarang mendahului commit baris otoritatifnya**. Bila dua tulisan durable mendarat di DB berbeda dalam satu jalur, wajib ada **ADR** (tidak ada transaksi lintas-DB; gunakan pola outbox + relay / rekonsiliasi level-triggered seperti ADR-024).
2. **Aturan 12 — Kontrak Sambungan Sebelum Komponen Kedua:**
   Jika sambungan memenuhi salah satu dari 3 pemicu:
   - (1) melintasi **batas durabilitas**,
   - (2) melintasi **batas tenant/DB**, atau
   - (3) komponen ditulis **sebelum pemanggilnya ada**,
   maka tulis kontrak sambungannya (1 paragraf di PRD atau doc comment port: siapa memanggil siapa, sinkron/asinkron, semantik gagal di tiap sisi) sebelum menulis kode komponen kedua.

---

## 2. Checklist 11 Butir Sebelum Commit

Pastikan seluruh butir berikut terpenuhi secara berurutan:

1. `gofmt -l .` tidak menghasilkan file apa pun dan `go vet ./...` bersih.
2. `go build ./...` dan `go test ./... -race -count=1` lulus lokal (serta integration test `-tags=integration -p 1` bila menyentuh adapter DB/event/storage; container lokal `pamong-test-pg`: `PAMONG_TEST_DB_DSN="postgres://pamong:pamong@127.0.0.1:5433/pamong_test?sslmode=disable"`).
3. `go run ./tools/pamongctl lint ./...` bersih tanpa pelanggaran.
4. Setiap penanda baru di kode memiliki referensi valid (`CODE_CONVENTION.md` §9):
   - `TODO(PR-X.Y.Z)` atau `TODO(#issue)`
   - `FIXME(#issue)`
   - `DEFERRED(Phase-X.Y)` atau `DEFERRED(PR-X.Y.Z)` + entri sinkron di backlog `ROADMAP.md`.
5. Setiap file migration baru bersifat append-only dan punya pasangan `down` migration.
6. Perubahan struktur DB apapun (migrasi `.sql`, DDL *ensure-on-write* di Go, atau generator DDL) sudah tercatat di `docs/DB_CHANGELOG.md` **dan** `docs/DB_SCHEMA.md` sudah selaras.
7. Event schema baru sudah terdaftar di manifest, di-wire ke `SchemaRegistry`, dan punya contract test.
8. Dependency baru sudah dirapikan dengan `go mod tidy` (`git diff --exit-code go.mod go.sum`).
9. Perubahan interface publik `core/` atau `port/` sudah memiliki ADR (`docs/adr/`).
10. Permission baru sudah terdaftar di `manifest.go` dan `docs/contracts/permissions.md`.
11. Komponen baru ter-wire di composition root + ada test rakitan + lulus pemeriksaan batas durabilitas di atas.

---

## 3. CI/CD Gates & 14 Rule Custom Linter

### Pipeline CI Wajib Lulus
```yaml
stages:
  lint:
    - go vet ./...
    - pamongctl lint ./...              # custom analyzer
    - gofmt -l . | grep -q . && exit 1 || true
  test:
    - go test ./... -race -count=1
    - go test ./... -tags=integration   # pada environment dengan Postgres
  coverage:
    - domain/ >= 90%
    - usecase/ >= 85%
    - adapter/db/ >= 70% (termasuk integration test)
    - adapter/http/ >= 60%
  build:
    - go build ./...
    - pamongctl validate modules
  security:
    - pamongctl audit deps              # cek CVE pada dependency
```

### Daftar Lengkap 14 Rule Custom Linter (`tools/linter`)

| Rule | Pesan / Invarian yang Dijaga |
|---|---|
| `domain-no-infra-import` | Package domain/usecase mengimport `infra/` — melanggar hexagonal |
| `handler-must-check-permission` | Handler tidak memanggil `RequirePermission` di baris pertama |
| `handler-no-direct-repo` | Handler mengakses repository langsung (mem-bypass use case) |
| `event-must-use-const` | Publish event menggunakan string literal (bukan konstanta terdaftar) |
| `permission-must-be-registered` | Menggunakan permission string modul lain tanpa `Imports` di manifest |
| `entity-explicit-auditable` | `EntityDef` tidak mendeklarasikan `Audit` / `Lockable` secara eksplisit |
| `raw-sql-must-annotate` | Raw SQL tanpa komentar `// gov:raw-ok reason=... query=...` |
| `config-no-direct-env` | Modul memanggil `os.Getenv` langsung |
| `migration-needs-down` | File migration `up` tanpa pasangan `down` |
| `no-cross-module-import` | Modul A mengimport internal package modul B |
| `workflow-action-no-logic` | Action workflow berisi business logic / akses DB langsung (harus panggil use case) |
| `tenant-branch-must-be-strategy` | Percabangan `if tenant.x == ...` untuk pilihan algoritma (harus strategy registry) |
| `strategy-key-must-be-registered` | Strategy key dirujuk tanpa terdaftar di registry |
| `encrypted-field-no-raw-query` | Repo Tier 3 menyentuh kolom `_enc` mentah tanpa helper framework (ADR-009) |

*(Catatan: meski sebagian analyzer baru dijadwalkan aktif penuh di PR-5.3.1, agen WAJIB mematuhi ke-14 aturan ini saat menulis/me-review kode hari ini.)*

---

## 4. Konvensi Git, Branching, Commit & Template PR

### Alur HYBRID (`docs/GIT_WORKFLOW.md`)
- **`main`** adalah satu-satunya branch tetap dengan **history linear** (`--ff-only`, dilarang merge commit).
- Pekerjaan rutin dilakukan di `main` lokal, diikuti adversarial code review (dan security review bila menyentuh `identity/` atau permukaan sensitif) **sebelum** `git push` ke `origin` dan `github`.
- Branch (`{type}/{deskripsi-singkat-kebab-case}`, mis. `feat/domain-rule-engine-tiered-constraint`) dipakai untuk pekerjaan lintas-komponen/multi-sesi, di-rebase ke `main`, digabung via `git merge --ff-only`, lalu segera dihapus (`git branch -d`).
- **Proses review (saat multi-maintainer):** minimal 1 approval maintainer core untuk `core/` dan `identity/` (selalu sensitif — data sentral), minimal 1 approval maintainer modul untuk `modules/`, auto-merge dilarang.

### Format Commit Message
`{type}({scope}): {deskripsi lowercase imperatif tanpa titik akhir}`
- **Type valid:** `feat | fix | refactor | test | docs | chore | perf | sec` (`sec` khusus patch keamanan).
- **Scope:** nama package/modul (`domain`, `workflow`, `rules`, `permission`, `eventbus`, `audit`, `surat_masuk`, `keuangan`, `kepegawaian`, `infra/db`, `infra/storage`, `infra/eventbus`, `pamongctl`, `linter`, `testkit`, `identity`, `cmd/server`).

### Template Deskripsi PR
```markdown
## Apa yang berubah
<!-- Jelaskan perubahan dalam 2-3 kalimat. Apa masalahnya, apa solusinya. -->

## Tipe perubahan
- [ ] feat — fitur baru
- [ ] fix — bugfix
- [ ] refactor — perubahan internal tanpa perubahan behavior
- [ ] breaking change — perubahan yang memerlukan update di modul lain

## Modul yang terpengaruh
<!-- Daftar modul atau package yang berubah atau perlu diupdate -->

## Cara test manual
<!-- Langkah yang bisa diikuti reviewer untuk verifikasi -->

## Checklist
- [ ] Unit test baru untuk kode baru
- [ ] Integration test diupdate (jika ada perubahan adapter)
- [ ] Permission baru sudah terdaftar di manifest
- [ ] Event schema baru sudah di-contract test
- [ ] Migration sudah punya down migration
- [ ] Perubahan struktur DB tercatat di docs/DB_CHANGELOG.md + docs/DB_SCHEMA.md
- [ ] ADR dibuat/diupdate (jika perubahan arsitektur)
- [ ] Komponen baru terpasang di composition root + ada test rakitan (DoD 11)

## Referensi
<!-- Issue, ADR, atau job ROADMAP yang relevan -->
```
