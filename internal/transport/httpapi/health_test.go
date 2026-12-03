package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type fakeReadinessChecker struct {
	pingErr   error
	schemaErr error
}

func (c fakeReadinessChecker) Ping(context.Context) error {
	return c.pingErr
}

func (c fakeReadinessChecker) SchemaCompatible(context.Context) error {
	return c.schemaErr
}

func TestHealthzIsIndependentOfDatabaseReadiness(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := NewRouter(fakeReadinessChecker{pingErr: errors.New("database offline")})
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if !strings.Contains(response.Body.String(), `"status":"ok"`) {
		t.Fatalf("body = %q, want healthy status", response.Body.String())
	}
}

func TestReadyzRequiresDatabaseAndCompatibleSchema(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name       string
		checker    fakeReadinessChecker
		wantStatus int
		wantBody   string
	}{
		{name: "database and schema compatible", wantStatus: http.StatusOK, wantBody: `"status":"ready"`},
		{name: "database unavailable", checker: fakeReadinessChecker{pingErr: errors.New("database offline")}, wantStatus: http.StatusServiceUnavailable, wantBody: `"status":"not_ready"`},
		{name: "schema unavailable", checker: fakeReadinessChecker{schemaErr: errors.New("schema version mismatch")}, wantStatus: http.StatusServiceUnavailable, wantBody: `"status":"not_ready"`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			router := NewRouter(test.checker)
			request := httptest.NewRequest(http.MethodGet, "/readyz", nil)
			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", response.Code, test.wantStatus)
			}
			if !strings.Contains(response.Body.String(), test.wantBody) {
				t.Fatalf("body = %q, want %q", response.Body.String(), test.wantBody)
			}
			if strings.Contains(response.Body.String(), "database offline") || strings.Contains(response.Body.String(), "schema version mismatch") {
				t.Fatalf("readiness error leaked in response: %q", response.Body.String())
			}
		})
	}
}
