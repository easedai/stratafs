# Model Context Protocol

Run `stratafs serve` with your sources configured. The daemon owns the indexes and embedding model. It serves MCP over Streamable HTTP at `http://127.0.0.1:8081/mcp` by default. For clients that launch a local process, `stratafs mcp` serves MCP over stdio and connects to that same daemon. Both commands use `server.mcp_port` (or `STRATAFS_MCP_PORT`); use the same `--config-dir` if your configuration lives outside `~/.stratafs`.

## Connect a client

### Claude Code

```bash
claude mcp add stratafs -- stratafs mcp
```

### Claude Desktop and Cursor

Add the following entry to your client's MCP configuration. Use an absolute path to the binary if the client cannot find `stratafs` on its PATH.

```json
{
  "mcpServers": {
    "stratafs": { "command": "stratafs", "args": ["mcp"] }
  }
}
```

### VS Code

In `.vscode/mcp.json`:

```json
{
  "servers": {
    "stratafs": { "type": "stdio", "command": "stratafs", "args": ["mcp"] }
  }
}
```

## Tools and resources

| Tool | Arguments | Result |
| --- | --- | --- |
| `list_sources` | None | Source paths and MCP resource URIs. |
| `search` | Required `query`; optional `mode`, `limit`, and exact `source` path from `list_sources`. | Ranked matches from the index. The default mode is `hybrid`; use `fulltext` for keyword searches. |
| `get_document` | Indexed `path` returned by search. | The document, indexed content, chunks and metadata. |

Use `resources/list` to discover a source, then `resources/read` with its returned URI to retrieve its index statistics. To check the stdio connection interactively, run `npx @modelcontextprotocol/inspector stratafs mcp` with the daemon running.

## Existing REST routes

These HTTP routes on the same port remain available to existing REST clients:

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/mcp` | Protocol version and advertised capabilities. |
| `GET` / `POST` | `/mcp/search` | Search optimized for agent consumption. |
| `GET` | `/mcp/documents/{path}` | Full-document retrieval. |
| `GET` | `/mcp/resources` | List indexed sources as JSON entries. |

### `GET /mcp`

Protocol info and capabilities:

```bash
curl http://localhost:8081/mcp
```

```json
{
  "protocol": "mcp",
  "version": "1.0.0",
  "capabilities": ["search", "resources"]
}
```

### `GET /mcp/search`

Search optimized for agent consumption. Backed by the same `SearchEngine` as the REST `/search` endpoint, but the response is shaped for LLM context windows. The richer filter / weights surface lives on the REST API — see [Search → REST API](../user-guide/search.md#rest-api).

```bash
curl "http://localhost:8081/mcp/search?q=API+authentication&limit=5"
```

| Parameter | Default | Description |
| --- | --- | --- |
| `q` | _required_ | The query. |
| `limit` | `10` | Cap on results. |

### `GET /mcp/documents/{path}`

Fetch a stored document by its path within an indexed source. The path after `/mcp/documents/` is looked up in the per-source database.

```bash
curl "http://localhost:8081/mcp/documents/docs/auth.md"
```

### `GET /mcp/resources`

Enumerate the sources StrataFS is currently indexing as JSON entries. Each entry carries a `type`, `name`, and `path` so an agent can map the resource back to a search call.

```json
{
  "resources": [
    { "type": "directory", "name": "/Users/you/Documents", "path": "/Users/you/Documents" }
  ]
}
```
