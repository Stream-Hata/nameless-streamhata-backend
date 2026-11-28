package statuspage

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckHTTPWithFallbackUsesInternalEndpoint(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		http.Error(response, "tunnel unavailable", http.StatusServiceUnavailable)
	}))
	defer primary.Close()
	backup := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		response.WriteHeader(http.StatusOK)
	}))
	defer backup.Close()

	service := &Service{http: backup.Client()}
	status := service.checkHTTPWithFallback(t.Context(), "loki", "Loki", primary.URL+"/ready", backup.URL+"/ready")
	if status.State != "operational" {
		t.Fatalf("fallback endpoint should report operational, got %+v", status)
	}
	if !strings.Contains(status.Detail, "резервному адресу") {
		t.Fatalf("status should explain that fallback was used, got %q", status.Detail)
	}
}

func TestCheckHTTPWithFallbackReportsBothFailures(t *testing.T) {
	service := &Service{http: http.DefaultClient}
	status := service.checkHTTPWithFallback(t.Context(), "prometheus", "Prometheus", "http://127.0.0.1:1/-/ready", "http://127.0.0.1:2/-/ready")
	if status.State != "down" {
		t.Fatalf("both failed endpoints should report down, got %+v", status)
	}
	if !strings.Contains(status.Detail, "основной адрес") || !strings.Contains(status.Detail, "резервный адрес") {
		t.Fatalf("status should include both failed checks, got %q", status.Detail)
	}
}
