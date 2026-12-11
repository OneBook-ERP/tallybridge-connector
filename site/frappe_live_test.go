package site

import (
	"context"
	"os"
	"testing"
	"time"
)

// Live test against a real ERPNext site with the Tally ERPNext Sync app installed.
//
//	TALLY_SITE_URL=http://127.0.0.1:8765 TALLY_SITE_TOKEN=key:secret go test ./site -run Live -v
func liveClient(t *testing.T) *Client {
	url, token := os.Getenv("TALLY_SITE_URL"), os.Getenv("TALLY_SITE_TOKEN")
	if url == "" || token == "" {
		t.Skip("set TALLY_SITE_URL and TALLY_SITE_TOKEN to run against a real site")
	}
	return FromToken(url, token)
}

func TestLive_RegisterHeartbeatSync(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if err := c.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	const company = "Go Live Traders"
	var reg map[string]interface{}
	if err := c.Call(ctx, "register", map[string]interface{}{"tally_company": company, "connector_version": "test"}, &reg); err != nil {
		t.Fatalf("register: %v", err)
	}
	if reg["tally_company"] != company {
		t.Fatalf("register returned %v", reg)
	}
	if err := c.Call(ctx, "heartbeat", map[string]interface{}{"tally_company": company, "status": "ONLINE"}, nil); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	var out map[string]interface{}
	batch := map[string]interface{}{"ledgerGroups": []map[string]interface{}{{"Name": "Sundry Debtors", "Parent": "Current Assets"}}}
	if err := c.Call(ctx, "sync_data", map[string]interface{}{"tally_company": company, "batch": batch}, &out); err != nil {
		t.Fatalf("sync_data: %v", err)
	}
	if out["queued"] != float64(1) {
		t.Fatalf("queued = %v", out["queued"])
	}
	// an unknown company is a clear error, not a crash
	if err := c.Call(ctx, "get_config", map[string]interface{}{"tally_company": "Nobody"}, nil); err == nil {
		t.Fatal("expected an error for an unregistered company")
	}
}

func TestLive_BadCredentials(t *testing.T) {
	c := liveClient(t)
	bad := FromToken(c.BaseURL, "wrong:creds")
	if err := bad.Ping(context.Background()); err == nil {
		t.Fatal("expected authentication failure")
	}
}
