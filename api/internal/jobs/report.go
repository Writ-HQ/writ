package jobs

import (
	"context"
	"errors"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/errreport"
)

// errorReporter is River's ErrorHandler: it sends a job's panics, and the
// error of a job that has failed for good, to the error tracker (decision
// 0040), tagged with the job's kind only. A job's arguments are never
// sent. An error River will retry is left to the retry, and a job the
// worker cancelled on purpose is not reported.
type errorReporter struct {
	reporter errreport.Reporter
}

var _ river.ErrorHandler = errorReporter{}

func (h errorReporter) HandleError(ctx context.Context, job *rivertype.JobRow, err error) *river.ErrorHandlerResult {
	var cancel *rivertype.JobCancelError
	if errors.As(err, &cancel) || job.Attempt < job.MaxAttempts {
		return nil
	}
	h.reporter.Error(ctx, err, errreport.Tags{JobKind: job.Kind})
	return nil
}

func (h errorReporter) HandlePanic(ctx context.Context, job *rivertype.JobRow, panicVal any, trace string) *river.ErrorHandlerResult {
	h.reporter.Panic(ctx, panicVal, trace, errreport.Tags{JobKind: job.Kind})
	return nil
}
