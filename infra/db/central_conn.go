package db

import (
	"context"
	"errors"

	"github.com/huda-salam/pamong/port"
)

// CentralRoutingConn adalah port.DBConn yang SELALU merutekan query ke DB sentral (ADR-005):
// entity ber-Residency=ResidencyCentral (data master/referensi lintas-tenant) hidup di satu
// DB sentral, tidak per-tenant. Pasangan dari TenantRoutingConn (yang route per-tenant dari
// context); dipakai repo entity central lewat app.CentralDB().
//
// Ini menutup DEFERRED(Phase-5.1.2 #1): sebelumnya modul hanya menerima app.DB() ber-routing
// tenant, sehingga repo entity central diam-diam menulis/membaca DB tenant. Kini ada jalur
// eksplisit ke DB sentral tanpa mengubah port.DBConn (tak perlu membawa konteks entity di tiap
// query) — keputusan PR-5.1.2: app.CentralDB() terpisah, bukan DBConn sadar-residency.
//
// Lazy: pool sentral dibuka on-demand oleh TenantConnManager saat query pertama, jadi server
// tetap bisa boot tanpa DB sentral hidup. Tak bergantung tenant di context.
type CentralRoutingConn struct {
	mgr *TenantConnManager
}

// centralDBKey adalah kunci memo konstan untuk CentralRoutingConn (DBKeyer), sengaja ber-prefix
// NUL agar mustahil bertabrakan dengan kunci kosong "" milik *Pool maupun tenant_id sah mana pun.
const centralDBKey = "\x00central"

var (
	_ port.DBConn     = (*CentralRoutingConn)(nil)
	_ port.Transactor = (*CentralRoutingConn)(nil)
	_ port.TxDBConn   = (*CentralRoutingConn)(nil)
	_ TxConn          = (*CentralRoutingConn)(nil)
	_ DBKeyer         = (*CentralRoutingConn)(nil)
)

// NewCentralRoutingConn membungkus TenantConnManager sebagai DBConn yang selalu ke pool sentral.
func NewCentralRoutingConn(mgr *TenantConnManager) *CentralRoutingConn {
	return &CentralRoutingConn{mgr: mgr}
}

// DBKey mengembalikan kunci konstan untuk DB sentral (tidak bergantung tenant di context).
func (c *CentralRoutingConn) DBKey(context.Context) string { return centralDBKey }

// Begin memulai transaksi independen pada pool DB sentral.
func (c *CentralRoutingConn) Begin(ctx context.Context) (*Tx, error) {
	p, err := c.mgr.Central(ctx)
	if err != nil {
		return nil, err
	}
	return p.Begin(ctx)
}

// WithinTx menjalankan fn dalam satu transaksi pada pool DB sentral (ADR-025).
func (c *CentralRoutingConn) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if fn == nil {
		return errors.New("db: WithinTx fn nil")
	}
	p, err := c.mgr.Central(ctx)
	if err != nil {
		return err
	}
	return p.WithinTx(ctx, fn)
}

func (c *CentralRoutingConn) QueryRow(ctx context.Context, sql string, args ...any) port.Row {
	p, err := c.mgr.Central(ctx)
	if err != nil {
		// QueryRow tak bisa mengembalikan error langsung; tunda ke Scan (pola pgx.Row) —
		// errRow didefinisikan di routing_conn.go (paket sama).
		return errRow{err}
	}
	return p.QueryRow(ctx, sql, args...)
}

func (c *CentralRoutingConn) Query(ctx context.Context, sql string, args ...any) (port.Rows, error) {
	p, err := c.mgr.Central(ctx)
	if err != nil {
		return nil, err
	}
	return p.Query(ctx, sql, args...)
}

func (c *CentralRoutingConn) Exec(ctx context.Context, sql string, args ...any) (port.CommandTag, error) {
	p, err := c.mgr.Central(ctx)
	if err != nil {
		return nil, err
	}
	return p.Exec(ctx, sql, args...)
}
