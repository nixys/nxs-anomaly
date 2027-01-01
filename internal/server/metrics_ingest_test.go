package server

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIngestTransactionMetrics(t *testing.T) {
	m := newMetrics()
	m.observeIngestTransaction(time.Millisecond, 2*time.Millisecond, 3*time.Millisecond)
	resp := httptest.NewRecorder()
	m.handler.ServeHTTP(resp, httptest.NewRequest("GET", "/metrics", nil))
	for _, phase := range []string{"work", "pool", "commit"} {
		if !strings.Contains(resp.Body.String(), `nxs_anomaly_ingest_transaction_seconds_count{phase="`+phase+`"} 1`) {
			t.Fatalf("missing phase %s", phase)
		}
	}
}
