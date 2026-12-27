# Installing the GKE MCP Server in Rovo CLI

[Install the GKE MCP server](../../README.md#installation) and make sure `gke-mcp` is on your `PATH`.

Before starting Rovo CLI, check that the intended Google Cloud project is active with `gcloud config get-value project` and [set up Application Default Credentials](https://cloud.google.com/docs/authentication/set-up-adc-local-dev-environment).

Run `rovo mcp` to open `~/.rovo/mcp.json` in your editor. Add the `gke-mcp` entry under `mcpServers`, keeping any existing servers.

```json
{
  "mcpServers": {
    "gke-mcp": {
      "command": "gke-mcp",
      "transport": "stdio"
    }
  }
}
```

Save the file and start a new Rovo CLI session. Run `/mcp` to check the server status and see the available tools.

For more details, see [Rovo CLI's MCP configuration guide](https://community.atlassian.com/forums/discussion/3315222/introducing-rovo-cli-beta).
