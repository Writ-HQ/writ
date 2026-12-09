package jobs

import (
	"errors"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/Writ-HQ/writ/api/internal/errreport"
)

func TestErrorReporterReportsFinalFailuresAndPanics(t *testing.T) {
	reports := &errreport.Recorder{}
	h := errorReporter{reporter: reports}
	failing := errors.New("sending failed")

	// An error River will retry is not reported.
	h.HandleError(t.Context(), &rivertype.JobRow{Kind: "mail_send", Attempt: 1, MaxAttempts: 25}, failing)
	// A job the worker cancelled on purpose is not reported.
	h.HandleError(t.Context(), &rivertype.JobRow{Kind: "mail_send", Attempt: 25, MaxAttempts: 25}, river.JobCancel(failing))
	if got := reports.Reports(); len(got) != 0 {
		t.Fatalf("reports = %+v, want none", got)
	}

	h.HandleError(t.Context(), &rivertype.JobRow{Kind: "mail_send", Attempt: 25, MaxAttempts: 25,
		EncodedArgs: []byte(`{"person_id":"0b9e3c1d-2a4f-4b6c-9d8e-7f6a5b4c3d2e"}`)}, failing)
	h.HandlePanic(t.Context(), &rivertype.JobRow{Kind: "import_commit", Attempt: 1, MaxAttempts: 25}, "boom", "")

	got := reports.Reports()
	if len(got) != 2 {
		t.Fatalf("reports = %+v, want the final failure and the panic", got)
	}
	if !errors.Is(got[0].Err, failing) || got[0].Tags != (errreport.Tags{JobKind: "mail_send"}) {
		t.Errorf("first report = %+v, want the error tagged with the kind only", got[0])
	}
	if got[1].Panic != "boom" || got[1].Tags != (errreport.Tags{JobKind: "import_commit"}) {
		t.Errorf("second report = %+v, want the panic tagged with the kind only", got[1])
	}
}
