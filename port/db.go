package port

import "context"

// Row merupakan abstraksi baris hasil query tunggal.
// pgx.Row memenuhi interface ini sehingga adapter tidak perlu wrapper tambahan di sisi Row.
type Row interface {
	Scan(dest ...any) error
}

// CommandTag merupakan abstraksi hasil eksekusi (INSERT/UPDATE/DELETE).
type CommandTag interface {
	RowsAffected() int64
}

// Rows merupakan abstraksi cursor multi-baris.
type Rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close()
}

// DBConn adalah port koneksi database (pola DBTX) yang dipakai adapter persistensi.
// Definisi di sini agar core/domain dan modul domain tidak mengimport infra/db secara langsung.
// Repository cukup menerima DBConn — ia tetap unaware terhadap pool, routing tenant, maupun
// apakah query sedang berjalan auto-commit atau menumpang pada transaksi aktif di ctx (ADR-025).
type DBConn interface {
	QueryRow(ctx context.Context, sql string, args ...any) Row
	Query(ctx context.Context, sql string, args ...any) (Rows, error)
	Exec(ctx context.Context, sql string, args ...any) (CommandTag, error)
}

// Transactor menjalankan satu unit kerja atomik di dalam transaksi database tunggal (ADR-025).
// Dipakai use case / orchestrator untuk membungkus beberapa operasi persistensi agar commit
// atau rollback bersama tanpa membocorkan DBConn (SQL mentah) maupun tipe *db.Tx ke use case.
//
// Kontrak sambungan & batas durabilitas (DoD Aturan 12, ADR-025):
//   - Sinkron & satu goroutine: fn dieksekusi sinkron pada goroutine pemanggil. Pemanggil
//     DILARANG membagi txCtx ke goroutine konkuren yang men-query DB bersamaan (satu koneksi
//     transaksi Postgres hanya aman dipakai sekuensial).
//   - Larangan keras I/O lambat: DILARANG melakukan panggilan jaringan eksternal (HTTP pihak
//     ketiga, SMTP/SMS MessagingPort, publish NATS/Redis sinkron langsung, StoragePort) atau
//     komputasi CPU berat (bcrypt/argon2) di dalam fn. Efek keluar wajib ditulis ke tabel outbox
//     di DB yang sama lalu dikirim sesudah commit.
//   - Semantik gagal & bersarang: error non-nil atau panic dari fn memicu ROLLBACK penuh pada
//     batas WithinTx terluar (panic tidak ditelan). WithinTx bersarang pada DB target yang sama
//     melakukan flat-join; kegagalan blok dalam menandai transaksi rollback-only sehingga blok
//     terluar tetap menolak commit walau error blok dalam ditelan.
//   - Preservasi AuthContext: bila ctx memenuhi AuthContext, txCtx yang diteruskan ke fn juga
//     memenuhi AuthContext (via PreserveAuth).
//   - Mutasi struct Go di memori tidak bersifat transaksional: pemanggil tidak boleh menganggap
//     perubahan state in-memory sah bila WithinTx mengembalikan error.
type Transactor interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// TxDBConn menggabungkan DBConn (eksekusi query) dan Transactor (batas transaksi) untuk titik
// perakitan DI modul (domain.App.DB / CentralDB dan factory repository ber-audit) tanpa
// mengekspos primitif pool maupun tipe *db.Tx ke port/core.
type TxDBConn interface {
	DBConn
	Transactor
}
