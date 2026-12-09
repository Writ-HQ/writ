package errreport

import (
	"context"
	"sync"
	"time"
)

// Recorder is a Reporter for tests: it keeps what it is given.
type Recorder struct {
	mu      sync.Mutex
	reports []Recorded
}

// Recorded is one report a Recorder kept.
type Recorded struct {
	Err   error
	Panic any
	Tags  Tags
}

// Error keeps err.
func (r *Recorder) Error(_ context.Context, err error, tags Tags) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reports = append(r.reports, Recorded{Err: err, Tags: tags})
}

// Panic keeps value.
func (r *Recorder) Panic(_ context.Context, value any, _ string, tags Tags) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reports = append(r.reports, Recorded{Panic: value, Tags: tags})
}

// Flush has nothing to wait for.
func (r *Recorder) Flush(time.Duration) bool { return true }

// Reports returns what was reported, in order.
func (r *Recorder) Reports() []Recorded {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Recorded(nil), r.reports...)
}
