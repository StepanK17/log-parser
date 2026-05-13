package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/StepanK17/log-parser/internal/model"
	"github.com/StepanK17/log-parser/internal/parser"
)

type Server struct {
	parser  *parser.Parser
	storage Storage
	dataDir string
	logger  *slog.Logger
}

func NewServer(parser *parser.Parser, storage Storage, dataDir string, logger *slog.Logger) *Server {
	return &Server{
		parser:  parser,
		storage: storage,
		dataDir: dataDir,
		logger:  logger,
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("POST /api/v1/parse/", s.handleParse)
	mux.HandleFunc("GET /api/v1/topology/{log_id}", s.handleTopology)
	mux.HandleFunc("GET /api/v1/node/{node_id}", s.handleNode)
	mux.HandleFunc("GET /api/v1/port/{node_id}", s.handlePorts)
	mux.HandleFunc("GET /api/v1/log/{log_id}", s.handleLog)
	return s.loggingMiddleware(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleParse(w http.ResponseWriter, r *http.Request) {
	var request parseRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if strings.TrimSpace(request.Path) == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}

	archivePath, err := s.resolveDataPath(request.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	start := time.Now()
	parsed, err := s.parser.ParseZip(archivePath)
	if err != nil {
		logID, saveErr := s.storage.SaveFailedLog(r.Context(), request.Path, err)
		if saveErr != nil {
			s.logger.Error("save failed log", "path", request.Path, "error", saveErr)
		}
		s.logger.Error("parse archive", "path", request.Path, "error", err)
		writeJSON(w, http.StatusBadRequest, parseErrorResponse{
			Error: err.Error(),
			LogID: logID,
		})
		return
	}

	logID, err := s.storage.SaveParsedLog(r.Context(), request.Path, parsed)
	if err != nil {
		failedLogID, saveErr := s.storage.SaveFailedLog(r.Context(), request.Path, err)
		if saveErr != nil {
			s.logger.Error("save failed log", "path", request.Path, "error", saveErr)
		}
		s.logger.Error("save parsed log", "path", request.Path, "error", err)
		writeJSON(w, http.StatusInternalServerError, parseErrorResponse{
			Error: "save parsed log",
			LogID: failedLogID,
		})
		return
	}

	s.logger.Info(
		"parsed log",
		"log_id", logID,
		"path", request.Path,
		"nodes", len(parsed.Nodes),
		"ports", len(parsed.Ports),
		"duration_ms", time.Since(start).Milliseconds(),
	)
	writeJSON(w, http.StatusOK, parseResponse{LogID: logID})
}

func (s *Server) handleTopology(w http.ResponseWriter, r *http.Request) {
	logID, ok := parsePathID(w, r, "log_id")
	if !ok {
		return
	}

	topology, err := s.storage.GetTopology(r.Context(), logID)
	if err != nil {
		handleStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, topology)
}

func (s *Server) handleLog(w http.ResponseWriter, r *http.Request) {
	logID, ok := parsePathID(w, r, "log_id")
	if !ok {
		return
	}

	meta, err := s.storage.GetLog(r.Context(), logID)
	if err != nil {
		handleStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, meta)
}

func (s *Server) handleNode(w http.ResponseWriter, r *http.Request) {
	nodeID, ok := parsePathID(w, r, "node_id")
	if !ok {
		return
	}

	node, err := s.storage.GetNode(r.Context(), nodeID)
	if err != nil {
		handleStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, node)
}

func (s *Server) handlePorts(w http.ResponseWriter, r *http.Request) {
	nodeID, ok := parsePathID(w, r, "node_id")
	if !ok {
		return
	}

	ports, err := s.storage.GetPortsByNode(r.Context(), nodeID)
	if err != nil {
		handleStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]model.Port{"ports": ports})
}

func (s *Server) resolveDataPath(requestPath string) (string, error) {
	cleanRequestPath := filepath.Clean(requestPath)
	if filepath.IsAbs(cleanRequestPath) || cleanRequestPath == "." || strings.HasPrefix(cleanRequestPath, "..") {
		return "", fmt.Errorf("path must be relative to data directory")
	}

	dataDir, err := filepath.Abs(s.dataDir)
	if err != nil {
		return "", fmt.Errorf("resolve data directory: %w", err)
	}
	archivePath := filepath.Join(dataDir, cleanRequestPath)
	archivePath, err = filepath.Abs(archivePath)
	if err != nil {
		return "", fmt.Errorf("resolve archive path: %w", err)
	}
	if archivePath != dataDir && !strings.HasPrefix(archivePath, dataDir+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes data directory")
	}

	return archivePath, nil
}

func (s *Server) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		s.logger.Info(
			"http request",
			"method", r.Method,
			"path", r.URL.Path,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

func parsePathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	value := r.PathValue(name)
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, name+" must be positive integer")
		return 0, false
	}
	return id, true
}

func handleStorageError(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	writeError(w, http.StatusInternalServerError, "storage error")
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Error("write response", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}

type parseRequest struct {
	Path string `json:"path"`
}

type parseResponse struct {
	LogID int64 `json:"log_id"`
}

type errorResponse struct {
	Error string `json:"error"`
}

type parseErrorResponse struct {
	Error string `json:"error"`
	LogID int64  `json:"log_id,omitempty"`
}

type Storage interface {
	SaveParsedLog(ctx context.Context, sourcePath string, parsed model.ParsedLog) (int64, error)
	SaveFailedLog(ctx context.Context, sourcePath string, parseErr error) (int64, error)
	GetLog(ctx context.Context, id int64) (model.LogMeta, error)
	GetTopology(ctx context.Context, logID int64) (model.Topology, error)
	GetNode(ctx context.Context, nodeID int64) (model.NodeDetails, error)
	GetPortsByNode(ctx context.Context, nodeID int64) ([]model.Port, error)
}
