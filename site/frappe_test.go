package site

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCall_SendsTokenAndDecodesMessage(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"message":{"queued":3}}`))
	}))
	defer srv.Close()

	var raw map[string]int
	if err := New(srv.URL+"/", "k", "s").Call(context.Background(), "sync_data", map[string]interface{}{"a": 1}, &raw); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "token k:s" {
		t.Errorf("auth = %q", gotAuth)
	}
	if gotPath != "/api/method/tally_erpnext_sync.api.connector.sync_data" {
		t.Errorf("path = %q", gotPath)
	}
	if gotBody["a"] != float64(1) || raw["queued"] != 3 {
		t.Errorf("body %v, decoded %v", gotBody, raw)
	}
}

func TestCall_ReportsFrappeServerMessages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"_server_messages":"[\"{\\\"message\\\": \\\"Tally company X is not registered\\\"}\"]"}`))
	}))
	defer srv.Close()
	err := New(srv.URL, "k", "s").Call(context.Background(), "get_config", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "Tally company X is not registered") {
		t.Fatalf("error = %v", err)
	}
}

func TestCall_NotConfigured(t *testing.T) {
	if err := FromToken("", "").Call(context.Background(), "ping", nil, nil); err == nil {
		t.Fatal("expected an error without a site URL")
	}
}

func TestCall_NonOKStatusIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer srv.Close()
	if err := New(srv.URL, "k", "s").Ping(context.Background()); err == nil {
		t.Fatal("expected an error for HTTP 403")
	}
}
