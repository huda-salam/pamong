package domain

import (
	"context"

	"github.com/huda-salam/pamong/port"
)

// Module adalah kontrak yang harus diimplementasi setiap modul bisnis.
// Manifest() mendeklarasikan identitas; Bootstrap() melakukan wiring DI.
type Module interface {
	Manifest() Manifest
	Bootstrap(ctx context.Context, app *App) error
}

// WorkflowRegistry memungkinkan modul mendaftarkan use case sebagai action workflow.
// Action HANYA boleh memanggil use case — tidak ada business logic di dalam action
// (linter: workflow-action-no-logic, CLAUDE.md #6.7).
//
// Parameternya bertipe port.WorkflowAction, bukan `any` (ADR-022): `any` tak punya kontrak
// pemanggilan sama sekali, sehingga engine tak pernah bisa benar-benar memanggil apa yang
// didaftarkan modul — dan itu persis mengapa registry lama hanya menampung tanpa dibaca.
//
// Error dikembalikan (nama ganda, action nil) agar salah-wiring menjatuhkan BOOT, bukan
// muncul sebagai transisi yang gagal di produksi.
type WorkflowRegistry interface {
	RegisterAction(name string, action port.WorkflowAction) error
}

// App adalah DI container framework yang disuntik ke setiap Bootstrap().
// Ia menyediakan akses ke semua port infrastruktur yang sudah terkonfigurasi.
// Modul tidak boleh membuat koneksi sendiri — selalu lewat App.
type App struct {
	db           port.TxDBConn
	centralDB    port.TxDBConn
	publisher    port.EventPublisher
	subscriber   port.EventSubscriber
	sequence     port.SequenceGenerator
	metrics      port.MetricsPort
	storage      port.StoragePort
	userResolver port.UserResolver
	workflow     WorkflowRegistry
	router       port.Router
}

// NewApp membuat instance App. Dipanggil oleh binary utama setelah semua
// infrastructure di-init; hasilnya di-pass ke setiap Module.Bootstrap().
func NewApp(
	db port.TxDBConn,
	centralDB port.TxDBConn,
	pub port.EventPublisher,
	sub port.EventSubscriber,
	seq port.SequenceGenerator,
	metrics port.MetricsPort,
	storage port.StoragePort,
	users port.UserResolver,
	workflow WorkflowRegistry,
	router port.Router,
) *App {
	return &App{
		db:           db,
		centralDB:    centralDB,
		publisher:    pub,
		subscriber:   sub,
		sequence:     seq,
		metrics:      metrics,
		storage:      storage,
		userResolver: users,
		workflow:     workflow,
		router:       router,
	}
}

// DB mengembalikan koneksi DB tenant (per-request routing). Di Bootstrap modul, ia memenuhi
// port.DBConn (untuk repo biasa) sekaligus port.TxDBConn (untuk db.NewRepository).
func (a *App) DB() port.TxDBConn { return a.db }

// CentralDB mengembalikan koneksi ke DB sentral (entity Residency=ResidencyCentral, ADR-005).
// Repo entity central WAJIB dibangun di atas ini, BUKAN DB() yang route per-tenant — tanpa
// pemisahan ini repo central diam-diam menyentuh DB tenant (DEFERRED Phase-5.1.2 #1, ditutup
// PR-5.1.2). Modul dengan entity ResidencyTenant (mayoritas) cukup pakai DB().
func (a *App) CentralDB() port.TxDBConn { return a.centralDB }

// Transactor mengembalikan port.Transactor untuk DB tenant — disuntik ke USE CASE agar use case
// dapat membuka batas transaksi atomik (WithinTx) tanpa pernah terekspos method SQL DBConn
// (ISP & Least Privilege, ADR-025).
func (a *App) Transactor() port.Transactor { return a.db }

// CentralTransactor mengembalikan port.Transactor untuk DB sentral (entity ResidencyCentral).
func (a *App) CentralTransactor() port.Transactor { return a.centralDB }
func (a *App) Publisher() port.EventPublisher     { return a.publisher }
func (a *App) Sequence() port.SequenceGenerator   { return a.sequence }
func (a *App) Metrics() port.MetricsPort          { return a.metrics }
func (a *App) Storage() port.StoragePort          { return a.storage }
func (a *App) UserResolver() port.UserResolver    { return a.userResolver }
func (a *App) Workflow() WorkflowRegistry         { return a.workflow }
func (a *App) Router() port.Router                { return a.router }

// Subscribe mendaftarkan handler untuk satu event. Dipanggil di Bootstrap modul.
func (a *App) Subscribe(event string, handler port.EventHandler) {
	if a.subscriber != nil {
		_ = a.subscriber.Subscribe(event, handler)
	}
}
