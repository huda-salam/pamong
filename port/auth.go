package port

import (
	"context"

	"github.com/google/uuid"
)

// AuthContext membawa identitas actor, tenant, dan context pembatalan.
// Use case menerima AuthContext sebagai pengganti context.Context biasa;
// ia memenuhi context.Context sehingga bisa diteruskan ke port lain (repo, seq, dsb).
type AuthContext interface {
	context.Context

	PersonID() uuid.UUID
	Persona() string
	EmploymentStatus() string
	TenantID() string
	HasRole(role string) bool
	HasCentralRole(role string) bool
	RequirePermission(perm string) error
	// RequirePermissionInUnit menegakkan permission DATA-LEVEL (ABAC, PR-2.3.5): selain
	// "punya perm", resource harus berada dalam jangkauan unit kerja actor (unit/subtree/
	// tenant-wide, termasuk lewat delegasi aktif). Dipakai handler yang melayani resource
	// milik unit tertentu; unitID = unit pemilik resource.
	RequirePermissionInUnit(perm string, unitID uuid.UUID) error
	// RequirePermissionInSubtree menegakkan wewenang atas unitID BESERTA SELURUH KETURUNANNYA
	// (ADR-021). Dipakai saat actor memberikan jangkauan subtree kepada orang lain — memberi
	// `include_subtree` atas sebuah unit berarti memberi jangkauan atas turunannya, jadi ia
	// menuntut wewenang yang menjangkau turunan itu, bukan wewenang atas unit itu saja.
	RequirePermissionInSubtree(perm string, unitID uuid.UUID) error
	IsCitizen() bool
	IsCrossTenant() bool
}

// PreserveAuth membungkus derived context agar tetap memenuhi port.AuthContext milik parent
// bila parent adalah AuthContext, sambil meneruskan Value/Deadline/Done/Err ke derived.
//
// Ini krusial bagi pembungkus context seperti WithinTx (ADR-025): context.WithValue(actx, k, v)
// standar Go mengembalikan *context.valueCtx yang menanggalkan interface AuthContext, sehingga
// dekorator hilir (auditedRepo, WorkflowAction, HookFunc) gagal type-assertion atau kehilangan
// nilai context baru (seperti transaksi DB aktif). Bila parent bukan AuthContext, derived
// dikembalikan apa adanya.
func PreserveAuth(parent, derived context.Context) context.Context {
	if derived == nil {
		return nil
	}
	actx, ok := parent.(AuthContext)
	if !ok {
		return derived
	}
	// Unwrap bila parent sendiri sudah authContextWrapper agar rantai pemanggilan nested
	// (mis. WithinTx bertingkat) tidak menumpuk wrapper berlapis.
	if w, ok := actx.(authContextWrapper); ok {
		actx = w.auth
	}
	return authContextWrapper{Context: derived, auth: actx}
}

type authContextWrapper struct {
	context.Context
	auth AuthContext
}

var _ AuthContext = authContextWrapper{}

func (w authContextWrapper) PersonID() uuid.UUID      { return w.auth.PersonID() }
func (w authContextWrapper) Persona() string          { return w.auth.Persona() }
func (w authContextWrapper) EmploymentStatus() string { return w.auth.EmploymentStatus() }
func (w authContextWrapper) TenantID() string         { return w.auth.TenantID() }
func (w authContextWrapper) HasRole(role string) bool { return w.auth.HasRole(role) }
func (w authContextWrapper) HasCentralRole(role string) bool {
	return w.auth.HasCentralRole(role)
}
func (w authContextWrapper) RequirePermission(perm string) error {
	return w.auth.RequirePermission(perm)
}
func (w authContextWrapper) RequirePermissionInUnit(perm string, unitID uuid.UUID) error {
	return w.auth.RequirePermissionInUnit(perm, unitID)
}
func (w authContextWrapper) RequirePermissionInSubtree(perm string, unitID uuid.UUID) error {
	return w.auth.RequirePermissionInSubtree(perm, unitID)
}
func (w authContextWrapper) IsCitizen() bool     { return w.auth.IsCitizen() }
func (w authContextWrapper) IsCrossTenant() bool { return w.auth.IsCrossTenant() }
