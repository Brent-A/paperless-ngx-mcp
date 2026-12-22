package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
)

func TestAgentToolSurface(t *testing.T) {
	srv := NewServer(NewClient("https://example.invalid", "synthetic"), nil)
	expected := []string{
		"document_list", "document_get", "document_metadata", "document_update",
		"document_upload", "document_download", "tag_list", "correspondent_list",
		"document_type_list", "custom_field_list", "task_get", "task_wait",
	}
	tools := srv.ListTools()
	if len(tools) != len(expected) {
		t.Fatalf("got %d tools, want %d", len(tools), len(expected))
	}
	for _, name := range expected {
		if tools[name] == nil {
			t.Errorf("missing allowed tool %s", name)
		}
	}
	request := mcp.CallToolRequest{}
	request.Params.Name = "document_update"
	request.Params.Arguments = map[string]any{"id": 1, "owner": 2}
	called := false
	handler := restrictedAgentArgs(srv)(func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		called = true
		return mcp.NewToolResultText("unexpected"), nil
	})
	result, err := handler(context.Background(), request)
	if err != nil || called || !result.IsError {
		t.Fatal("undeclared ownership argument was not rejected before the handler")
	}
}

func TestAgentUploadRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	t.Setenv("PAPERLESS_MCP_UPLOAD_ROOT", root)
	insidePath := filepath.Join(root, "synthetic.pdf")
	outsidePath := filepath.Join(outside, "synthetic.pdf")
	for _, path := range []string{insidePath, outsidePath} {
		if err := os.WriteFile(path, []byte("%PDF-1.4 synthetic"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	file, err := openAgentUpload(insidePath)
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	if file, err := openAgentUpload(outsidePath); err == nil {
		file.Close()
		t.Fatal("file outside configured root was accepted")
	}
	link := filepath.Join(root, "escape.pdf")
	if err := os.Symlink(outsidePath, link); err == nil {
		if file, err := openAgentUpload(link); err == nil {
			file.Close()
			t.Fatal("symlink escaped configured upload root")
		}
	}
}

func TestAgentOriginalDownloadLink(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/documents/17/metadata/" {
			t.Errorf("unexpected byte-download request: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"original_checksum":"synthetic"}`))
	}))
	defer api.Close()
	request := mcp.CallToolRequest{}
	request.Params.Arguments = map[string]any{"id": float64(17)}
	result, err := handleOriginalDownloadLink(NewClient(api.URL, "synthetic"))(context.Background(), request)
	if err != nil || result.IsError {
		t.Fatalf("link result error: %v", err)
	}
	text := result.Content[0].(mcp.TextContent).Text
	if !strings.Contains(text, "/api/documents/17/download/?original=true") ||
		strings.Contains(text, "Token") || strings.Contains(text, "synthetic") {
		t.Fatal("download link was missing or exposed response/credential data")
	}
}

func TestAgentSanitizedError(t *testing.T) {
	result := apiErrorResult(403, []byte(`{"detail":"private response marker"}`), "GET", "/api/documents/")
	if strings.Contains(result.Content[0].(mcp.TextContent).Text, "private response marker") {
		t.Fatal("upstream error body leaked into MCP output")
	}
	if result, _ := rawJSONResult([]byte("<html>private response marker</html>")); !result.IsError {
		t.Fatal("unexpected non-JSON success was accepted")
	}
}

func TestAgentClearRejectsBeforeHTTPRequest(t *testing.T) {
	called := false
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer api.Close()
	for _, field := range []string{"owner", "content", "storage_path", "archive_serial_number"} {
		request := mcp.CallToolRequest{}
		request.Params.Arguments = map[string]any{"id": float64(17), "clear": []any{field}}
		result, err := handleDocumentUpdate(NewClient(api.URL, "synthetic"))(context.Background(), request)
		if err != nil || !result.IsError || called {
			t.Fatalf("prohibited clear %s was not rejected before HTTP", field)
		}

	}
}

func TestAgentSharedReadDoesNotForceOwnerAndChangeDenialIsPreserved(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/documents/":
			for key := range r.URL.Query() {
				if strings.HasPrefix(key, "owner") {
					t.Errorf("shared read was silently restricted by %s", key)
				}
			}
			w.Write([]byte(`{"count":1,"next":null,"previous":null,"results":[{"id":17,"title":"synthetic"}]}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/documents/17/":
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"detail":"Only owned documents may be changed"}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()
	client := NewClient(api.URL, "synthetic")
	request := mcp.CallToolRequest{}
	request.Params.Arguments = map[string]any{"query": "synthetic"}
	result, err := handleDocumentList(client)(context.Background(), request)
	if err != nil || result.IsError {
		t.Fatal("shared document read failed")
	}
	request.Params.Arguments = map[string]any{"id": float64(17), "title": "synthetic"}
	result, err = handleDocumentUpdate(client)(context.Background(), request)
	if err != nil || !result.IsError {
		t.Fatal("service denial for shared-only update was not preserved")
	}
}
