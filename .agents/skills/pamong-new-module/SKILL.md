---
name: pamong-new-module
description: >-
  Prosedur baku 10 langkah menambah modul bisnis baru di Pamong Framework, pola kode handler/usecase/manifest/bootstrap, piramida testing (unit, integration, contract test), aturan testkit vs stub lokal, dan target coverage per-layer. Gunakan skill ini saat membuat modul bisnis baru, menambah use case/handler, atau menulis test modul.
---

# Pembuatan Modul Bisnis, Use Case & Standar Testing

Pelajari `modules/surat_masuk/` terlebih dahulu sebagai modul referensi resmi sebelum membuat atau menambah fitur pada modul bisnis.

---

## 1. Urutan Wajib 10 Langkah Menambah Modul Baru

Jangan pernah melompati urutan ini (khususnya: **manifest dulu**, lalu **use case dan unit test ditulis sebelum adapter**):

```bash
pamongctl new module --name=<nama_modul> --domain=<nama_domain>
```

1. **Lengkapi `manifest.go`** — deklarasikan `Name`, `Version`, `Domain`, `DependsOn` (DAG), `DataLifecycle` (`annual_cutoff` atau `continuous`), `Entities` (`Audit` & `Lockable` wajib eksplisit, `FieldDef.Class` untuk klasifikasi data), `Permissions` (`Groups`, `Exports`, `Imports`, flag `Strict` bila SoD), `Events` (`Produces` dengan contoh struct schema, `Consumes`), `Workflows` (`embed.FS`), dan **`Notifications` (`embed.FS`)** (setiap `notify.template` di YAML alur wajib punya default; boot menolak rujukan tanpa default).
2. **Definisikan domain entity, konstanta permission/event, error domain, dan port** di `domain/` (`entity.go`, `permissions.go`, `events.go`, `errors.go`, `ports.go`). Gunakan `decimal.Decimal` untuk nilai uang — **tidak pernah `float64`**.
3. **Jalankan validasi manifest:** `go run ./tools/pamongctl validate modules` (atau per-modul).
4. **Tulis use case di `usecase/`** — business logic murni (satu file per use case: `{verb}_{entity}.go`). Urutan di `Execute`:
   - `ctx.RequirePermission(domain.PermKonstanta)` di baris pertama,
   - resolusi port / pembangkitan ID di aplikasi (`uuid.New()`),
   - validasi invariant domain (`entity.Validate()`),
   - persist lewat port repository,
   - publish event memakai konstanta `domain.Event...`,
   - catat metrik.
5. **Tulis unit test untuk setiap use case** di package `usecase_test` sebelum berpindah ke adapter.
6. **Implementasi repository di `adapter/db/`** (utamakan `db.NewRepository` + `Mapper[T]` agar optimistic locking, soft delete, auto-audit, dan enkripsi `FieldDef.Class` otomatis aktif).
7. **Buat / generate migrasi** di `migrations/` (`pamongctl generate migration <modul>`), lengkap dengan pasangan `.up.sql` & `.down.sql`, lalu catat di `docs/DB_CHANGELOG.md` dan `docs/DB_SCHEMA.md`.
8. **Implementasi driving adapter HTTP di `adapter/http/handler.go`** (hanya parse, delegate ke use case, respond; `RequirePermission` wajib baris pertama sebelum `Bind`/log).
9. **Wire DI di `bootstrap.go`** (satu-satunya tempat mengikat port ke adapter konkret, mendaftarkan action workflow `app.Workflow().RegisterAction(...)`, mendaftarkan rute `app.Router()`, dan `app.Subscribe(...)`), lalu pasang modul di `modules/registry.go` / `cmd/server`.
10. **Verifikasi penuh:** `go test ./modules/<nama_modul>/... -race -count=1` dan test rakitan di `cmd/server`.

### Contoh Pola Kode Kanonik Handler & Event Publish

```go
// BENAR di adapter/http/handler.go — permission baris pertama, tidak pernah menyentuh repo/db:
func (h *Handler) Create(ctx *gateway.Context) error {
    if err := ctx.RequirePermission(domain.PermSuratBuat); err != nil {
        return err
    }
    var input usecase.CreateInput
    if err := ctx.Bind(&input); err != nil {
        return core.ErrValidation("body", err.Error())
    }
    result, err := h.createUC.Execute(ctx, input)
    if err != nil {
        return err
    }
    return ctx.JSON(http.StatusCreated, result)
}

// BENAR saat publish event — wajib konstanta dari domain/events.go modul sendiri:
err := uc.publisher.Publish(ctx, port.Event{
    Name:     domain.EventSuratDiterima, // const "surat_masuk.surat.diterima"
    TenantID: ctx.TenantID(),
    CausedBy: ctx.PersonID().String(),
    Payload:  domain.SuratDiterimaPayload{...}, // TANPA personal_id mentah (ADR-018)
})
```

---

## 2. Standar Testing, Penamaan & Aturan `testkit`

### Piramida Testing & Target Coverage Per-Layer

| Layer | Minimum Coverage | Sifat Test |
|---|---|---|
| `domain/` | **≥ 90%** | Unit test murni, nol I/O |
| `usecase/` | **≥ 85%** | Unit test murni dengan mock `testkit` + stub lokal |
| `adapter/db/` | **≥ 70%** | Integration test (`//go:build integration`) terhadap Postgres nyata |
| `adapter/http/` | **≥ 60%** | Unit/HTTP test orkestrasi & pemetaan status error |

### Batas Tegas `testkit/` vs Stub Lokal (`CODING_PHILOSOPHY.md` #11)
- **`testkit/` hanya boleh berisi mock & helper generik lintas-modul** yang bergantung pada `port/` (`MockRepo[T]`, `MockPublisher`, `MockSequence`, `MockMetrics`, `MockUserResolver`, `TestContext`, `cryptokit`).
- **Dilarang keras menaruh mock yang mengimport `modules/<X>/domain` di dalam `testkit/`.** Untuk port spesifik satu modul (mis. `DisposisiRepository`), tulis struct stub lokal kecil langsung di file `*_test.go` modul tersebut.

### Konvensi Penamaan Test
Format: `Test{UseCase}_{Skenario}`
- `TestCreateSuratMasuk_Success`
- `TestCreateSuratMasuk_PermissionDenied`
- `TestCreateSuratMasuk_NomorSuratKosong`

### Checklist Wajib Test per Modul
- [ ] Happy path setiap use case
- [ ] Permission denied (`core.ErrPermissionDenied`) untuk setiap permission yang didefinisikan
- [ ] Validasi domain (`core.ErrValidation` / domain error) untuk setiap field `Required` & invariant bisnis
- [ ] Event dipublish setelah operasi sukses + **contract test** validasi schema event (`SchemaRegistry.Validate`)
- [ ] Operasi gagal tidak mempublish event
- [ ] Minimal satu integration test (`//go:build integration`) per method repository yang tidak trivial
