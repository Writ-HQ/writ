package errtrack

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/Writ-HQ/writ/api/internal/errreport"
	"github.com/Writ-HQ/writ/api/internal/errtrack/errtrackdb"
)

// queueSize is how many occurrences wait to be written before more are
// dropped: an error storm must not hold memory or slow requests.
const queueSize = 256

// writeTimeout bounds one write.
const writeTimeout = 5 * time.Second

// Store is an errreport.Reporter that keeps each report in Writ's own
// tables. Reporting never waits on the database: occurrences go on a
// bounded queue that one goroutine writes, and when it is full they are
// dropped and counted.
type Store struct {
	db          errtrackdb.DBTX
	service     string
	release     string
	environment string
	logger      *slog.Logger
	queue       chan Occurrence
	pending     atomic.Int64
	dropped     atomic.Int64
}

// NewStore starts a Store writing to db (the application pool) for
// service (api or worker), until ctx ends.
func NewStore(ctx context.Context, db errtrackdb.DBTX, service, release, environment string, logger *slog.Logger) *Store {
	s := &Store{
		db: db, service: service, release: release, environment: environment, logger: logger,
		queue: make(chan Occurrence, queueSize),
	}
	go s.run(ctx)
	return s
}

func (s *Store) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			// Shutting down: write what is already queued, then stop.
			for {
				select {
				case o := <-s.queue:
					s.write(ctx, o)
				default:
					return
				}
			}
		case o := <-s.queue:
			s.write(ctx, o)
		}
	}
}

func (s *Store) write(ctx context.Context, o Occurrence) {
	defer s.pending.Add(-1)
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	if _, err := Record(writeCtx, s.db, o); err != nil {
		// Not reported again, or a failing database would loop.
		s.logger.Warn("an error was not recorded", "error", err)
	}
}

func (s *Store) enqueue(c errreport.Captured, tags errreport.Tags) {
	o := Occurrence{
		Service: s.service, Captured: c, Route: tags.Route, JobKind: tags.JobKind,
		Release: s.release, Environment: s.environment, RequestID: tags.RequestID, Status: tags.Status,
		TenantID: parseUUID(tags.TenantID), UserID: parseUUID(tags.UserID),
	}
	s.pending.Add(1)
	select {
	case s.queue <- o:
	default:
		s.pending.Add(-1)
		if n := s.dropped.Add(1); n == 1 || n%100 == 0 {
			s.logger.Warn("errors dropped: the queue is full", "dropped", n)
		}
	}
}

// Error keeps err's type, safe summary and stack.
func (s *Store) Error(_ context.Context, err error, tags errreport.Tags) {
	if err == nil {
		return
	}
	s.enqueue(errreport.CaptureError(err), tags)
}

// Panic keeps a recovered panic's type, safe summary and stack.
func (s *Store) Panic(_ context.Context, value any, trace string, tags errreport.Tags) {
	s.enqueue(errreport.CapturePanic(value, trace), tags)
}

// Flush waits up to timeout for the queue to be written.
func (s *Store) Flush(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for s.pending.Load() > 0 {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return true
}

// Dropped is how many occurrences were dropped because the queue was full.
func (s *Store) Dropped() int64 { return s.dropped.Load() }

func parseUUID(s string) uuid.UUID {
	if !errreport.IsUUID(s) {
		return uuid.Nil
	}
	return uuid.MustParse(s)
}
