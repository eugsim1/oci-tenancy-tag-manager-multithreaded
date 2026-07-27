package agentapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/oci-tenancy-tag-manager/internal/model"
	"example.com/oci-tenancy-tag-manager/internal/service"
)

type fakeBackend struct {
	executeCalls int
	lastRemove   *model.TagRemove
}

func (f *fakeBackend) TenancyOCID() string {
	return "ocid1.tenancy.test"
}

func (f *fakeBackend) Namespaces(
	_ context.Context,
	execute bool,
) ([]service.NamespaceAction, error) {
	if execute {
		f.executeCalls++
	}
	return []service.NamespaceAction{{Resource: "N", Action: "unchanged"}}, nil
}

func (f *fakeBackend) Discover(context.Context) (model.Inventory, error) {
	return model.Inventory{Version: 1}, nil
}

func (f *fakeBackend) Change(
	_ context.Context,
	_ []string,
	execute bool,
	remove *model.TagRemove,
) (model.ChangeReport, error) {
	if execute {
		f.executeCalls++
	}
	f.lastRemove = remove
	return model.ChangeReport{Execute: execute}, nil
}

func TestHealthAndSecurityHeaders(t *testing.T) {
	server, err := New(&fakeBackend{}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d", response.Code)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing no-store header")
	}
}

func TestPlanAllowedWithoutMutationCredentials(t *testing.T) {
	backend := &fakeBackend{}
	server, _ := New(backend, false, "")
	response := requestJSON(t, server, "/v1/tags/plan", map[string]any{
		"group_names": []string{"dev"},
	}, "")
	if response.Code != http.StatusOK || backend.executeCalls != 0 {
		t.Fatalf("unexpected response %d, execute calls %d", response.Code, backend.executeCalls)
	}
}

func TestMutationDeniedWhenDisabledOrTokenWrong(t *testing.T) {
	backend := &fakeBackend{}
	disabled, _ := New(backend, false, "")
	response := requestJSON(t, disabled, "/v1/tags/apply", map[string]any{
		"group_names":     []string{"dev"},
		"confirm_tenancy": "ocid1.tenancy.test",
	}, "token")
	if response.Code != http.StatusForbidden {
		t.Fatalf("got %d, want 403", response.Code)
	}

	enabled, _ := New(backend, true, "correct-token")
	response = requestJSON(t, enabled, "/v1/tags/apply", map[string]any{
		"group_names":     []string{"dev"},
		"confirm_tenancy": "ocid1.tenancy.test",
	}, "wrong-token")
	if response.Code != http.StatusForbidden || backend.executeCalls != 0 {
		t.Fatalf("unexpected response %d, execute calls %d", response.Code, backend.executeCalls)
	}
}

func TestMutationRequiresExactTenancyAndSucceeds(t *testing.T) {
	backend := &fakeBackend{}
	server, _ := New(backend, true, "correct-token")
	response := requestJSON(t, server, "/v1/tags/apply", map[string]any{
		"group_names":     []string{"dev"},
		"confirm_tenancy": "ocid1.tenancy.other",
	}, "correct-token")
	if response.Code != http.StatusForbidden {
		t.Fatalf("got %d, want 403", response.Code)
	}
	response = requestJSON(t, server, "/v1/tags/apply", map[string]any{
		"group_names":     []string{"dev"},
		"confirm_tenancy": "ocid1.tenancy.test",
	}, "correct-token")
	if response.Code != http.StatusOK || backend.executeCalls != 1 {
		t.Fatalf("unexpected response %d, execute calls %d", response.Code, backend.executeCalls)
	}
}

func TestRemoveRequiresTagAndPassesRemoval(t *testing.T) {
	backend := &fakeBackend{}
	server, _ := New(backend, true, "correct-token")
	response := requestJSON(t, server, "/v1/tags/remove", map[string]any{
		"group_names":     []string{"dev"},
		"confirm_tenancy": "ocid1.tenancy.test",
		"remove": map[string]any{
			"defined": []map[string]string{{"namespace": "N", "key": "K"}},
		},
	}, "correct-token")
	if response.Code != http.StatusOK || backend.lastRemove == nil ||
		backend.lastRemove.Defined[0].Key != "K" {
		t.Fatalf("unexpected response %d or removal %#v", response.Code, backend.lastRemove)
	}
}

func TestUnknownJSONFieldRejected(t *testing.T) {
	server, _ := New(&fakeBackend{}, false, "")
	response := requestJSON(t, server, "/v1/tags/plan", map[string]any{
		"group_names": []string{"dev"},
		"unexpected":  true,
	}, "")
	if response.Code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", response.Code)
	}
}

func requestJSON(
	t *testing.T,
	server *Server,
	path string,
	value any,
	token string,
) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(data))
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("X-Approval-Token", token)
	}
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	return response
}
