package main

import (
	"context"
	"fmt"
	"net/url"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// The service must independently enforce the token's permissions and corpus.
func registerAgentTools(srv *server.MCPServer, client *Client) {
	srv.AddTool(mcp.NewTool("document_list",
		append(documentListFilterOptions(),
			withNumber("page", mcp.Description("Page number")),
			withNumber("page_size", mcp.Description("Page size, at most 100")),
			mcp.WithString("ordering"),
			mcp.WithBoolean("full_content"),
			withNumber("content_snippet_bytes"),
		)...), handleDocumentList(client))
	srv.AddTool(mcp.NewTool("document_get",
		withNumber("id", mcp.Required()),
		mcp.WithBoolean("include_permissions"),
	), handleDocumentGet(client))
	srv.AddTool(mcp.NewTool("document_metadata",
		withNumber("id", mcp.Required()),
	), handleGetByID(client, "/api/documents/%d/metadata/"))
	srv.AddTool(mcp.NewTool("document_update",
		withNumber("id", mcp.Required()),
		mcp.WithString("title"), mcp.WithString("created"),
		withNumber("correspondent"), withNumber("document_type"),
		withJSONArray("tags", mcp.Description("Replaces the complete tag list")),
		withJSONArray("custom_fields", mcp.Description("Replaces the complete custom field list; preserve fields not being changed")),
		withClear("correspondent", "document_type"),
	), handleDocumentUpdate(client))
	srv.AddTool(mcp.NewTool("document_upload",
		append([]mcp.ToolOption{
			mcp.WithString("file_path", mcp.Required(), mcp.Description("PDF inside PAPERLESS_MCP_UPLOAD_ROOT")),
			mcp.WithString("title"), mcp.WithString("created"),
			withNumber("correspondent"), withNumber("document_type"),
			withJSONArray("tags"),
			withCustomFieldIDs("custom_fields"),
		}, waitToolOptions()...)...,
	), handleDocumentUpload(client))
	srv.AddTool(mcp.NewTool("document_download",
		mcp.WithDescription("Return an authenticated original-download URL; never writes or embeds document bytes"),
		withNumber("id", mcp.Required()),
	), handleOriginalDownloadLink(client))
	for _, resource := range []struct{ name, path string }{
		{"tag_list", "/api/tags/"},
		{"correspondent_list", "/api/correspondents/"},
		{"document_type_list", "/api/document_types/"},
		{"custom_field_list", "/api/custom_fields/"},
	} {
		srv.AddTool(mcp.NewTool(resource.name,
			withNumber("page"), withNumber("page_size"),
		), handlePaginatedList(client, resource.path))
	}
	srv.AddTool(mcp.NewTool("task_get",
		mcp.WithString("id", mcp.Required()),
	), handleTaskGet(client))
	srv.AddTool(mcp.NewTool("task_wait",
		mcp.WithString("id", mcp.Required()),
		withNumber("timeout", mcp.Description("Wait timeout in seconds, at most 600")),
	), handleTaskWait(client))
}

func restrictedAgentArgs(srv *server.MCPServer) server.ToolHandlerMiddleware {
	return func(next server.ToolHandlerFunc) server.ToolHandlerFunc {
		return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			tool := srv.GetTool(request.Params.Name)
			if tool == nil {
				return errResult("tool is not available"), nil
			}
			for key := range request.GetArguments() {
				if _, allowed := tool.Tool.InputSchema.Properties[key]; !allowed {
					return errResult("argument is not permitted for this tool"), nil
				}
			}
			return next(ctx, request)
		}
	}
}

func handleOriginalDownloadLink(client *Client) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		id, errRes := getRequiredInt(request, "id")
		if errRes != nil {
			return errRes, nil
		}
		path := fmt.Sprintf("/api/documents/%d/metadata/", id)
		response, err := client.Get(ctx, path, nil)
		if _, failure := doRequestBody(response, err, "GET", path); failure != nil {
			return failure, nil
		}
		link, err := url.Parse(client.baseURL + fmt.Sprintf("/api/documents/%d/download/?original=true", id))
		if err != nil {
			return errResult("invalid download URL"), nil
		}
		return jsonResult(map[string]any{"document_id": id, "original_download_url": link.String(), "requires_authentication": true})
	}
}
