//go:build integration

package db_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/huda-salam/pamong/core/config"
	"github.com/huda-salam/pamong/infra/db"
	"github.com/huda-salam/pamong/port"
	"github.com/huda-salam/pamong/testkit"
	"github.com/jackc/pgx/v5/pgxpool"
)

func openTxTestPool(t *testing.T, maxConns int32) (*db.Pool, context.Context) {
	t.Helper()
	dsn := os.Getenv("PAMONG_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PAMONG_TEST_DB_DSN tidak diset — lewati integration test")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	if maxConns > 0 {
		cfg.MaxConns = maxConns
	}
	raw, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("buka pool: %v", err)
	}
	pool := db.NewPool(raw)
	t.Cleanup(pool.Close)
	return pool, ctx
}

func setupTxTestTable(t *testing.T, pool *db.Pool, ctx context.Context) {
	t.Helper()
	const ddl = `
CREATE SCHEMA IF NOT EXISTS test_tx;
DROP TABLE IF EXISTS test_tx.items;
CREATE TABLE test_tx.items (
    id   UUID PRIMARY KEY,
    nama TEXT NOT NULL
);`
	if _, err := pool.Exec(ctx, ddl); err != nil {
		t.Fatalf("setup test_tx.items: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS test_tx CASCADE`)
	})
}

