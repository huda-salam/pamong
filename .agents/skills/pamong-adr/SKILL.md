---
name: pamong-adr
description: >-
  Panduan dan template pembuatan, penggantian (Supersedes), atau amandemen sebagian (Amends) Architecture Decision Record (ADR) di docs/adr/. Gunakan skill ini saat perubahan menyentuh interface publik core/ atau port/, menambah port/titik ekstensi baru, melintasi dua database durable, atau mengambil keputusan infrastruktur/keamanan ber-trade-off.
---

# Architecture Decision Records (ADR)

Semua ADR disimpan di `docs/adr/NNN-judul-kebab-case.md` mengikuti penomoran urut tiga digit (periksa nomor terakhir di `docs/adr/` sebelum membuat file baru).

---

## 1. Kapan ADR Wajib Dibuat

1. Mengubah interface publik di `core/` atau `port/`.
2. Menambah port baru atau titik ekstensi baru (`CODING_PHILOSOPHY.md` #6).
3. Mengubah skema event secara breaking.
4. Jalur eksekusi menulis durable ke **dua database yang berbeda** (tidak ada transaksi bersama → urutan & pemulihannya adalah keputusan arsitektur, `AGENTS.md` §3 #11).
5. Keputusan infrastruktur, keamanan, atau model data yang punya trade-off nyata dan alternatif serius.

---

## 2. Aturan Immutabilitas: `Supersedes` vs `Amends`

ADR yang berstatus `Accepted` bersifat **append-only** — isinya tidak boleh ditulis ulang diam-diam:

- **`Supersedes` (mengganti penuh):** Bila keputusan lama dibatalkan seluruhnya, buat ADR baru yang menyatakan `Supersedes ADR-XXX`, dan perbarui baris `## Status` pada ADR lama menjadi `Superseded by ADR-YYY`.
- **`Amends` (mengubah sebagian klausul — `DOCUMENTATION_CONVENTION.md` §5):** Bila hanya satu klausul/alasan yang dipertajam sementara keputusan utamanya tetap berlaku (contoh: ADR-018 amends ADR-009 §6, ADR-021 amends ADR-019, ADR-024 amends alasan koneksi ADR-023):
  1. ADR lama **tetap berstatus `Accepted`**, hanya ditambah pointer `Amended by ADR-YYY (klausul ...)` pada bagian Status-nya.
  2. ADR baru wajib menyebut **klausul persis** yang diganti (bukan sekadar "memperbarui ADR-XXX").
  3. Tautannya wajib **dua arah** (ADR lama menunjuk yang baru, ADR baru menunjuk yang lama).

---

## 3. Template Baku ADR (`docs/adr/000-template.md`)

Tulis dalam bahasa Indonesia yang lugas dan padat. Bagian **Alternatif yang dipertimbangkan** adalah wajib karena mencegah tim/agen mengusulkan ulang opsi yang sudah pernah ditolak beserta alasannya.

```markdown
# ADR-NNN: Judul Singkat Keputusan

## Status
Proposed | Accepted
<!-- Opsional: Supersedes ADR-XXX | Amends ADR-XXX (sebut klausul spesifik) -->

## Konteks
Masalah konkret yang diselesaikan, batasan sistem, dan mengapa mekanisme saat ini tidak mencukupi.

## Keputusan
Apa yang diputuskan secara tegas dan mengapa. Sertakan kontrak tipe/skema/invarian kunci bila relevan.

## Konsekuensi
Trade-off yang diterima secara jujur: apa yang membaik, dan apa yang memburuk / biaya baru yang harus ditanggung.

## Alternatif yang dipertimbangkan
Opsi-opsi lain yang serius dipertimbangkan beserta alasan spesifik mengapa masing-masing ditolak.
```
