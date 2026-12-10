package sync

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// ── Group C: sendBatchToCloud — HTTP transport ───────────────────────────────

func TestSendBatchToCloud_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	batch := SyncBatch{
		CompanyID:     "cmp-001",
		BatchID:       "batch-001",
		FromTimestamp: "",
		ToTimestamp:   "20240401120000",
	}

	err := sendBatchToCloud(t.Context(), server.URL, "my-token", batch)
	if err != nil {
		t.Fatalf("sendBatchToCloud: %v", err)
	}
}

func TestSendBatchToCloud_ServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	}))
	defer server.Close()

	batch := SyncBatch{CompanyID: "cmp", BatchID: "b", ToTimestamp: "20240101"}
	err := sendBatchToCloud(t.Context(), server.URL, "token", batch)
	if err == nil {
		t.Error("expected error for HTTP 500, got nil")
	}
}

func TestSendBatchToCloud_AuthHeader(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	batch := SyncBatch{CompanyID: "cmp", BatchID: "b", ToTimestamp: "20240101"}
	_ = sendBatchToCloud(t.Context(), server.URL, "secret-token-xyz", batch)

	if gotAuth != "token secret-token-xyz" {
		t.Errorf("Authorization header: got %q, want %q", gotAuth, "token secret-token-xyz")
	}
}

func TestSendBatchToCloud_BatchPayloadFields(t *testing.T) {
	var envelope struct {
		TallyCompany string    `json:"tally_company"`
		Batch        SyncBatch `json:"batch"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&envelope); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	batch := SyncBatch{
		CompanyID:     "company-abc",
		BatchID:       "batch-xyz",
		FromTimestamp: "20240101000000",
		ToTimestamp:   "20240401000000",
	}
	_ = sendBatchToCloud(t.Context(), server.URL, "key:secret", batch)
	received := envelope.Batch
	if envelope.TallyCompany != "company-abc" {
		t.Errorf("tally_company: got %q", envelope.TallyCompany)
	}

	if received.CompanyID != "company-abc" {
		t.Errorf("CompanyID: got %q", received.CompanyID)
	}
	if received.BatchID != "batch-xyz" {
		t.Errorf("BatchID: got %q", received.BatchID)
	}
	if received.FromTimestamp != "20240101000000" {
		t.Errorf("FromTimestamp: got %q", received.FromTimestamp)
	}
	if received.ToTimestamp != "20240401000000" {
		t.Errorf("ToTimestamp: got %q", received.ToTimestamp)
	}
}

func TestSendBatchToCloud_PostsToSyncDataEndpoint(t *testing.T) {
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	batch := SyncBatch{CompanyID: "c", BatchID: "b", ToTimestamp: "20240101"}
	_ = sendBatchToCloud(t.Context(), server.URL, "key:secret", batch)

	if gotPath != "/api/method/tally_erpnext_sync.api.connector.sync_data" {
		t.Errorf("path: got %q, want .../connector.sync_data", gotPath)
	}
}

func TestSendBatchToCloud_ContentTypeJSON(t *testing.T) {
	var gotCT string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCT = r.Header.Get("Content-Type")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	batch := SyncBatch{CompanyID: "c", BatchID: "b", ToTimestamp: "20240101"}
	_ = sendBatchToCloud(t.Context(), server.URL, "key:secret", batch)

	if gotCT != "application/json" {
		t.Errorf("Content-Type: got %q, want application/json", gotCT)
	}
}
