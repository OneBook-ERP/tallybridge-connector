package sync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tallybridge/connector/site"
	"github.com/tallybridge/connector/store"
	"github.com/tallybridge/connector/tally"
	"github.com/tallybridge/connector/tally/parser"
)

// pendingJob is one ERPNext→Tally job. The site has already built the finished Tally import XML;
// Requests are posted to Tally in order (party ledger masters first, then the voucher).
type pendingJob struct {
	JobID       string   `json:"jobId"`
	Action      string   `json:"action"`
	VoucherType string   `json:"voucherType"`
	GUID        string   `json:"guid"`
	Requests    []string `json:"requests"`
}

// jobResultBody is what the connector reports back for a job.
type jobResultBody struct {
	JobID         string `json:"jobId"`
	Status        string `json:"status"` // "SUCCESS" | "ERROR"
	ErrorMessage  string `json:"errorMessage,omitempty"`
	TallyResponse string `json:"tallyResponse,omitempty"`
	// Retryable marks failures that are not Tally's verdict on the data (Tally closed, network):
	// the site queues the job again instead of raising an exception.
	Retryable bool `json:"retryable,omitempty"`
}

// pollInterval is how long to wait between checks for ERP→Tally jobs. The Frappe site answers
// immediately (gunicorn workers must not be held open), so the connector short-polls.
const pollInterval = 10 * time.Second

// PollAndWriteJobs asks the site for ERP→Tally jobs, writes them to Tally, and reports the
// result back. Runs until ctx is cancelled.
func PollAndWriteJobs(ctx context.Context, client *tally.Client, db *store.Store, cloudURL, token, companyID string) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		jobs, err := pollJobs(ctx, cloudURL, token, companyID)
		if err != nil {
			fmt.Printf("Reverse sync: polling jobs failed: %v\n", err)
		}
		for _, job := range jobs {
			result := executeJob(ctx, client, job)
			if reportErr := reportResult(ctx, cloudURL, token, companyID, result); reportErr != nil {
				// The site hands the job out again once it has been "sent" for too long.
				fmt.Printf("Reverse sync: failed to report job result %s: %v\n", job.JobID, reportErr)
			}
		}
		if len(jobs) == 0 || err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(pollInterval):
			}
		}
	}
}

// pollJobs asks the site for pending ERP→Tally jobs.
func pollJobs(ctx context.Context, cloudURL, token, companyID string) ([]pendingJob, error) {
	var jobs []pendingJob
	err := site.FromToken(cloudURL, token).Call(ctx, "pending_jobs", map[string]interface{}{"tally_company": companyID}, &jobs)
	return jobs, err
}

// executeJob posts a job's import XML documents to Tally in order and stops at the first failure.
func executeJob(ctx context.Context, client *tally.Client, job pendingJob) jobResultBody {
	if len(job.Requests) == 0 {
		return jobResultBody{JobID: job.JobID, Status: "ERROR", ErrorMessage: "job has nothing to send"}
	}
	var last string
	for i, body := range job.Requests {
		resp, err := client.Post(ctx, body)
		if err != nil {
			// Tally not reachable / timed out: not a verdict on the data, so let the site retry.
			return jobResultBody{JobID: job.JobID, Status: "ERROR", Retryable: true,
				ErrorMessage: "Tally import HTTP: " + err.Error(), TallyResponse: last}
		}
		last = string(resp)
		result, perr := parser.ParseTallyError(last)
		rejected := perr != nil || result.Errors > 0 || (result.LineError != "" && result.Created == 0 && result.Altered == 0)
		if rejected {
			msg := "Tally error: " + result.LineError
			if perr != nil {
				msg = perr.Error()
			}
			// A master that already exists is fine: the registry on the site just had not seen it yet.
			if isMaster(body) && strings.Contains(strings.ToLower(msg), "already exists") {
				continue
			}
			fmt.Printf("Reverse sync: Tally rejected job %s (request %d/%d): %s\n", job.JobID, i+1, len(job.Requests), msg)
			return jobResultBody{JobID: job.JobID, Status: "ERROR", ErrorMessage: msg, TallyResponse: last}
		}
	}
	fmt.Printf("Reverse sync: %s %s done in Tally (job %s, guid %s)\n", job.Action, job.VoucherType, job.JobID, job.GUID)
	return jobResultBody{JobID: job.JobID, Status: "SUCCESS", TallyResponse: last}
}

func isMaster(requestXML string) bool {
	return strings.Contains(requestXML, "<REPORTNAME>All Masters</REPORTNAME>")
}

// reportResult tells the site how a job turned out.
func reportResult(ctx context.Context, cloudURL, token, companyID string, result jobResultBody) error {
	if result.JobID == "" {
		return errors.New("result has no job id")
	}
	return site.FromToken(cloudURL, token).Call(ctx, "job_result", map[string]interface{}{
		"tally_company": companyID,
		"result":        result,
	}, nil)
}