func countTxItems(t *testing.T, conn port.DBConn, ctx context.Context) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM test_tx.items`).Scan(&n); err != nil {
		t.Fatalf("count test_tx.items: %v", err)
	}
	return n
}

func TestWithinTx_CommitDanRollback(t *testing.T) {
	pool, ctx := openTxTestPool(t, 4)
	setupTxTestTable(t, pool, ctx)

	// Commit: 2 baris tersimpan atomik.
	if err := pool.WithinTx(ctx, func(txCtx context.Context) error {
		if _, err := pool.Exec(txCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, uuid.New(), "satu"); err != nil {
			return err
		}
		_, err := pool.Exec(txCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, uuid.New(), "dua")
		return err
	}); err != nil {
		t.Fatalf("WithinTx commit gagal: %v", err)
	}
	if n := countTxItems(t, pool, ctx); n != 2 {
		t.Fatalf("harus 2 baris pasca-commit, dapat %d", n)
	}

	// Rollback: error pada langkah kedua membatalkan langkah pertama.
	sentinel := errors.New("gagal langkah 2")
	err := pool.WithinTx(ctx, func(txCtx context.Context) error {
		if _, err := pool.Exec(txCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, uuid.New(), "batal"); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("harus mengembalikan sentinel, dapat %v", err)
	}
	if n := countTxItems(t, pool, ctx); n != 2 {
		t.Fatalf("baris rollback bocor ter-commit: dapat %d", n)
	}
}

// TestWithinTx_NestedFlatJoin_MaxConns1 membuktikan secara mekanis bahwa WithinTx bersarang
// melakukan flat-join pada SATU koneksi yang sama (bila membuka koneksi kedua, pool MaxConns=1
// langsung deadlock). Sekaligus memverifikasi port.AuthContext tetap terjaga di seluruh level.
func TestWithinTx_NestedFlatJoin_MaxConns1(t *testing.T) {
	pool, ctx := openTxTestPool(t, 1)
	setupTxTestTable(t, pool, ctx)

	actx := testkit.Ctx(t, testkit.WithTenant("pemkot-surabaya"), testkit.WithPersonID(uuid.New()))
	err := pool.WithinTx(actx, func(outerCtx context.Context) error {
		if _, ok := outerCtx.(port.AuthContext); !ok {
			t.Fatal("outerCtx harus tetap memenuhi port.AuthContext")
		}
		if _, err := pool.Exec(outerCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, uuid.New(), "outer"); err != nil {
			return err
		}
		return pool.WithinTx(outerCtx, func(innerCtx context.Context) error {
			if _, ok := innerCtx.(port.AuthContext); !ok {
				t.Fatal("innerCtx harus tetap memenuhi port.AuthContext")
			}
			_, err := pool.Exec(innerCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, uuid.New(), "inner")
			return err
		})
	})
	if err != nil {
		t.Fatalf("nested WithinTx pada MaxConns=1 gagal: %v", err)
	}
	if n := countTxItems(t, pool, ctx); n != 2 {
		t.Fatalf("harus 2 baris pasca nested commit, dapat %d", n)
	}
}

// TestWithinTx_RollbackOnly_MenolakCommitWalauErrorDitelan membuktikan tainting rollbackOnly:
// bila blok WithinTx dalam mengembalikan error lalu pemanggil luar keliru mengabaikannya,
// blok terluar tetap membatalkan transaksi dan mengembalikan db.ErrTxRollbackOnly.
func TestWithinTx_RollbackOnly_MenolakCommitWalauErrorDitelan(t *testing.T) {
	pool, ctx := openTxTestPool(t, 2)
	setupTxTestTable(t, pool, ctx)

	err := pool.WithinTx(ctx, func(outerCtx context.Context) error {
		if _, err := pool.Exec(outerCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, uuid.New(), "outer-sebelum"); err != nil {
			return err
		}
		// Pemanggil luar sengaja menelan error blok dalam.
		_ = pool.WithinTx(outerCtx, func(innerCtx context.Context) error {
			if _, err := pool.Exec(innerCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, uuid.New(), "inner-gagal"); err != nil {
				return err
			}
			return errors.New("validasi gagal di blok dalam")
		})
		return nil
	})
	if !errors.Is(err, db.ErrTxRollbackOnly) {
		t.Fatalf("harus gagal ErrTxRollbackOnly, dapat %v", err)
	}
	if n := countTxItems(t, pool, ctx); n != 0 {
		t.Fatalf("transaksi rollback-only tidak boleh meninggalkan baris, dapat %d", n)
	}
}

func TestWithinTx_Panic_RollbackDanPropagasiPanic(t *testing.T) {
	pool, ctx := openTxTestPool(t, 2)
	setupTxTestTable(t, pool, ctx)

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		_ = pool.WithinTx(ctx, func(txCtx context.Context) error {
			if _, err := pool.Exec(txCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, uuid.New(), "sebelum-panic"); err != nil {
				return err
			}
			panic("simulasi panic dalam tx")
		})
	}()
	if recovered != "simulasi panic dalam tx" {
		t.Fatalf("panic harus diteruskan utuh, dapat %v", recovered)
	}
	if n := countTxItems(t, pool, ctx); n != 0 {
		t.Fatalf("baris sebelum panic harus ter-rollback, dapat %d", n)
	}
}

func TestWithinTx_ContextCancel_RollbackBersih(t *testing.T) {
	pool, ctx := openTxTestPool(t, 1)
	setupTxTestTable(t, pool, ctx)

	cancelCtx, cancel := context.WithCancel(ctx)
	err := pool.WithinTx(cancelCtx, func(txCtx context.Context) error {
		if _, err := pool.Exec(txCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, uuid.New(), "batal-cancel"); err != nil {
			return err
		}
		cancel()
		return nil // commit pada context yang sudah batal harus gagal & rollback bersih
	})
	if err == nil {
		t.Fatal("commit pada context yang sudah dibatalkan harus gagal")
	}
	if n := countTxItems(t, pool, ctx); n != 0 {
		t.Fatalf("baris pasca cancel harus ter-rollback, dapat %d", n)
	}
	// Pastikan koneksi tunggal pada MaxConns=1 kembali sehat ke pool.
	if err := pool.WithinTx(ctx, func(txCtx context.Context) error {
		_, err := pool.Exec(txCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, uuid.New(), "sehat-lagi")
		return err
	}); err != nil {
		t.Fatalf("transaksi berikutnya di pool MaxConns=1 harus sukses, dapat: %v", err)
	}
	if n := countTxItems(t, pool, ctx); n != 1 {
		t.Fatalf("harus 1 baris pasca transaksi sehat, dapat %d", n)
	}
}

func TestWithinTx_WithoutTx_KeluarDariTransaksiAktif(t *testing.T) {
	pool, ctx := openTxTestPool(t, 2)
	setupTxTestTable(t, pool, ctx)

	actx := testkit.Ctx(t, testkit.WithTenant("pemkot-surabaya"), testkit.WithPersonID(uuid.New()))
	_ = pool.WithinTx(actx, func(txCtx context.Context) error {
		if _, err := pool.Exec(txCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, uuid.New(), "dalam-tx-batal"); err != nil {
			return err
		}
		outCtx := db.WithoutTx(txCtx)
		if _, ok := outCtx.(port.AuthContext); !ok {
			t.Fatal("WithoutTx harus tetap menjaga AuthContext")
		}
		if port.TenantFrom(outCtx) != "pemkot-surabaya" {
			t.Fatalf("WithoutTx harus menjaga TenantFrom, dapat %q", port.TenantFrom(outCtx))
		}
		if _, err := pool.Exec(outCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, uuid.New(), "luar-tx-tetap"); err != nil {
			return err
		}
		return errors.New("paksa rollback tx luar")
	})

	if n := countTxItems(t, pool, ctx); n != 1 {
		t.Fatalf("hanya baris WithoutTx yang boleh tersimpan (1), dapat %d", n)
	}
}

// TestWithinTx_CrossPool_TidakBocor adalah uji isolasi utama ADR-025 (DoD PR-W7a2 #2):
// query ke poolB menggunakan txCtx milik poolA TIDAK PERNAH memakai *Tx milik poolA.
// Mutasi A (melepas cek s.pool == p di activeScope) WAJIB membuat test ini gagal.
func TestWithinTx_CrossPool_TidakBocor(t *testing.T) {
	poolA, ctx := openTxTestPool(t, 2)
	poolB, _ := openTxTestPool(t, 2)
	setupTxTestTable(t, poolA, ctx)

	idA := uuid.New()
	idB := uuid.New()
	err := poolA.WithinTx(ctx, func(txCtx context.Context) error {
		if _, err := poolA.Exec(txCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, idA, "milik-pool-A"); err != nil {
			return err
		}
		// poolB memakai txCtx yang SAMA — harus tetap auto-commit di poolB, bukan ikut tx poolA.
		if _, err := poolB.Exec(txCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, idB, "milik-pool-B"); err != nil {
			return err
		}
		return errors.New("paksa rollback poolA")
	})
	if err == nil {
		t.Fatal("poolA.WithinTx harus mengembalikan error")
	}

	var adaA, adaB bool
	if err := poolA.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM test_tx.items WHERE id = $1)`, idA).Scan(&adaA); err != nil {
		t.Fatalf("cek idA: %v", err)
	}
	if err := poolA.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM test_tx.items WHERE id = $1)`, idB).Scan(&adaB); err != nil {
		t.Fatalf("cek idB: %v", err)
	}
	if adaA {
		t.Fatal("baris poolA harus ter-rollback")
	}
	if !adaB {
		t.Fatal("baris poolB ikut ter-rollback — transaksi poolA BOCOR ke poolB!")
	}
}

type staticTenantResolver struct {
	info port.TenantInfo
}

func (r staticTenantResolver) Resolve(_ context.Context, tenantID string) (*port.TenantInfo, error) {
	cp := r.info
	cp.TenantID = tenantID
	return &cp, nil
}

// TestWithinTx_TenantSwap_TidakMenumpangTxTenantLain membuktikan penguncian ganda tenantID
// (defense-in-depth ADR-025): bahkan bila dua tenant diarahkan ke DB yang sama (satu *Pool di
// TenantConnManager), mengganti konteks menjadi port.WithTenant(txCtx, "tenant-b") di tengah
// WithinTx "tenant-a" TIDAK boleh menumpang transaksi "tenant-a".
// Mutasi B (melepas cek s.tenantID di activeScope) WAJIB membuat test ini gagal.
func TestWithinTx_TenantSwap_TidakMenumpangTxTenantLain(t *testing.T) {
	dsn := os.Getenv("PAMONG_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PAMONG_TEST_DB_DSN tidak diset — lewati integration test")
	}
	pgcfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cc := pgcfg.ConnConfig
	shared := config.DBConfig{
		Host: cc.Host, Port: int(cc.Port), Name: cc.Database,
		User: cc.User, Password: cc.Password, PoolMax: 4, PoolIdle: 1,
	}
	mgr := db.NewTenantConnManager(
		staticTenantResolver{info: port.TenantInfo{DBName: cc.Database, IsActive: true}},
		shared,
		config.CentralDBConfig{Host: cc.Host, Port: int(cc.Port), Name: cc.Database, User: cc.User, Password: cc.Password},
	)
	t.Cleanup(mgr.Close)

	tenantDB := db.NewTenantRoutingConn(mgr)
	ctx := context.Background()
	p, err := mgr.Tenant(ctx, "tenant-a")
	if err != nil {
		t.Fatalf("buka pool tenant-a: %v", err)
	}
	setupTxTestTable(t, p, ctx)

	idA := uuid.New()
	idB := uuid.New()
	ctxA := port.WithTenant(ctx, "tenant-a")
	_ = tenantDB.WithinTx(ctxA, func(txCtx context.Context) error {
		if _, err := tenantDB.Exec(txCtx, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, idA, "milik-tenant-a"); err != nil {
			return err
		}
		ctxB := port.WithTenant(txCtx, "tenant-b")
		if _, err := tenantDB.Exec(ctxB, `INSERT INTO test_tx.items (id, nama) VALUES ($1, $2)`, idB, "milik-tenant-b"); err != nil {
			return err
		}
		return errors.New("paksa rollback tenant-a")
	})

	var adaA, adaB bool
	if err := p.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM test_tx.items WHERE id = $1)`, idA).Scan(&adaA); err != nil {
		t.Fatalf("cek idA: %v", err)
	}
	if err := p.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM test_tx.items WHERE id = $1)`, idB).Scan(&adaB); err != nil {
		t.Fatalf("cek idB: %v", err)
	}
	if adaA {
		t.Fatal("baris tenant-a harus ter-rollback")
	}
	if !adaB {
		t.Fatal("baris tenant-b ikut ter-rollback — transaksi tenant-a BOCOR ke tenant-b!")
	}
}
