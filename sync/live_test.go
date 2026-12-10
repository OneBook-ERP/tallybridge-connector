package sync

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tallybridge/connector/tally"
)

func tallyClientFor(addr string) *tally.Client { return tally.NewClient(tally.WithAddr(addr)) }

// Live loop against a real site: fetch the queued job, run it against a fake Tally, report the result.
//
//	TALLY_SITE_URL=http://127.0.0.1:8765 TALLY_SITE_TOKEN=key:secret TALLY_SITE_COMPANY="E2E Traders" go test ./sync -run Live -v
//
// A job must already be queued (tests/bench_live_helpers.py: make_push_job).
func TestLive_FetchExecuteReport(t *testing.T) {
	url, token, company := os.Getenv("TALLY_SITE_URL"), os.Getenv("TALLY_SITE_TOKEN"), os.Getenv("TALLY_SITE_COMPANY")
	if url == "" || token == "" || company == "" {
		t.Skip("set TALLY_SITE_URL, TALLY_SITE_TOKEN and TALLY_SITE_COMPANY to run against a real site")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	jobs, err := pollJobs(ctx, url, token, company)
	if err != nil {
		t.Fatalf("pollJobs: %v", err)
	}
	if len(jobs) == 0 {
		t.Fatal("no job queued on the site")
	}
	job := jobs[0]
	if len(job.Requests) == 0 || !strings.Contains(job.Requests[len(job.Requests)-1], "<VOUCHER") {
		t.Fatalf("job has no voucher XML: %+v", job)
	}
	client, posted := fakeTally(t, tallyOK, tallyOK)
	res := executeJob(ctx, client, job)
	if res.Status != "SUCCESS" {
		t.Fatalf("executeJob: %+v", res)
	}
	t.Logf("posted %d request(s) to Tally for job %s (%s)", len(*posted), job.JobID, job.VoucherType)
	if err := reportResult(ctx, url, token, company, res); err != nil {
		t.Fatalf("reportResult: %v", err)
	}
}

// Same loop, but the XML is posted to a REAL TallyPrime. Also set TALLY_LIVE_ADDR (e.g. http://localhost:9100).
func TestLive_FetchExecuteReport_RealTally(t *testing.T) {
	url, token, company, addr := os.Getenv("TALLY_SITE_URL"), os.Getenv("TALLY_SITE_TOKEN"), os.Getenv("TALLY_SITE_COMPANY"), os.Getenv("TALLY_LIVE_ADDR")
	if url == "" || token == "" || company == "" || addr == "" {
		t.Skip("set TALLY_SITE_URL, TALLY_SITE_TOKEN, TALLY_SITE_COMPANY and TALLY_LIVE_ADDR")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	jobs, err := pollJobs(ctx, url, token, company)
	if err != nil || len(jobs) == 0 {
		t.Fatalf("pollJobs: %v (%d jobs)", err, len(jobs))
	}
	job := jobs[0]
	for i, r := range job.Requests {
		t.Logf("request %d: %d bytes", i, len(r))
	}
	res := executeJob(ctx, tallyClientFor(addr), job)
	t.Logf("result: status=%s retryable=%v error=%q", res.Status, res.Retryable, res.ErrorMessage)
	if err := reportResult(ctx, url, token, company, res); err != nil {
		t.Fatalf("reportResult: %v", err)
	}
	if res.Status != "SUCCESS" {
		t.Fatalf("Tally did not accept the job: %+v", res)
	}
}
