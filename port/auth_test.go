package port

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type stubAuthContext struct {
	context.Context
	personID uuid.UUID
	tenantID string
	permErr  error
}

var _ AuthContext = (*stubAuthContext)(nil)

func (s *stubAuthContext) PersonID() uuid.UUID                                { return s.personID }
func (s *stubAuthContext) Persona() string                                    { return "employee" }
func (s *stubAuthContext) EmploymentStatus() string                           { return "asn" }
func (s *stubAuthContext) TenantID() string                                   { return s.tenantID }
func (s *stubAuthContext) HasRole(string) bool                                { return true }
func (s *stubAuthContext) HasCentralRole(string) bool                         { return false }
func (s *stubAuthContext) RequirePermission(string) error                     { return s.permErr }
func (s *stubAuthContext) RequirePermissionInUnit(string, uuid.UUID) error    { return s.permErr }
func (s *stubAuthContext) RequirePermissionInSubtree(string, uuid.UUID) error { return s.permErr }
func (s *stubAuthContext) IsCitizen() bool                                    { return false }
func (s *stubAuthContext) IsCrossTenant() bool                                { return false }

func TestPreserveAuth_MenjagaAuthDanNilaiDerived(t *testing.T) {
	type ctxKey struct{}
	pid := uuid.New()
	sentinel := errors.New("denied")
	base := &stubAuthContext{
		Context:  WithTenant(context.Background(), "pemkot-surabaya"),
		personID: pid,
		tenantID: "pemkot-surabaya",
		permErr:  sentinel,
	}

	cancelCtx, cancel := context.WithCancel(base)
	derived := context.WithValue(cancelCtx, ctxKey{}, "tx-aktif")

	wrapped := PreserveAuth(base, derived)
	actx, ok := wrapped.(AuthContext)
	if !ok {
		t.Fatal("PreserveAuth atas AuthContext harus tetap memenuhi AuthContext")
	}
	if actx.PersonID() != pid || actx.TenantID() != "pemkot-surabaya" {
		t.Fatalf("identitas auth berubah: person=%v tenant=%q", actx.PersonID(), actx.TenantID())
	}
	if !errors.Is(actx.RequirePermission("x:y:z"), sentinel) {
		t.Fatalf("RequirePermission tidak didelegasikan ke auth induk")
	}
	if got := actx.Value(ctxKey{}); got != "tx-aktif" {
		t.Fatalf("nilai context derived hilang: dapat %v", got)
	}
	if got := TenantFrom(actx); got != "pemkot-surabaya" {
		t.Fatalf("TenantFrom hilang setelah PreserveAuth: dapat %q", got)
	}

	cancel()
	if !errors.Is(actx.Err(), context.Canceled) {
		t.Fatalf("pembatalan derived tidak diteruskan: err=%v", actx.Err())
	}
}

func TestPreserveAuth_NestedTidakMenumpukWrapper(t *testing.T) {
	type k1 struct{}
	type k2 struct{}
	base := &stubAuthContext{Context: context.Background(), personID: uuid.New(), tenantID: "t1"}

	w1 := PreserveAuth(base, context.WithValue(base, k1{}, "v1"))
	w2 := PreserveAuth(w1, context.WithValue(w1, k2{}, "v2"))

	wrapper, ok := w2.(authContextWrapper)
	if !ok {
		t.Fatal("w2 harus bertipe authContextWrapper")
	}
	if _, nested := wrapper.auth.(authContextWrapper); nested {
		t.Fatal("wrapper.auth tidak boleh menumpuk authContextWrapper berlapis")
	}
	if wrapper.Value(k1{}) != "v1" || wrapper.Value(k2{}) != "v2" {
		t.Fatalf("nilai nested hilang: k1=%v k2=%v", wrapper.Value(k1{}), wrapper.Value(k2{}))
	}
}

func TestPreserveAuth_NonAuthContext_TetapNonAuth(t *testing.T) {
	type ctxKey struct{}
	base := context.Background()
	derived := context.WithValue(base, ctxKey{}, 42)

	got := PreserveAuth(base, derived)
	if _, ok := got.(AuthContext); ok {
		t.Fatal("non-AuthContext tidak boleh berubah menjadi AuthContext")
	}
	if got.Value(ctxKey{}) != 42 {
		t.Fatalf("nilai derived hilang: %v", got.Value(ctxKey{}))
	}
}
