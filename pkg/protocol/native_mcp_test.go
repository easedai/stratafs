package protocol

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/neul-labs/stratafs/pkg/database"
	"github.com/neul-labs/stratafs/pkg/search"
)

// Only full-text search is used here; creating its shared search engine still
// requires the dimensions of the vector index.
type fixtureModel struct{}

func (fixtureModel) GetDimension() int               { return 2 }
func (fixtureModel) GetModelName() string            { return "fixture" }
func (fixtureModel) Embed(string) ([]float32, error) { return []float32{1, 0}, nil }

func indexedFixture(t *testing.T) *ModelContextProtocol {
	t.Helper()
	databases := make(map[string]*database.DB)
	for _, path := range []string{"/work", "/work-other"} {
		db, err := database.NewDB(filepath.Join(t.TempDir(), "index.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		file, err := db.UpsertFile(path+"/example.txt", "checksum", 18)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.UpsertChunk(file.ID, "shared search term", nil, 0, 18); err != nil {
			t.Fatal(err)
		}
		databases[path] = db
	}
	engine, err := search.NewEngine(databases, fixtureModel{})
	if err != nil {
		t.Fatal(err)
	}
	return NewModelContextProtocol(databases, engine, 0)
}

func exerciseTools(t *testing.T, transport mcp.Transport) {
	t.Helper()
	ctx := t.Context()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	var names []string
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"get_document", "list_sources", "search"}) {
		t.Fatalf("tools: %v", names)
	}
	call := func(name string, args map[string]any, out any) {
		t.Helper()
		r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if r.IsError || len(r.Content) != 1 {
			t.Fatalf("%s: %+v", name, r)
		}
		if err := json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), out); err != nil {
			t.Fatal(err)
		}
	}
	var hits search.SearchResponse
	call("search", map[string]any{"query": "shared", "mode": "fulltext", "limit": 1, "source": "/work"}, &hits)
	if hits.Total != 1 || len(hits.Results) != 1 || hits.Results[0].FilePath != "/work/example.txt" {
		t.Fatalf("scoped search: %+v", hits)
	}
	var doc search.DocumentResponse
	call("get_document", map[string]any{"path": hits.Results[0].FilePath}, &doc)
	if doc.File.Content != "shared search term" {
		t.Fatalf("document: %+v", doc)
	}
	var listing struct{ Sources []indexedSource }
	call("list_sources", nil, &listing)
	if len(listing.Sources) != 2 || listing.Sources[0].Path != "/work" {
		t.Fatalf("sources: %+v", listing)
	}
	resources, err := session.ListResources(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(resources.Resources) != 2 {
		t.Fatalf("resources: %+v", resources)
	}
	contents, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: listing.Sources[0].URI})
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		Path  string
		Stats database.DatabaseStats
	}
	if len(contents.Contents) != 1 || json.Unmarshal([]byte(contents.Contents[0].Text), &info) != nil || info.Path != "/work" || info.Stats.ActiveFiles != 1 {
		t.Fatalf("resource: %+v", contents)
	}
	r, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: map[string]any{"query": "shared", "source": "/unknown"}})
	if err != nil || !r.IsError {
		t.Fatalf("unknown source: %+v, %v", r, err)
	}
	missing, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_document", Arguments: map[string]any{"path": "/work/missing.txt"}})
	if err != nil || !missing.IsError {
		t.Fatalf("missing document: %+v, %v", missing, err)
	}
}

func TestNativeMCPStdioHelper(t *testing.T) {
	endpoint := os.Getenv("STRATAFS_MCP_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("only run as the stdio server subprocess")
	}
	if err := RunStdio(t.Context(), endpoint); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// Keep the test runner's PASS message off the stdio protocol stream.
	os.Exit(0)
}

func TestNativeMCP(t *testing.T) {
	service := indexedFixture(t)
	t.Run("in memory", func(t *testing.T) {
		client, server := mcp.NewInMemoryTransports()
		conn, err := service.nativeServer().Connect(t.Context(), server, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		exerciseTools(t, client)
	})
	t.Run("streamable HTTP and legacy discovery", func(t *testing.T) {
		if err := service.Start(); err != nil {
			t.Fatal(err)
		}
		defer service.Stop()
		_, port, err := net.SplitHostPort(service.Addr())
		if err != nil {
			t.Fatal(err)
		}
		endpoint := "http://127.0.0.1:" + port + "/mcp"
		exerciseTools(t, &mcp.StreamableClientTransport{Endpoint: endpoint})
		t.Run("stdio", func(t *testing.T) {
			command := exec.Command(os.Args[0], "-test.run=^TestNativeMCPStdioHelper$")
			command.Env = append(os.Environ(), "STRATAFS_MCP_TEST_ENDPOINT="+endpoint)
			exerciseTools(t, &mcp.CommandTransport{Command: command})
		})
		resp, err := http.Get(endpoint)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var discovery struct{ Protocol string }
		if err := json.NewDecoder(resp.Body).Decode(&discovery); err != nil || discovery.Protocol != "mcp" {
			t.Fatalf("legacy discovery: %+v, %v", discovery, err)
		}
	})
}
