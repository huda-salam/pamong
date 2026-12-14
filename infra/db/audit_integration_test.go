//go:build integration

package db_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/huda-salam/pamong/core/audit"
	"github.com/huda-salam/pamong/infra/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

func newAuditRepo(t *testing.T) (*db.AuditRepo, *db.Pool, context.Context) {
	t.Helper()
	dsn := os.Getenv("PAMONG_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PAMONG_TEST_DB_DSN tidak diset — lewati integration test")
	}
	ctx := context.Background()
	pgpool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("buka pool: %v", err)
	}
	pool := db.NewPool(pgpool)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS gov.audit_logs`)
		pgpool.Close()
	})
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS gov.audit_logs`); err != nil {
		t.Fatalf("reset: %v", err)
	}
	repo := db.NewAuditRepo(pool)
	if err := repo.EnsureSchema(ctx); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}
	return repo, pool, ctx
}

func TestAuditRepo_AppendAndQuery(t *testing.T) {
	repo, _, ctx := newAuditRepo(t)

	entityID := uuid.New()
	actor := uuid.New()
	entries := []audit.AuditEntry{
		{
			ID: uuid.New(), TenantID: "pemkot-surabaya", Entity: "persuratan.SuratMasuk",
			EntityID: entityID, Action: audit.ActionCreate, ActorID: actor,
			Diff:      []audit.FieldDiff{{Field: "status", Before: nil, After: "draft"}},
			Timestamp: time.Now().Add(-time.Minute),
		},
		{
			ID: uuid.New(), TenantID: "pemkot-surabaya", Entity: "persuratan.SuratMasuk",
			EntityID: entityID, Action: audit.ActionUpdate, ActorID: actor,
			Diff:      []audit.FieldDiff{{Field: "status", Before: "draft", After: "diterima"}},
			Timestamp: time.Now(),
		},
	}
	for _, e := range entries {
		if err := repo.Append(ctx, e); err != nil {
			t.Fatalf("append: %v", err)
		}
	}

	got, err := repo.ByEntity(ctx, "persuratan.SuratMasuk", entityID)
	if err != nil {
		t.Fatalf("byEntity: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("harus 2 entry, dapat %d", len(got))
	}
	// Terurut kronologis: create dulu, lalu update.
	if got[0].Action != audit.ActionCreate || got[1].Action != audit.ActionUpdate {
		t.Fatalf("urutan kronologis salah: %s, %s", got[0].Action, got[1].Action)
	}
	if len(got[1].Diff) != 1 || got[1].Diff[0].Field != "status" || got[1].Diff[0].After != "diterima" {
		t.Fatalf("diff tidak ter-roundtrip: %+v", got[1].Diff)
	}
}

func TestAuditRepo_HashChain_VerifyAndTamper(t *testing.T) {
	repo, pool, ctx := newAuditRepo(t)

	tenant := "pemkot-malang"
	actor := uuid.New()
	for i := 0; i < 3; i++ {
		err := repo.Append(ctx, audit.AuditEntry{
			ID: uuid.New(), TenantID: tenant, Entity: "keuangan.SPM",
			EntityID: uuid.New(), Action: audit.ActionCreate, ActorID: actor,
			Diff:      []audit.FieldDiff{{Field: "nilai", Before: nil, After: i}},
			Timestamp: time.Now(),
		})
		if err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}

	// Chain utuh setelah penulisan normal.
	entries, err := repo.ByTenant(ctx, tenant)
	if err != nil {
		t.Fatalf("byTenant: %v", err)
	}
	if res := audit.VerifyChain(entries); !res.OK {
		t.Fatalf("chain seharusnya utuh, dapat %+v", res)
	}

	// Manipulasi langsung di DB (mengubah konten tanpa memperbarui hash).
	if _, err := pool.Exec(ctx,
		`UPDATE gov.audit_logs SET diff = '[{"field":"nilai","before":null,"after":999}]'::jsonb
		 WHERE tenant_id = $1 AND seq = (SELECT min(seq)+1 FROM gov.audit_logs WHERE tenant_id=$1)`,
		tenant); err != nil {
		t.Fatalf("tamper: %v", err)
	}

	entries, _ = repo.ByTenant(ctx, tenant)
	res := audit.VerifyChain(entries)
	if res.OK {
		t.Fatal("manipulasi langsung di DB harus terdeteksi VerifyChain")
	}
	if res.BrokenAt != 1 {
		t.Fatalf("chain harus putus di entry #1, dapat #%d (%s)", res.BrokenAt, res.Reason)
	}
}

func TestAuditRepo_AppendDalamWithinTx_CommitDanRollback(t *testing.T) {
	repo, pool, ctx := newAuditRepo(t)
	tenant := "pemkot-tx-audit"
	actor := uuid.New()

	mkEntry := func(val string) audit.AuditEntry {
		return audit.AuditEntry{
			ID: uuid.New(), TenantID: tenant, Entity: "keuangan.SPM",
			EntityID: uuid.New(), Action: audit.ActionCreate, ActorID: actor,
			Diff:      []audit.FieldDiff{{Field: "status", Before: nil, After: val}},
			Timestamp: time.Now(),
		}
	}

	// #1: Commit di dalam WithinTx.
	if err := pool.WithinTx(ctx, func(txCtx context.Context) error {
		return repo.Append(txCtx, mkEntry("commit-1"))
	}); err != nil {
		t.Fatalf("WithinTx commit-1: %v", err)
	}

	// #2: Append di dalam WithinTx yang kemudian rollback — jejak audit harus ikut hilang.
	sentinel := errors.New("batal sesudah append")
	err := pool.WithinTx(ctx, func(txCtx context.Context) error {
		if err := repo.Append(txCtx, mkEntry("batal-rollback")); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("harus kembalikan sentinel, dapat %v", err)
	}

	// #3: Commit berikutnya harus tetap merantai utuh ke #1 (tidak terputus oleh seq rollback #2).
	if err := pool.WithinTx(ctx, func(txCtx context.Context) error {
		return repo.Append(txCtx, mkEntry("commit-2"))
	}); err != nil {
		t.Fatalf("WithinTx commit-2: %v", err)
	}

	entries, err := repo.ByTenant(ctx, tenant)
	if err != nil {
		t.Fatalf("byTenant: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("harus 2 entry (rollback tidak boleh tersisa), dapat %d", len(entries))
	}
	if res := audit.VerifyChain(entries); !res.OK {
		t.Fatalf("hash chain harus tetap utuh pasca rollback, dapat %+v", res)
	}
}

// TestAuditRepo_ColdStartDalamWithinTxRollback_TabelTidakHilang membuktikan pemisahan transaksi
// DDL EnsureSchema dari transaksi bisnis WithinTx (ADR-025): saat tabel gov.audit_logs belum ada
// (cold start) dan Append dipanggil di dalam WithinTx yang kemudian ROLLBACK, tabel tetap
// tersimpan di Postgres sehingga SchemaMemo tidak menjadi basi.
// Mutasi D (menjalankan EnsureSchemaLocked menumpang WithinTx) WAJIB membuat test ini gagal.
func TestAuditRepo_ColdStartDalamWithinTxRollback_TabelTidakHilang(t *testing.T) {
	dsn := os.Getenv("PAMONG_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PAMONG_TEST_DB_DSN tidak diset — lewati integration test")
	}
	ctx := context.Background()
	pgpool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("buka pool: %v", err)
	}
	pool := db.NewPool(pgpool)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS gov.audit_logs`)
		pool.Close()
	})
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS gov.audit_logs`); err != nil {
		t.Fatalf("drop awal: %v", err)
	}

	// Repo baru tanpa EnsureSchema awal (cold start, SchemaMemo kosong).
	repo := db.NewAuditRepo(pool)
	tenant := "pemkot-cold-tx"
	actor := uuid.New()

	// Panggilan pertama terjadi DI DALAM WithinTx yang sengaja di-rollback.
	_ = pool.WithinTx(ctx, func(txCtx context.Context) error {
		if err := repo.Append(txCtx, audit.AuditEntry{
			ID: uuid.New(), TenantID: tenant, Entity: "persuratan.Surat",
			EntityID: uuid.New(), Action: audit.ActionCreate, ActorID: actor,
			Diff:      []audit.FieldDiff{{Field: "nomor", Before: nil, After: "001"}},
			Timestamp: time.Now(),
		}); err != nil {
			return err
		}
		return errors.New("paksa rollback transaksi bisnis pertama")
	})

	// Panggilan kedua memakai repo yang SAMA (SchemaMemo sudah done=true). Bila DDL tadi ikut
	// ter-rollback, panggilan ini akan meledak dengan 42P01 relation "gov.audit_logs" does not exist.
	if err := repo.Append(ctx, audit.AuditEntry{
		ID: uuid.New(), TenantID: tenant, Entity: "persuratan.Surat",
		EntityID: uuid.New(), Action: audit.ActionCreate, ActorID: actor,
		Diff:      []audit.FieldDiff{{Field: "nomor", Before: nil, After: "002"}},
		Timestamp: time.Now(),
	}); err != nil {
		t.Fatalf("Append kedua pasca cold-start rollback gagal (DDL ikut ter-rollback?): %v", err)
	}

	entries, err := repo.ByTenant(ctx, tenant)
	if err != nil {
		t.Fatalf("byTenant: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("harus tepat 1 entry dari panggilan kedua, dapat %d", len(entries))
	}
	if res := audit.VerifyChain(entries); !res.OK {
		t.Fatalf("chain harus utuh: %+v", res)
	}
}

// TestAuditRepo_WithinTxParalel_HashChainUtuh membuktikan bahwa N goroutine paralel yang menulis
// audit dari dalam WithinTx pada tenant sama (mulai dari cold start) tetap diserialisasi oleh
// pg_advisory_xact_lock hingga commit terluar tanpa error 23505 maupun fork hash-chain.
func TestAuditRepo_WithinTxParalel_HashChainUtuh(t *testing.T) {
	dsn := os.Getenv("PAMONG_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("PAMONG_TEST_DB_DSN tidak diset — lewati integration test")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.MaxConns = 12
	pgpool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("buka pool: %v", err)
	}
	pool := db.NewPool(pgpool)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS gov.audit_logs`)
		pool.Close()
	})
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS gov.audit_logs`); err != nil {
		t.Fatalf("drop awal: %v", err)
	}

	repo := db.NewAuditRepo(pool)
	tenant := "pemkot-paralel-tx"
	actor := uuid.New()

	const workers = 8
	errs := make([]error, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			errs[idx] = pool.WithinTx(ctx, func(txCtx context.Context) error {
				return repo.Append(txCtx, audit.AuditEntry{
					ID: uuid.New(), TenantID: tenant, Entity: "keuangan.SPM",
					EntityID: uuid.New(), Action: audit.ActionCreate, ActorID: actor,
					Diff:      []audit.FieldDiff{{Field: "seq", Before: nil, After: idx}},
					Timestamp: time.Now(),
				})
			})
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker #%d gagal: %v", i, err)
		}
	}
	entries, err := repo.ByTenant(ctx, tenant)
	if err != nil {
		t.Fatalf("byTenant: %v", err)
	}
	if len(entries) != workers {
		t.Fatalf("harus %d entry, dapat %d", workers, len(entries))
	}
	if res := audit.VerifyChain(entries); !res.OK {
		t.Fatalf("hash chain paralel rusak (fork?): %+v", res)
	}
}
