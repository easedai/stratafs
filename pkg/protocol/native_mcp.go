package protocol

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/neul-labs/stratafs/pkg/search"
)

const implementationVersion = "1.0.0"

type indexedSource struct {
	Path string `json:"path"`
	URI  string `json:"uri"`
}

type searchInput struct {
	Query  string            `json:"query" jsonschema:"Text to search for"`
	Mode   search.SearchMode `json:"mode,omitempty" jsonschema:"Search mode (hybrid, fulltext, vector, faceted or weighted)"`
	Limit  int               `json:"limit,omitempty" jsonschema:"Maximum results (default 10, maximum 100)"`
	Source string            `json:"source,omitempty" jsonschema:"Exact source path returned by list_sources"`
}

type documentInput struct {
	Path string `json:"path" jsonschema:"Indexed document path returned by search"`
}

func newNativeServer() *mcp.Server {
	// An empty index still offers resources/list and returns an empty list.
	return mcp.NewServer(&mcp.Implementation{Name: "stratafs", Version: implementationVersion}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Resources: &mcp.ResourceCapabilities{}},
	})
}

func (service *ModelContextProtocol) nativeServer() *mcp.Server {
	server := newNativeServer()
	sources := make([]indexedSource, 0, len(service.databases))
	for path, db := range service.databases {
		uri := "stratafs://source?" + url.Values{"path": {path}}.Encode()
		sources = append(sources, indexedSource{Path: path, URI: uri})
		server.AddResource(&mcp.Resource{URI: uri, Name: path, MIMEType: "application/json"},
			func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
				stats, err := db.GetDatabaseStats()
				if err != nil {
					return nil, err
				}
				data, err := json.Marshal(map[string]any{"path": path, "stats": stats})
				if err != nil {
					return nil, err
				}
				return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "application/json", Text: string(data)}}}, nil
			})
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].Path < sources[j].Path })
	mcp.AddTool(server, &mcp.Tool{Name: "list_sources", Description: "List indexed sources and their resource URIs."},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return nil, map[string]any{"sources": sources}, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "search", Description: "Search the indexed files."},
		func(ctx context.Context, req *mcp.CallToolRequest, in searchInput) (*mcp.CallToolResult, any, error) {
			if in.Query == "" {
				return nil, nil, fmt.Errorf("query is required")
			}
			query := &search.SearchRequest{Query: in.Query, Mode: in.Mode, Limit: in.Limit, IncludeContent: true}
			result, err := service.searchEngine.SearchSource(in.Source, query)
			return nil, result, err
		})
	mcp.AddTool(server, &mcp.Tool{Name: "get_document", Description: "Read an indexed document by path."},
		func(ctx context.Context, req *mcp.CallToolRequest, in documentInput) (*mcp.CallToolResult, any, error) {
			if in.Path == "" {
				return nil, nil, fmt.Errorf("path is required")
			}
			result, err := service.searchEngine.GetDocument(&search.DocumentRequest{FilePath: in.Path, IncludeChunks: true, IncludeMetadata: true})
			return nil, result, err
		})
	return server
}

// RunStdio exposes the daemon's advertised tools and resources to a local
// stdio client. Only the daemon opens indexes and initializes embedding models.
func RunStdio(ctx context.Context, endpoint string) error {
	info := &mcp.Implementation{Name: "stratafs", Version: implementationVersion}
	session, err := mcp.NewClient(info, nil).Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint}, nil)
	if err != nil {
		return fmt.Errorf("connect to StrataFS daemon at %s (start stratafs serve first): %w", endpoint, err)
	}
	defer session.Close()
	server := newNativeServer()
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			return err
		}
		server.AddTool(tool, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return session.CallTool(ctx, &mcp.CallToolParams{Name: tool.Name, Arguments: request.Params.Arguments})
		})
	}
	for resource, err := range session.Resources(ctx, nil) {
		if err != nil {
			return err
		}
		server.AddResource(resource, func(ctx context.Context, request *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return session.ReadResource(ctx, &mcp.ReadResourceParams{URI: request.Params.URI})
		})
	}
	return server.Run(ctx, &mcp.StdioTransport{})
}
