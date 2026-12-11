package reader

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/tallybridge/connector/tally"
)

// Runs against a real TallyPrime. Set TALLY_LIVE_ADDR (e.g. localhost:9100) and TALLY_LIVE_COMPANY.
// TALLY_LIVE_DUMP=<file> writes the vouchers as JSON, in the exact wire format the connector sends to the site.
func TestLiveVouchers(t *testing.T) {
	addr, company := os.Getenv("TALLY_LIVE_ADDR"), os.Getenv("TALLY_LIVE_COMPANY")
	if addr == "" || company == "" {
		t.Skip("TALLY_LIVE_ADDR / TALLY_LIVE_COMPANY not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := tally.NewClient(tally.WithAddr(addr))
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	vs, err := ListDeltaVouchers(ctx, c, company, "", time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("list vouchers: %v", err)
	}
	t.Logf("%d vouchers", len(vs))
	for _, v := range vs {
		t.Logf("%s %s %s party=%q guid=%s", v.VoucherTypeName, v.VoucherNumber, v.Date.Format("2006-01-02"), v.PartyLedgerName, v.GUID)
		for _, e := range v.LedgerEntries {
			t.Logf("    %-20s %12.2f deemedPositive=%v party=%v", e.LedgerName, e.Amount, e.IsDeemedPositive, e.IsPartyLedger)
		}
	}
	if p := os.Getenv("TALLY_LIVE_DUMP"); p != "" {
		b, _ := json.MarshalIndent(map[string]any{"vouchers": vs}, "", " ")
		_ = os.WriteFile(p, b, 0o644)
	}
}
