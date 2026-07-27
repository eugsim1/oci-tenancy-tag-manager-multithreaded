package agentapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"example.com/oci-tenancy-tag-manager/internal/model"
	"example.com/oci-tenancy-tag-manager/internal/service"
)

type Backend interface {
	TenancyOCID() string
	Namespaces(ctx context.Context, execute bool) ([]service.NamespaceAction, error)
	Discover(ctx context.Context) (model.Inventory, error)
	Change(
		ctx context.Context,
		groupNames []string,
		execute bool,
		remove *model.TagRemove,
	) (model.ChangeReport, error)
}

type Server struct {
	backend       Backend
	allowMutation bool
	approvalToken string
	mux           *http.ServeMux
}

func New(backend Backend, allowMutation bool, approvalToken string) (*Server, error) {
	if backend == nil {
		return nil, fmt.Errorf("backend is required")
	}
	if allowMutation && approvalToken == "" {
		return nil, fmt.Errorf("an approval token is required when mutations are enabled")
	}
	server := &Server{
		backend:       backend,
		allowMutation: allowMutation,
		approvalToken: approvalToken,
		mux:           http.NewServeMux(),
	}
	server.routes()
	return server, nil
}

func (s *Server) Handler() http.Handler {
	return securityHeaders(s.mux)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", func(writer http.ResponseWriter, _ *http.Request) {
		writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
	})
	s.mux.HandleFunc("POST /v1/namespaces/plan", s.handleNamespaces(false))
	s.mux.HandleFunc("POST /v1/namespaces/apply", s.handleNamespaces(true))
	s.mux.HandleFunc("POST /v1/discover", s.handleDiscover)
	s.mux.HandleFunc("POST /v1/tags/plan", s.handleChange(false, false))
	s.mux.HandleFunc("POST /v1/tags/apply", s.handleChange(true, false))
	s.mux.HandleFunc("POST /v1/tags/remove", s.handleChange(true, true))
}

func (s *Server) handleNamespaces(execute bool) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		var input confirmationRequest
		if err := decodeJSON(request, &input); err != nil {
			writeError(writer, http.StatusBadRequest, err)
			return
		}
		if execute {
			if err := s.authorizeMutation(request, input.ConfirmTenancy); err != nil {
				writeError(writer, http.StatusForbidden, err)
				return
			}
		}
		actions, err := s.backend.Namespaces(request.Context(), execute)
		if err != nil {
			writeError(writer, http.StatusBadGateway, err)
			return
		}
		writeJSON(writer, http.StatusOK, map[string]any{"execute": execute, "actions": actions})
	}
}

func (s *Server) handleDiscover(writer http.ResponseWriter, request *http.Request) {
	if err := requireEmptyJSON(request); err != nil {
		writeError(writer, http.StatusBadRequest, err)
		return
	}
	inventory, err := s.backend.Discover(request.Context())
	if err != nil {
		writeError(writer, http.StatusBadGateway, err)
		return
	}
	writeJSON(writer, http.StatusOK, inventory)
}

func (s *Server) handleChange(execute, remove bool) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		var input changeRequest
		if err := decodeJSON(request, &input); err != nil {
			writeError(writer, http.StatusBadRequest, err)
			return
		}
		if len(input.GroupNames) == 0 {
			writeError(writer, http.StatusBadRequest, errors.New("group_names must not be empty"))
			return
		}
		if execute {
			if err := s.authorizeMutation(request, input.ConfirmTenancy); err != nil {
				writeError(writer, http.StatusForbidden, err)
				return
			}
		}
		var removals *model.TagRemove
		if remove {
			if len(input.Remove.Defined) == 0 && len(input.Remove.Freeform) == 0 {
				writeError(writer, http.StatusBadRequest, errors.New("remove must contain at least one tag"))
				return
			}
			removals = &input.Remove
		}
		report, err := s.backend.Change(request.Context(), input.GroupNames, execute, removals)
		if err != nil {
			writeJSON(writer, http.StatusBadGateway, map[string]any{
				"error":  err.Error(),
				"report": report,
			})
			return
		}
		writeJSON(writer, http.StatusOK, report)
	}
}

func (s *Server) authorizeMutation(request *http.Request, tenancy string) error {
	if !s.allowMutation {
		return errors.New("agent-initiated mutations are disabled")
	}
	if tenancy == "" || tenancy != s.backend.TenancyOCID() {
		return errors.New("confirm_tenancy does not match the authenticated tenancy")
	}
	provided := request.Header.Get("X-Approval-Token")
	if len(provided) != len(s.approvalToken) ||
		subtle.ConstantTimeCompare([]byte(provided), []byte(s.approvalToken)) != 1 {
		return errors.New("approval token is missing or invalid")
	}
	return nil
}

type confirmationRequest struct {
	ConfirmTenancy string `json:"confirm_tenancy,omitempty"`
}

type changeRequest struct {
	GroupNames     []string        `json:"group_names"`
	ConfirmTenancy string          `json:"confirm_tenancy,omitempty"`
	Remove         model.TagRemove `json:"remove,omitempty"`
}

func decodeJSON(request *http.Request, target any) error {
	defer request.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(request.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("invalid JSON: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}

func requireEmptyJSON(request *http.Request) error {
	var input map[string]any
	if err := decodeJSON(request, &input); err != nil {
		return err
	}
	if len(input) > 0 {
		return errors.New("request body must be empty or {}")
	}
	return nil
}

func writeError(writer http.ResponseWriter, status int, err error) {
	writeJSON(writer, status, map[string]string{"error": err.Error()})
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		writer.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(request.URL.Path, "/v1/") || request.URL.Path == "/healthz" {
			next.ServeHTTP(writer, request)
			return
		}
		http.NotFound(writer, request)
	})
}
