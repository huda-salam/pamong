package workflow_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/huda-salam/pamong/core/workflow"
	"github.com/huda-salam/pamong/testkit"
)

// Seam opsional engine = Null Object (ADR-024 K5): tanpa opsi, engine memegang no-op NYATA,
// bukan nil — dan keadaan itu bisa ditanyakan, sehingga salah-rakit tak menyamar sebagai
// "SLA sengaja mati".

func TestEngine_TanpaOpsi_SeamAdalahNoopTerdeteksi(t *testing.T) {
	eng := workflow.New(workflow.NewMemoryStore(), &dispatchRecord{}, guardAlwaysTrue{})
	if eng.SLAWired() {
		t.Error("engine tanpa WithDeadlines tak boleh melapor SLA terpasang")
	}
	if eng.NotifierWired() {
		t.Error("engine tanpa WithNotifier tak boleh melapor notifier terpasang")
	}
}

func TestEngine_DenganOpsi_SeamTerlaporTerpasang(t *testing.T) {
	eng := workflow.New(workflow.NewMemoryStore(), &dispatchRecord{}, guardAlwaysTrue{},
		workflow.WithDeadlines(testkit.NewMockDeadlineScheduler()),
		workflow.WithNotifier(testkit.NewMockTransitionNotifier()))
	if !eng.SLAWired() || !eng.NotifierWired() {
		t.Errorf("seam terpasang harus terlapor: SLA=%v notifier=%v", eng.SLAWired(), eng.NotifierWired())
	}
}

// Argumen nil = salah-rakit: harus gagal keras, bukan menyamar jadi "SLA sengaja mati".
func TestEngine_OpsiNil_Panic(t *testing.T) {
	for nama, fn := range map[string]func(){
		"WithDeadlines": func() { workflow.WithDeadlines(nil) },
		"WithNotifier":  func() { workflow.WithNotifier(nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s(nil) harus panic", nama)
				}
			}()
			fn()
		}()
	}
}

// State ber-SLA di engine dorman tidak boleh panic (Null Object, bukan nil).
func TestEngine_SeamNoop_StateBerSLATidakPanic(t *testing.T) {
	store := workflow.NewMemoryStore()
	if err := store.Register(defSLA); err != nil {
		t.Fatalf("register: %v", err)
	}
	eng := workflow.New(store, &dispatchRecord{}, guardAlwaysTrue{})
	if _, err := eng.Start(testkit.Ctx(t), defSLA.ID, uuid.New()); err != nil {
		t.Fatalf("Start dengan seam no-op harus sukses: %v", err)
	}
}

// &NoopX{} (pointer) tetap terdeteksi dorman.
func TestEngine_NoopPointer_TerdeteksiDorman(t *testing.T) {
	eng := workflow.New(workflow.NewMemoryStore(), &dispatchRecord{}, guardAlwaysTrue{},
		workflow.WithDeadlines(&workflow.NoopDeadlines{}), workflow.WithNotifier(&workflow.NoopNotifier{}))
	if eng.SLAWired() || eng.NotifierWired() {
		t.Error("&Noop{} harus terlapor dorman")
	}
}
