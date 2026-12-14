package testkit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/huda-salam/pamong/port"
	"github.com/huda-salam/pamong/testkit"
)

func TestMockTransactor_CommitNestedDanPreserveAuth(t *testing.T) {
	tx := testkit.NewMockTransactor()
	actx := testkit.Ctx(t, testkit.WithTenant("pemkot-surabaya"), testkit.WithPermission("surat:buat"))

	err := tx.WithinTx(actx, func(txCtx context.Context) error {
		if !testkit.InMockTx(txCtx) {
			t.Fatal("txCtx harus ditandai berada di dalam MockTransactor")
		}
		a, ok := txCtx.(port.AuthContext)
		if !ok {
			t.Fatal("txCtx harus tetap memenuhi port.AuthContext")
		}
		if err := a.RequirePermission("surat:buat"); err != nil {
			t.Fatalf("permission harus tetap terjaga: %v", err)
		}
		return tx.WithinTx(txCtx, func(innerCtx context.Context) error {
			if _, ok := innerCtx.(port.AuthContext); !ok {
				t.Fatal("innerCtx harus tetap memenuhi port.AuthContext")
			}
			return nil
		})
	})
	if err != nil {
		t.Fatalf("WithinTx gagal: %v", err)
	}
	if tx.Calls != 2 || tx.Commits != 1 || tx.Rollbacks != 0 || tx.MaxDepth != 2 {
		t.Fatalf("statistik salah: calls=%d commits=%d rollbacks=%d maxDepth=%d",
			tx.Calls, tx.Commits, tx.Rollbacks, tx.MaxDepth)
	}
}

func TestMockTransactor_ErrorPanicDanFailInjection(t *testing.T) {
	t.Run("error fn memicu rollback", func(t *testing.T) {
		tx := testkit.NewMockTransactor()
		sentinel := errors.New("gagal bisnis")
		err := tx.WithinTx(context.Background(), func(context.Context) error { return sentinel })
		if !errors.Is(err, sentinel) {
			t.Fatalf("harus kembalikan sentinel, dapat %v", err)
		}
		if tx.Commits != 0 || tx.Rollbacks != 1 {
			t.Fatalf("commits=%d rollbacks=%d", tx.Commits, tx.Rollbacks)
		}
	})

	t.Run("panic tetap diteruskan setelah catat rollback", func(t *testing.T) {
		tx := testkit.NewMockTransactor()
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("panic tidak boleh ditelan")
			}
			if tx.Commits != 0 || tx.Rollbacks != 1 {
				t.Fatalf("commits=%d rollbacks=%d", tx.Commits, tx.Rollbacks)
			}
		}()
		_ = tx.WithinTx(context.Background(), func(context.Context) error { panic("boom") })
	})

	t.Run("FailBegin dan FailCommit", func(t *testing.T) {
		tx := testkit.NewMockTransactor()
		tx.FailBegin = errors.New("db down")
		called := false
		if err := tx.WithinTx(context.Background(), func(context.Context) error {
			called = true
			return nil
		}); !errors.Is(err, tx.FailBegin) {
			t.Fatalf("harus gagal FailBegin, dapat %v", err)
		}
		if called {
			t.Fatal("fn tidak boleh dipanggil saat FailBegin")
		}

		tx2 := testkit.NewMockTransactor()
		tx2.FailCommit = errors.New("commit failed")
		if err := tx2.WithinTx(context.Background(), func(context.Context) error { return nil }); !errors.Is(err, tx2.FailCommit) {
			t.Fatalf("harus gagal FailCommit, dapat %v", err)
		}
		if tx2.Commits != 0 || tx2.Rollbacks != 1 {
			t.Fatalf("commits=%d rollbacks=%d", tx2.Commits, tx2.Rollbacks)
		}
	})
}
