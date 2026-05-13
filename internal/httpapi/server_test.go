package httpapi

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/StepanK17/log-parser/internal/model"
)

func TestReadHandlersReturnNotFound(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{
			name: "topology",
			path: "/api/v1/topology/123",
		},
		{
			name: "ports",
			path: "/api/v1/port/456",
		},
	}

	server := NewServer(nil, notFoundStorage{}, "data", slog.New(slog.NewTextHandler(io.Discard, nil)))
	handler := server.Routes()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, tt.path, nil)
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if got, want := response.Code, http.StatusNotFound; got != want {
				t.Fatalf("status = %d, want %d; body: %s", got, want, response.Body.String())
			}
		})
	}
}

type notFoundStorage struct{}

func (notFoundStorage) SaveParsedLog(context.Context, string, model.ParsedLog) (int64, error) {
	return 0, nil
}

func (notFoundStorage) SaveFailedLog(context.Context, string, error) (int64, error) {
	return 0, nil
}

func (notFoundStorage) GetLog(context.Context, int64) (model.LogMeta, error) {
	return model.LogMeta{}, sql.ErrNoRows
}

func (notFoundStorage) GetTopology(context.Context, int64) (model.Topology, error) {
	return model.Topology{}, sql.ErrNoRows
}

func (notFoundStorage) GetNode(context.Context, int64) (model.NodeDetails, error) {
	return model.NodeDetails{}, sql.ErrNoRows
}

func (notFoundStorage) GetPortsByNode(context.Context, int64) ([]model.Port, error) {
	return nil, sql.ErrNoRows
}
