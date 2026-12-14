package db

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/huda-salam/pamong/port"
	"github.com/jackc/pgx/v5"
)

// ErrTxRollbackOnly dikembalikan oleh WithinTx terluar apabila salah satu blok WithinTx
// bersarang di dalamnya gagal (mengembalikan error atau panic), namun pemanggil luar tetap
// mengembalikan nil. Menjamin transaksi ber-flat-join tidak pernah meng-commit hasil parsial
// dari kegagalan dalam (ADR-025).
var ErrTxRollbackOnly = errors.New("db: transaksi ditandai rollback-only oleh blok WithinTx dalam")

// rollbackTimeout membatasi durasi pengiriman perintah ROLLBACK memakai WithoutCancel agar
// rollback tetap sampai bersih ke Postgres walau ctx request sudah dibatalkan/timeout.
const rollbackTimeout = 5 * time.Second

// txScopeKey adalah kunci privat penyimpanan rantai transaksi aktif di context.Context.
type txScopeKey struct{}

// txScope menyimpan satu transaksi aktif yang diikat ketat ke identitas pointer *Pool dan
// tenant konteks saat transaksi dibuka (dual-lock, ADR-025). Berbentuk immutable linked-list
// (prev) agar pembukaan transaksi pada pool lain tidak menimpa scope pool pertama.
type txScope struct {
	pool         *Pool
	tenantID     string
	tx           *Tx
	rollbackOnly atomic.Bool
	prev         *txScope
}

// WithoutTx mengembalikan turunan ctx yang menyembunyikan seluruh scope transaksi aktif,
// sambil tetap mempertahankan AuthContext (PreserveAuth) dan TenantFrom(ctx).
// Dipakai jalur infrastruktur yang WAJIB berjalan di luar transaksi bisnis pemanggil
// (mis. DDL bootstrap EnsureSchemaLocked, akuisisi lease, atau pencatatan kegagalan
// out-of-band — ADR-025).
func WithoutTx(ctx context.Context) context.Context {
	if ctx == nil {
		return nil
	}
	return port.PreserveAuth(ctx, context.WithValue(ctx, txScopeKey{}, (*txScope)(nil)))
}

func scopeFrom(ctx context.Context) *txScope {
	if ctx == nil {
		return nil
	}
	s, _ := ctx.Value(txScopeKey{}).(*txScope)
	return s
}

// activeScope mencari transaksi aktif di ctx yang secara ketat terikat ke Pool ini DAN
// konsisten dengan tenant di ctx (dual-lock ADR-025). Mengembalikan nil bila tidak ada atau
// milik Pool / tenant lain.
func (p *Pool) activeScope(ctx context.Context) *txScope {
	if p == nil || ctx == nil {
		return nil
	}
	curTenant := port.TenantFrom(ctx)
	for s := scopeFrom(ctx); s != nil; s = s.prev {
		if s.pool == p && (s.tenantID == "" || curTenant == s.tenantID) {
			return s
		}
	}
	return nil
}

// Tx membungkus pgx.Tx agar memenuhi port.DBConn sekaligus menyediakan kontrol
// commit/rollback. Dipakai migration runner dan EnsureSchemaLocked agar atomik.
type Tx struct {
	tx pgx.Tx
}

var _ port.DBConn = (*Tx)(nil)

func (t *Tx) QueryRow(ctx context.Context, sql string, args ...any) port.Row {
	return pgxRow{t.tx.QueryRow(ctx, sql, args...)}
}

func (t *Tx) Query(ctx context.Context, sql string, args ...any) (port.Rows, error) {
	rows, err := t.tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgxRows{rows}, nil
}

func (t *Tx) Exec(ctx context.Context, sql string, args ...any) (port.CommandTag, error) {
	tag, err := t.tx.Exec(ctx, sql, args...)
	return pgxCommandTag{tag}, err
}

func (t *Tx) Commit(ctx context.Context) error   { return t.tx.Commit(ctx) }
func (t *Tx) Rollback(ctx context.Context) error { return t.tx.Rollback(ctx) }

// Begin memulai transaksi INDEPENDEN baru pada pool (sengaja tidak membaca transaksi aktif di
// ctx). Dipakai primitif level-rendah yang membutuhkan koneksi tersendiri (EnsureSchemaLocked,
// migration runner, OutboxRelay). Kode bisnis & repo yang ingin berpartisipasi dalam unit-of-work
// wajib memakai WithinTx.
func (p *Pool) Begin(ctx context.Context) (*Tx, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &Tx{tx: tx}, nil
}

// WithinTx menjalankan fn di dalam satu transaksi Postgres pada Pool ini (ADR-025).
//
// Bila ctx sudah membawa transaksi aktif milik Pool (+ tenant) yang sama, WithinTx melakukan
// flat-join (PROPAGATION_REQUIRED) tanpa membuka koneksi pool kedua dan tanpa SAVEPOINT;
// kegagalan blok dalam menandai transaksi rollback-only sehingga blok terluar menolak commit.
// Panic di dalam fn tetap me-rollback transaksi lalu diteruskan utuh tanpa ditelan.
func (p *Pool) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return p.withinTx(ctx, pgx.TxOptions{}, fn)
}

func (p *Pool) withinTx(ctx context.Context, opts pgx.TxOptions, fn func(ctx context.Context) error) error {
	if fn == nil {
		return errors.New("db: WithinTx fn nil")
	}
	// Flat-join bila sudah ada transaksi aktif milik Pool + tenant ini.
	if s := p.activeScope(ctx); s != nil {
		if s.rollbackOnly.Load() {
			return ErrTxRollbackOnly
		}
		panicked := true
		defer func() {
			if panicked {
				s.rollbackOnly.Store(true)
			}
		}()
		err := fn(ctx)
		panicked = false
		if err != nil {
			s.rollbackOnly.Store(true)
		}
		return err
	}

	pgTx, err := p.pool.BeginTx(ctx, opts)
	if err != nil {
		return err
	}
	tx := &Tx{tx: pgTx}
	committed := false
	defer func() {
		if !committed {
			rbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
			defer cancel()
			_ = tx.Rollback(rbCtx)
		}
	}()

	scope := &txScope{
		pool:     p,
		tenantID: port.TenantFrom(ctx),
		tx:       tx,
		prev:     scopeFrom(ctx),
	}
	txCtx := port.PreserveAuth(ctx, context.WithValue(ctx, txScopeKey{}, scope))

	if err := fn(txCtx); err != nil {
		return err
	}
	if scope.rollbackOnly.Load() {
		return ErrTxRollbackOnly
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	committed = true
	return nil
}
