package workflow

import "context"

// NoopDeadlines adalah Null Object untuk DeadlineScheduler (ADR-024 K5, PR-W7a): SLA dorman.
// Engine tanpa WithDeadlines memakainya, sehingga engine tak perlu memeriksa nil.
//
// Ia sah HANYA sebagai keputusan eksplisit composition root ("modul/tenant ini tak ber-SLA"),
// bukan sebagai pengganti wiring yang terlupa — itu sebabnya ia diekspor: pemakaian yang
// disengaja bisa ditulis terang-terangan, dan tes rakitan bisa menolaknya (lihat
// Engine.SLAWired).
type NoopDeadlines struct{}

// ScheduleDeadline tidak melakukan apa pun.
func (NoopDeadlines) ScheduleDeadline(context.Context, Deadline) error { return nil }

// CancelDeadline tidak melakukan apa pun (idempoten, sesuai kontrak DeadlineScheduler).
func (NoopDeadlines) CancelDeadline(context.Context, string) error { return nil }

func (NoopDeadlines) isNoop() {}

// NoopNotifier adalah Null Object untuk TransitionNotifier (ADR-024 K5, PR-W7a): notifikasi
// transisi dorman. Lihat NoopDeadlines untuk batas pemakaian yang sah.
type NoopNotifier struct{}

// NotifyTransition tidak melakukan apa pun.
func (NoopNotifier) NotifyTransition(context.Context, string, NotifySpec, WorkflowInstance) error {
	return nil
}

func (NoopNotifier) isNoop() {}

// noop menandai Null Object seam; dipakai SLAWired/NotifierWired agar &NoopX{} pun terdeteksi.
// Pembungkus (decorator) di atas no-op TIDAK terdeteksi — batasan yang disengaja.
type noop interface{ isNoop() }

// SLAWired melaporkan apakah engine memegang DeadlineScheduler nyata (bukan NoopDeadlines, termasuk &NoopDeadlines{}).
// Untuk tes rakitan di composition root: "SLA sengaja mati" dan "SLA lupa dipasang" tak lagi
// identik — yang kedua kini bisa ditangkap tanpa menjalankan transisi.
func (e *Engine) SLAWired() bool {
	_, dormant := e.deadlines.(noop)
	return !dormant
}

// NotifierWired melaporkan apakah engine memegang TransitionNotifier nyata (bukan NoopNotifier).
// Lihat SLAWired.
func (e *Engine) NotifierWired() bool {
	_, dormant := e.notifier.(noop)
	return !dormant
}
