package sync

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tallybridge/connector/tally"
)

const (
	tallyOK       = `<RESPONSE><CREATED>1</CREATED><ALTERED>0</ALTERED><ERRORS>0</ERRORS></RESPONSE>`
	tallyReject   = `<RESPONSE><CREATED>0</CREATED><ALTERED>0</ALTERED><ERRORS>1</ERRORS><LINEERROR>Ledger HDFC BANK does not exist</LINEERROR></RESPONSE>`
	tallyExists   = `<RESPONSE><CREATED>0</CREATED><ALTERED>0</ALTERED><ERRORS>1</ERRORS><LINEERROR>Ledger already exists</LINEERROR></RESPONSE>`
	jobMasterXML  = `<ENVELOPE><REPORTNAME>All Masters</REPORTNAME></ENVELOPE>`
	jobVoucherXML = `<ENVELOPE><REPORTNAME>Vouchers</REPORTNAME></ENVELOPE>`
)

// fakeTally answers each posted request with the next canned response and records the bodies.
func fakeTally(t *testing.T, responses ...string) (*tally.Client, *[]string) {
	t.Helper()
	var posted []string
	var n int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		posted = append(posted, string(b))
		i := int(atomic.AddInt32(&n, 1)) - 1
		if i >= len(responses) {
			i = len(responses) - 1
		}
		_, _ = w.Write([]byte(responses[i]))
	}))
	t.Cleanup(srv.Close)
	return tally.NewClient(tally.WithAddr(srv.URL)), &posted
}

func TestExecuteJob_PostsRequestsInOrder(t *testing.T) {
	client, posted := fakeTally(t, tallyOK, tallyOK)
	res := executeJob(context.Background(), client, pendingJob{JobID: "j1", Action: "Create", Requests: []string{jobMasterXML, jobVoucherXML}})
	if res.Status != "SUCCESS" || res.JobID != "j1" || res.Retryable {
		t.Fatalf("result = %+v", res)
	}
	if len(*posted) != 2 || !strings.Contains((*posted)[0], "All Masters") || !strings.Contains((*posted)[1], "Vouchers") {
		t.Fatalf("posted %v", *posted)
	}
}

func TestExecuteJob_TallyRejectionIsFinalAndStopsTheJob(t *testing.T) {
	client, posted := fakeTally(t, tallyReject, tallyOK)
	res := executeJob(context.Background(), client, pendingJob{JobID: "j2", Requests: []string{jobMasterXML, jobVoucherXML}})
	if res.Status != "ERROR" || res.Retryable || !strings.Contains(res.ErrorMessage, "HDFC BANK") {
		t.Fatalf("result = %+v", res)
	}
	if len(*posted) != 1 {
		t.Fatalf("the voucher must not be posted after its master was rejected, posted %d", len(*posted))
	}
	if res.TallyResponse == "" {
		t.Error("the Tally response should be reported for diagnosis")
	}
}

func TestExecuteJob_ExistingMasterIsNotAnError(t *testing.T) {
	client, posted := fakeTally(t, tallyExists, tallyOK)
	res := executeJob(context.Background(), client, pendingJob{JobID: "j3", Requests: []string{jobMasterXML, jobVoucherXML}})
	if res.Status != "SUCCESS" || len(*posted) != 2 {
		t.Fatalf("result = %+v, posted %d", res, len(*posted))
	}
}

func TestExecuteJob_ExistingVoucherIsStillAnError(t *testing.T) {
	client, _ := fakeTally(t, tallyExists)
	res := executeJob(context.Background(), client, pendingJob{JobID: "j4", Requests: []string{jobVoucherXML}})
	if res.Status != "ERROR" {
		t.Fatalf("result = %+v", res)
	}
}

func TestExecuteJob_TallyUnreachableIsRetryable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	addr := srv.URL
	srv.Close() // nothing listening any more
	res := executeJob(context.Background(), tally.NewClient(tally.WithAddr(addr)), pendingJob{JobID: "j5", Requests: []string{jobVoucherXML}})
	if res.Status != "ERROR" || !res.Retryable {
		t.Fatalf("result = %+v", res)
	}
}

func TestExecuteJob_EmptyJob(t *testing.T) {
	res := executeJob(context.Background(), tally.NewClient(), pendingJob{JobID: "j6"})
	if res.Status != "ERROR" || res.Retryable {
		t.Fatalf("result = %+v", res)
	}
}

func TestPollAndReport_RoundTripWithSite(t *testing.T) {
	var gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotPath, gotBody = r.URL.Path, string(b)
		if strings.HasSuffix(r.URL.Path, ".pending_jobs") {
			_, _ = w.Write([]byte(`{"message":[{"jobId":"J1","action":"Create","voucherType":"Sales","guid":"g","requests":["<x/>"]}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"message":{"ok":true}}`))
	}))
	defer srv.Close()

	jobs, err := pollJobs(context.Background(), srv.URL, "k:s", "Acme")
	if err != nil || len(jobs) != 1 || jobs[0].JobID != "J1" || jobs[0].Requests[0] != "<x/>" {
		t.Fatalf("jobs = %+v, err = %v", jobs, err)
	}
	if err := reportResult(context.Background(), srv.URL, "k:s", "Acme", jobResultBody{JobID: "J1", Status: "SUCCESS"}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(gotPath, ".job_result") || !strings.Contains(gotBody, `"tally_company":"Acme"`) || !strings.Contains(gotBody, `"jobId":"J1"`) {
		t.Fatalf("path %q body %q", gotPath, gotBody)
	}
}
