package sandboxd

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
)

// Server exposes the authenticated yuki-sandboxd HTTP API (:49990) inside a CubeSandbox microVM.
type Server struct {
	authToken string
	shells    *ShellManager
	files     *FileManager
	browser   *BrowserManager
	auditLog  string
	mux       *http.ServeMux
}

// NewServer creates a sandboxd HTTP handler protected by constant-time Bearer token authentication.
func NewServer(authToken string, shells *ShellManager, files *FileManager) *Server {
	s := &Server{
		authToken: strings.TrimSpace(authToken),
		shells:    shells,
		files:     files,
		mux:       http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// WithAuditLog reads AVCs from a deployment-provisioned log when configured.
func (s *Server) WithAuditLog(path string) *Server {
	s.auditLog = path
	return s
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	s.mux.HandleFunc("POST /v1/shells", s.authed(s.handleOpenShell))
	s.mux.HandleFunc("POST /v1/shells/{session_id}/exec", s.authed(s.handleExecShell))
	s.mux.HandleFunc("POST /v1/shells/{session_id}/poll", s.authed(s.handlePollShell))
	s.mux.HandleFunc("POST /v1/shells/{session_id}/interact", s.authed(s.handleInteractShell))

	s.mux.HandleFunc("POST /v1/browser", s.authed(s.handleBrowser))

	s.mux.HandleFunc("POST /v1/files/read", s.authed(s.handleReadFile))
	s.mux.HandleFunc("POST /v1/files/list", s.authed(s.handleListFiles))
	s.mux.HandleFunc("POST /v1/files/write", s.authed(s.handleWriteFile))
	s.mux.HandleFunc("POST /v1/files/edit", s.authed(s.handleEditFile))
	s.mux.HandleFunc("POST /v1/files/import", s.authed(s.handleImportFile))
	s.mux.HandleFunc("POST /v1/files/export", s.authed(s.handleExportFile))
	s.mux.HandleFunc("GET /v1/security/avc", s.authed(s.handleListAVCDenials))
}

func (s *Server) authed(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.authToken != "" {
			got := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.authToken)) != 1 {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
				return
			}
		}
		next(w, r)
	}
}

func (s *Server) handleOpenShell(w http.ResponseWriter, r *http.Request) {
	var req OpenShellRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	resp, err := s.shells.Open(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleExecShell(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("session_id")
	var req ExecShellRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json: " + err.Error()})
		return
	}
	resp, err := s.shells.Exec(r.Context(), sid, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handlePollShell(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("session_id")
	var req PollShellRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	resp, err := s.shells.Poll(r.Context(), sid, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleInteractShell(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("session_id")
	var req InteractShellRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json: " + err.Error()})
		return
	}
	if err := s.shells.Interact(r.Context(), sid, req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleReadFile(w http.ResponseWriter, r *http.Request) {
	var req ReadFileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	resp, err := s.files.ReadFile(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListFiles(w http.ResponseWriter, r *http.Request) {
	var req ListFilesRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	resp, err := s.files.ListFiles(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleWriteFile(w http.ResponseWriter, r *http.Request) {
	var req WriteFileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	resp, err := s.files.WriteFile(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleEditFile(w http.ResponseWriter, r *http.Request) {
	var req EditFileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	resp, err := s.files.EditFile(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleImportFile(w http.ResponseWriter, r *http.Request) {
	var req ImportFileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	resp, err := s.files.ImportFile(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleExportFile(w http.ResponseWriter, r *http.Request) {
	var req ExportFileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	resp, err := s.files.ExportFile(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListAVCDenials(w http.ResponseWriter, _ *http.Request) {
	denials := ReadRecentAVCDenials(s.auditLog, 50)
	writeJSON(w, http.StatusOK, map[string]any{"denials": denials})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
