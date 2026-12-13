# ADR-025: Propagasi transaksi terikat-pool (`WithinTx`) & atomisitas mutasi+audit+outbox

## Status
Accepted

Supersedes ADR-001 (konsistensi penulisan audit terhadap mutasi data).
Melengkapi ADR-024 K2 (atomisitas transisi workflow + outbox efek pada DB tenant yang sama).

## Konteks

Pada arsitektur Pamong (Hexagonal, Modular Monolith, DB-per-tenant ADR-004, residensi sentral
ADR-005), satu operasi bisnis pada DB tenant yang sama sering melibatkan beberapa penulis yang
masing-masing berdiri di balik port atau dekorator berbeda:

1. Mutasi baris bisnis oleh repository modul (`SQLRepository` / Tier 3).
2. Pencatatan jejak audit ber-hash-chain (`gov.audit_logs` via `auditedRepo` → `audit.Engine` → `AuditRepo.Append`).
3. Penyimpanan niat event bisnis (`gov.outbox_events` via `OutboxStore.Publish`).
4. Pada jalur workflow (ADR-024 K2): action modul + `gov.workflow_instances` + `gov.workflow_effects`.

Saat ini seluruh penulis tersebut berjalan pada koneksi/transaksi terpisah:

- **Celah mutasi↔audit (ADR-001):** `auditedRepo` menjalankan `inner.Save` (transaksi #1, commit)
  lalu `engine.Record` → `AuditRepo.Append` (transaksi #2, commit). Kegagalan di antara keduanya
  meninggalkan baris bisnis ter-commit tanpa jejak audit — melanggar prinsip keras pemerintahan
  (*no-gap audit*). Selain itu, `db.NewRepository` masih menerima `*db.Pool` konkret sehingga tidak
  bisa dipasang di atas `app.DB()` (`*db.TenantRoutingConn`).
- **Celah transisi workflow (ADR-024 K2):** Kegagalan `Instances.Save` meninggalkan mutasi bisnis
  action modul sudah terlanjur auto-commit.
- **Hambatan `OutboxStore`:** `NewOutboxStore(conn, schema)` selama ini mengasumsikan `conn` harus
  berupa `*db.Tx` mentah yang lahir per-request, sehingga tidak bisa dirakit sekali saat boot di
  `Module.Bootstrap`.

Menambahkan parameter `tx` eksplisit ke setiap method `port.BaseRepository` dan port modul akan
merusak kemurnian Hexagonal (membocorkan tipe transaksi DB ke domain/use case) dan memaksa
perubahan breaking menyeluruh.

## Keputusan

Pamong mengadopsi **propagasi transaksi terikat-pool melalui `context.Context`** dengan pemisahan
tiga peran standar enterprise Go (*Interface Segregation & Least Privilege*):

### 1. Pemisahan 3 peran koneksi, pool, dan transaksi

- **Pool Lifecycle Owner (`*db.Pool`, `*db.TenantConnManager`):** Hanya dimiliki composition root
  (`cmd/server`, CLI `pamongctl`). Bertanggung jawab atas pembuatan/penutupan pool dan *pool
  hygiene* (`MaxConnLifetime`, `MaxConnLifetimeJitter`, `MaxConnIdleTime`, `HealthCheckPeriod`,
  serta invarian `MinConns <= MaxConns`). Tidak pernah diekspos ke modul bisnis maupun use case.
- **Query Executor / pola `DBTX` (`port.DBConn`):** Tetap murni 3 method (`QueryRow`, `Query`,
  `Exec`). Dipakai repository & driven adapter (`SQLRepository`, repo Tier 3, `OutboxStore`).
  Repository **100% *unaware*** terhadap pool, multi-tenant routing, maupun transaksi aktif.
- **Unit of Work (`port.Transactor`):** Port baru di `port/db.go`:
  ```go
  type Transactor interface {
      WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
  }
  ```
  Dipakai oleh use case / orchestrator (melalui `app.Transactor()` / `app.CentralTransactor()`)
  tanpa mengekspos method SQL mentah (`DBConn`) ke lapisan use case. Untuk container DI modul
  (`domain.App` yang hanya diakses `bootstrap.go`), `port.TxDBConn` (`interface { DBConn; Transactor }`)
  memungkinkan `db.NewRepository(app.DB(), ...)` terkompilasi langsung tanpa type-assertion runtime.

### 2. Pengikatan ganda (*dual-lock*) transaksi di `context.Context`

`*db.Pool` menyimpan scope transaksi aktif dalam linked-list immutable (`*txScope`) di bawah private
context key, dan mengeksekusi seluruh `QueryRow`/`Query`/`Exec` melalui satu resolver tunggal
(`(*Pool).executor(ctx)` yang menyatukan `*pgxpool.Pool` dan `pgx.Tx`). Sebuah `*Pool` hanya
memakai `*Tx` dari `ctx` apabila **kedua** syarat terpenuhi:

1. **Identitas fisik pointer `*Pool` cocok (`s.pool == p`):**
   - Transaksi pada Tenant A (`host|db_a`) mustahil bocor ke Tenant B (`host|db_b`), Central DB
     (`centralEntry`), maupun Identity DB (`identityPool`). Secara khusus, ketika `TenantRoutingConn`
     di tengah `WithinTx` memanggil `TenantResolver.Resolve(txCtx, ...)` yang men-query
     `identityPool`, query tersebut berjalan pada `identityPool` sendiri tanpa menyentuh `*Tx` tenant.
   - Sebaliknya, `*db.Pool` tenant yang dipinjam langsung (mis. runtime workflow) dan
     `*db.TenantRoutingConn` (`app.DB()`) keduanya bermuara pada pointer `*db.Pool` yang identik dari
     cache `TenantConnManager`, sehingga otomatis berbagi satu transaksi tenant yang utuh.
2. **Konsistensi konteks tenant (`s.tenantID == "" || port.TenantFrom(ctx) == s.tenantID`):**
   - Pertahanan berlapis: transaksi yang dibuka dalam konteks tenant `"A"` ditolak bergabung bila
     konteks ditimpa menjadi `port.WithTenant(txCtx, "B")`, bahkan pada lingkungan uji satu-DB.

Bila `ctx` yang masuk ke `WithinTx` memenuhi `port.AuthContext`, wrapper tipis `port.PreserveAuth`
mempertahankan interface `port.AuthContext` sambil meneruskan `Value`/`Done`/`Err`/`Deadline` ke
context transaksi turunan — sehingga dekorator audit, `WorkflowAction`, dan `HookFunc` tetap menerima
`AuthContext` sekaligus `*Tx` aktif.

`*db.TenantRoutingConn` dan `*db.CentralRoutingConn` keduanya diseragamkan memenuhi `port.DBConn`,
`port.Transactor`, `db.TxConn`, dan `db.DBKeyer`.

### 3. Semantik `WithinTx` bersarang, panic, pembatalan, & *escape hatch* `WithoutTx`

- **Flat-join (`PROPAGATION_REQUIRED`) ber-tainting `rollbackOnly`:** `WithinTx` bersarang pada
  `*Pool` (+ tenant) yang sama bergabung ke `*Tx` yang sudah berjalan **tanpa membuka koneksi pool
  kedua** (mencegah *self-deadlock* pada `MaxConns` sempit dan menjaga visibilitas baris belum-commit)
  dan **tanpa `SAVEPOINT` implisit**. Bila blok dalam gagal (`err != nil` atau `panic`), flag
  `rollbackOnly` pada scope diset sehingga blok terluar tetap memaksa `Rollback` dan mengembalikan
  `ErrTxRollbackOnly` meskipun pemanggil luar keliru menelan error blok dalam.
- **Panic & pembatalan context:** `Rollback` di `defer` selalu dijalankan memakai
  `context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)` agar `ROLLBACK` terkirim bersih ke
  Postgres walau `ctx` request sudah batal/timeout. Panic **tidak ditelan** — tetap terpropagasi ke
  `middleware.Recovery` setelah transaksi ter-rollback.
- **Escape hatch eksplisit `db.WithoutTx(ctx)`:** Menyembunyikan scope transaksi aktif untuk jalur
  infrastruktur yang wajib berjalan di luar transaksi bisnis (`EnsureSchemaLocked`, lease lock, atau
  pencatatan kegagalan out-of-band). Primitif `(*Pool).Begin(ctx)` tetap selalu membuka transaksi
  independen baru dari pool (tidak membaca `activeScope`).

### 4. Pemisahan DDL `EnsureSchema` & atomisitas `AuditRepo` / `auditedRepo` / `OutboxStore`

- **DDL `EnsureSchemaLocked` selalu berjalan di luar transaksi bisnis:** Dengan `WithoutTx(ctx)` +
  `conn.Begin`, DDL `CREATE SCHEMA/TABLE IF NOT EXISTS` dan `schemaBootstrapLock` langsung `COMMIT`
  segera. Lock katalog tidak pernah ditahan selama transaksi bisnis, dan rollback transaksi bisnis
  tidak pernah menghapus tabel yang sudah dicatat `SchemaMemo`. `SchemaMemo.Ensure` memakai
  singleflight per `dbKey` dan `auditedRepo` memanggil pre-flight `audit.Engine.Prepare(ctx)` sebelum
  `WithinTx` untuk mencegah *cold-start pool exhaustion*.
- **`AuditRepo.Append` menumpang pada `WithinTx`:** Sesudah `EnsureSchema`, blok
  `pg_advisory_xact_lock(hashtext(e.TenantID))` + baca `prev_hash` + `INSERT` dijalankan lewat
  `r.conn.WithinTx`. Di dalam transaksi bisnis, advisory lock ditahan hingga `COMMIT`/`ROLLBACK`
  terluar — menjaga rantai hash tidak bercabang (*no-fork*) dan bebas jejak audit yatim (*no-gap*).
- **`db.NewRepository` menerima `port.TxDBConn` (bukan `*Pool` konkret):** `auditedRepo` memvalidasi
  `AuthContext` fail-fast sebelum menyentuh DB, membungkus pembacaan snapshot `before` + mutasi +
  `sealPair` + `record` dalam satu `WithinTx`, dan memulihkan `Version` in-memory saat rollback.
  Ini menggantikan penuh strategi outbox audit terpisah pada ADR-001.
- **`OutboxStore`:** Tetap dibangun sekali saat boot di atas `port.DBConn` (`app.DB()`) dan otomatis
  commit/rollback atomik bersama mutasi bisnis serta audit ketika dipanggil di dalam `WithinTx`.

### 5. Batas keras pemanggil (*Leaky Abstraction* yang dinyatakan eksplisit)

1. **Dilarang I/O jaringan eksternal lambat atau komputasi CPU berat di dalam `WithinTx`** (panggilan
   HTTP pihak ketiga, SMTP/SMS `MessagingPort`, publish NATS/Redis sinkron langsung, `StoragePort`,
   `bcrypt`/`argon2`). Di dalam `WithinTx` hanya boleh ada operasi SQL ke DB target dan komputasi
   memori cepat (termasuk enkripsi AEAD in-memory). Efek keluar wajib ditulis ke tabel outbox lalu
   dieksekusi sesudah commit.
2. **Dilarang memakai `txCtx` secara paralel oleh >1 goroutine** — satu transaksi `pgx.Tx` mengikat
   satu socket TCP Postgres yang hanya aman diakses sekuensial.
3. **Mutasi struct Go di memori tidak bersifat transaksional** — pemanggil tidak boleh menganggap
   perubahan state in-memory sah apabila `WithinTx` mengembalikan error.

## Konsekuensi

**Yang membaik:**
- Celah dua-transaksi mutasi↔audit ADR-001 tertutup permanen tanpa infrastruktur relay audit terpisah.
- Satu transaksi tenant tunggal siap dipakai oleh PR-W7b (action modul + `workflow_instances` +
  `workflow_effects`) dan PR-W5 / modul bisnis (`db.NewRepository` + `OutboxStore` di atas `app.DB()`).
- Repository & use case tetap terpisah bersih secara Hexagonal/ISP tanpa mengoper `*db.Tx` di
  seluruh signature domain.
- Isolasi transaksi antar-tenant dan antara Tenant DB ↔ Central/Identity DB terjamin secara struktural
  di lapis `*db.Pool`.

**Yang memburuk / biaya yang diterima secara sadar:**
- `pg_advisory_xact_lock(hashtext(tenant_id))` pada `AuditRepo.Append` kini ditahan hingga `COMMIT`
  transaksi terluar (bukan hanya selama `INSERT` audit), sehingga mutasi `Audited` paralel pada
  **tenant yang sama** terserialisasi sepanjang durasi sisa `WithinTx`. Ini diterima dengan syarat
  keras aturan §5 #1 (tidak ada I/O eksternal di dalam `WithinTx`, sehingga durasi tahanan lock tetap
  dalam hitungan milidetik) dan tidak memblokir antar-tenant berbeda.
- Penggunaan `context.Context` untuk propagasi transaksi membuat keterikatan transaksi bersifat
  implisit pada signature repository — dimitigasi dengan kontrak eksplisit pada `port.Transactor`,
  escape hatch `db.WithoutTx`, dan test integrasi + verifikasi mutasi yang mengunci isolasi pool.
- Dekorator audit tulis-tangan pada permukaan sensitif (`identity/`, `tenantrole/`, `delegation/`)
  tetap dipertahankan di luar scope PR-W7a2 agar PR fondasi tidak melebar ke permukaan keamanan
  sensitif; penyatuannya ke `WithinTx` dapat dijadwalkan terpisah dengan adversarial security review.

## Alternatif yang dipertimbangkan

- **Mempertahankan keputusan ADR-001 (audit ditulis ke outbox lalu di-relay asinkron).** Ditolak:
  menulis ke tabel outbox secara atomik dengan mutasi bisnis tetap membutuhkan mekanisme transaksi
  yang sama (`WithinTx`). Begitu `WithinTx` tersedia di DB tenant yang sama, menulis langsung ke
  `gov.audit_logs` dalam transaksi yang sama jauh lebih sederhana, langsung konsisten (*read-your-own-audit*),
  dan menghilangkan latensi serta kompleksitas relay tambahan untuk audit.
- **Mengoper `*db.Tx` / `UnitOfWork` sebagai parameter eksplisit di setiap method repository.**
  Ditolak: memaksa perubahan breaking seluruh interface `port.BaseRepository` dan setiap repository
  modul, serta membocorkan detail transaksi infrastruktur ke lapisan domain/use case.
- **Menggunakan `SAVEPOINT` otomatis untuk setiap `WithinTx` bersarang.** Ditolak: menambah 2
  round-trip SQL (`SAVEPOINT` + `RELEASE SAVEPOINT`) pada setiap pemanggilan `auditedRepo` /
  `AuditRepo.Append` dan mendorong pola *partial commit* yang berbahaya pada transaksi ERP pemerintahan;
  flat-join ber-`rollbackOnly` memberi semantik *all-or-nothing* yang lebih aman dan cepat.
- **Menaruh transaksi di `context.Context` tanpa mengikatnya ke pointer `*db.Pool`.** Ditolak keras:
  setiap query `TenantRoutingConn` di dalam `WithinTx` memanggil `TenantResolver.Resolve(txCtx)` ke
  `identityPool` dengan `txCtx` yang sama — tanpa pengikatan `*Pool`, transaksi tenant akan langsung
  bocor ke `identityPool` atau antar-tenant.
