package lazada

import (
	"errors"
	"testing"
	"time"
)

func TestPublicationCapabilitiesNeverOfferDuplicateCreate(t *testing.T) {
	submitted := time.Now()
	latestSubmitted := &PublishJob{Operation: publishOperationCreate, SubmittedAt: &submitted}
	cases := []struct {
		name    string
		view    PublicationView
		create  bool
		retry   bool
		update  bool
		enabled bool
		job     *PublishJob
		remote  string
		state   string
	}{
		{name: "fresh", state: "not_exported", enabled: true, create: true},
		{name: "queued", state: "queued", enabled: true},
		{name: "failed before submit", state: "failed", enabled: true, create: true, retry: true},
		{name: "failed after submit", state: "failed", enabled: true, retry: true, job: latestSubmitted},
		{name: "needs reconciliation", state: "needs_reconciliation", enabled: true, retry: true},
		{name: "qc rejected", state: "qc_rejected", enabled: true, retry: true, update: true, remote: "12345"},
		{name: "live", state: "live", enabled: true, update: true, remote: "12345"},
		{name: "superseded", state: "superseded", enabled: true, create: true},
		{name: "writes disabled", state: "failed", enabled: false},
	}
	for _, testCase := range cases {
		view := PublicationView{State: testCase.state, RemoteItemID: testCase.remote, LatestJob: testCase.job}
		applyPublicationCapabilities(&view, testCase.enabled)
		if view.CanCreate != testCase.create || view.CanRetry != testCase.retry || view.CanUpdate != testCase.update {
			t.Errorf("%s: create=%v retry=%v update=%v, want %v/%v/%v",
				testCase.name, view.CanCreate, view.CanRetry, view.CanUpdate,
				testCase.create, testCase.retry, testCase.update)
		}
	}
}

func TestPublicationRetryOperationChoosesOnlySafeAction(t *testing.T) {
	submitted := time.Now()
	cases := []struct {
		name string
		view PublicationView
		want string
	}{
		{name: "no prior request", view: PublicationView{State: "failed"}, want: publishOperationCreate},
		{name: "remote rejection without item", view: PublicationView{State: "failed",
			LatestJob: &PublishJob{Operation: publishOperationCreate, SubmittedAt: &submitted}}, want: publishOperationCreate},
		{name: "unknown outcome without item", view: PublicationView{State: "needs_reconciliation",
			LatestJob: &PublishJob{Operation: publishOperationCreate, SubmittedAt: &submitted}}, want: publishOperationReconcile},
		{name: "remote item", view: PublicationView{State: "needs_reconciliation", RemoteItemID: "12345"},
			want: publishOperationReconcile},
		{name: "previous update", view: PublicationView{State: "failed", RemoteItemID: "12345",
			LatestJob: &PublishJob{Operation: publishOperationUpdate}}, want: publishOperationUpdate},
		{name: "qc rejection updates same item", view: PublicationView{State: "qc_rejected", RemoteItemID: "12345"},
			want: publishOperationUpdate},
		{name: "in progress", view: PublicationView{State: "qc_pending", RemoteItemID: "12345"}, want: ""},
		{name: "live", view: PublicationView{State: "live", RemoteItemID: "12345"}, want: ""},
	}
	for _, testCase := range cases {
		if got := publicationRetryOperation(testCase.view); got != testCase.want {
			t.Errorf("%s: got %q, want %q", testCase.name, got, testCase.want)
		}
	}
}

func TestRemoteProductStateRequiresReadBackEvidence(t *testing.T) {
	cases := []struct {
		status, sub, qc string
		state, nextQC   string
	}{
		{"active", "", "approved", "live", "approved"},
		{"active", "", "", "live", "approved"},
		{"active", "", "pending", "qc_pending", "pending"},
		{"inactive", "", "approved", "inactive", "approved"},
		{"locked", "", "", "qc_rejected", "rejected"},
		{"pending", "", "", "qc_pending", "pending"},
		{"something", "rejected by QC", "", "qc_rejected", "rejected"},
		{"something", "", "approved", "", "approved"},
	}
	for _, testCase := range cases {
		state, qc := remoteProductState(testCase.status, testCase.sub, testCase.qc)
		if state != testCase.state || qc != testCase.nextQC {
			t.Errorf("%s/%s/%s: got %q/%q, want %q/%q", testCase.status, testCase.sub, testCase.qc,
				state, qc, testCase.state, testCase.nextQC)
		}
	}
}

func TestPublishRetryDelayIsBounded(t *testing.T) {
	if got := publishRetryDelay(1); got != 30*time.Second {
		t.Fatalf("first delay: %v", got)
	}
	if got := publishRetryDelay(4); got != 4*time.Minute {
		t.Fatalf("fourth delay: %v", got)
	}
	if got := publishRetryDelay(50); got > time.Hour {
		t.Fatalf("delay is not bounded: %v", got)
	}
}

func TestQCErrorRetryDelayHonorsLazadaRateLimit(t *testing.T) {
	if got := qcErrorRetryDelay(&APIError{Code: "ApiCallLimit"}, 1); got != 30*time.Second {
		t.Fatalf("first rate-limit delay: %v", got)
	}
	if got := qcErrorRetryDelay(&APIError{Code: "ApiCallLimit"}, 10); got != 5*time.Minute {
		t.Fatalf("repeated rate-limit delay should be capped: %v", got)
	}
	if got := qcErrorRetryDelay(errors.New("network"), 1); got != publishQCDelay {
		t.Fatalf("other QC errors should keep the normal delay: %v", got)
	}
}

func TestPublishAPIErrorCodeIsStableAndSafe(t *testing.T) {
	if got := publishAPIErrorCode(nil); got != "" {
		t.Fatalf("nil error: %q", got)
	}
	if got := publishAPIErrorCode(&APIError{Code: "E1004 bad request"}); got != "E1004badrequest" {
		t.Fatalf("unexpected sanitized code: %q", got)
	}
	if got := publishAPIErrorCode(errors.New("network")); got != "LAZADA_UNAVAILABLE" {
		t.Fatalf("generic error: %q", got)
	}
}

func TestProductWriteRejectedLeavesOutcomeUnknownWhenTransportFailed(t *testing.T) {
	if productWriteRejected(&APIError{Code: "TRANSPORT_ERROR"}) {
		t.Fatal("a transport failure must be reconciled, not treated as a rejection")
	}
	if productWriteRejected(&APIError{Code: "CREATE_RESPONSE_WITHOUT_ITEM"}) {
		t.Fatal("a create response without an item id must be reconciled")
	}
	if !productWriteRejected(&APIError{Code: "E1004"}) {
		t.Fatal("a validation error should fail the job")
	}
	if !productWriteRejected(errors.New("validation")) {
		t.Fatal("non-API errors from one-shot product writes are rejections")
	}
}
