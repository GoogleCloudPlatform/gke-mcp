// Copyright 2025 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package cmd wires up the CLI entrypoints for the GKE MCP server.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"time"

	container "cloud.google.com/go/container/apiv1"
	"cloud.google.com/go/container/apiv1/containerpb"
	"github.com/GoogleCloudPlatform/gke-mcp/pkg/apps"
	"github.com/GoogleCloudPlatform/gke-mcp/pkg/config"
	"github.com/GoogleCloudPlatform/gke-mcp/pkg/install"
	"github.com/GoogleCloudPlatform/gke-mcp/pkg/prompts"
	"github.com/GoogleCloudPlatform/gke-mcp/pkg/tools"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/cors"
	"github.com/spf13/cobra"
	"google.golang.org/api/option"
)

const (
	geminiInstructionsURI = "mcp://gke/pkg/install/GEMINI.md"
	mcpAppsExtensionID    = "io.modelcontextprotocol/ui"
)

var (
	version = "(unknown)"

	// command flags
	serverMode        string
	serverHost        string
	serverPort        int
	allowedOrigins    []string
	enableDeleteTools bool

	// rootCmd represents the base command when called without any subcommands
	rootCmd = &cobra.Command{
		Use:   "gke-mcp",
		Short: "An MCP Server for Google Kubernetes Engine",
		Run:   runRootCmd,
	}

	installCmd = &cobra.Command{
		Use:   "install",
		Short: "Install the GKE MCP Server into your AI tool settings.",
	}

	installGeminiCLICmd = &cobra.Command{
		Use:   "gemini-cli",
		Short: "Install the GKE MCP Server into your Gemini CLI settings.",
		Run:   runInstallGeminiCLICmd,
	}

	installCursorCmd = &cobra.Command{
		Use:   "cursor",
		Short: "Install the GKE MCP Server into your Cursor settings.",
		Run:   runInstallCursorCmd,
	}

	installRovoCmd = &cobra.Command{
		Use:   "rovo",
		Short: "Install the GKE MCP Server into your personal Rovo CLI settings.",
		Args:  cobra.NoArgs,
		Run:   runInstallRovoCmd,
	}

	installClaudeDesktopCmd = &cobra.Command{
		Use:   "claude-desktop",
		Short: "Install the GKE MCP Server into your Claude Desktop settings.",
		Run:   runInstallClaudeDesktopCmd,
	}

	installClaudeCodeCmd = &cobra.Command{
		Use:   "claude-code",
		Short: "Install the GKE MCP Server into your Claude Code CLI settings.",
		Run:   runInstallClaudeCodeCmd,
	}

	installDeveloper   bool
	installProjectOnly bool
)

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {
	err := rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}

func init() {
	if bi, ok := debug.ReadBuildInfo(); ok {
		version = bi.Main.Version
	} else {
		log.Printf("Failed to read build info to get version.")
	}

	rootCmd.Flags().StringVar(&serverMode, "server-mode", "stdio", "transport to use for the server: stdio (default) or http")
	rootCmd.Flags().StringVar(&serverHost, "server-host", "127.0.0.1", "server host to use when server-mode is http; defaults to 127.0.0.1")
	rootCmd.Flags().IntVar(&serverPort, "server-port", 8080, "server port to use when server-mode is http; defaults to 8080")
	rootCmd.Flags().StringSliceVar(&allowedOrigins, "allowed-origins", []string{"http://localhost"}, "comma-separated list of allowed Origin headers")
	rootCmd.Flags().BoolVar(&enableDeleteTools, "enable-delete-tools", false, "Enable destructive delete tools (delete_cluster, delete_node_pool)")
	rootCmd.AddCommand(installCmd)

	installCmd.AddCommand(installGeminiCLICmd)
	installCmd.AddCommand(installCursorCmd)
	installCmd.AddCommand(installRovoCmd)
	installCmd.AddCommand(installClaudeDesktopCmd)
	installCmd.AddCommand(installClaudeCodeCmd)

	installGeminiCLICmd.Flags().BoolVarP(&installDeveloper, "developer", "d", false, "Install the MCP Server in developer mode for Gemini CLI")
	installGeminiCLICmd.Flags().BoolVarP(&installProjectOnly, "project-only", "p", false, "Install the MCP Server only for the current project. Please run this in the root directory of your project")

	installCursorCmd.Flags().BoolVarP(&installProjectOnly, "project-only", "p", false, "Install the MCP Server only for the current project. Please run this in the root directory of your project")
	installClaudeCodeCmd.Flags().BoolVarP(&installProjectOnly, "project-only", "p", false, "Install the MCP Server only for the current project. Please run this in the root directory of your project")
}

type startOptions struct {
	serverMode     string
	serverHost     string
	serverPort     int
	allowedOrigins []string
}

func runRootCmd(cmd *cobra.Command, _ []string) {
	opts := startOptions{
		serverMode:     serverMode,
		serverHost:     serverHost,
		serverPort:     serverPort,
		allowedOrigins: allowedOrigins,
	}
	startMCPServer(cmd.Context(), opts)
}

func startMCPServer(ctx context.Context, opts startOptions) {
	c := config.New(version, enableDeleteTools)

	instructions := ""
	if err := adcAuthCheck(ctx, c); err != nil {
		if strings.Contains(err.Error(), "Unauthenticated") {
			log.Printf("GKE API calls requires Application Default Credentials (https://cloud.google.com/docs/authentication/application-default-credentials). Get credentials with `gcloud auth application-default login` before calling MCP tools.")
			instructions += "GKE API calls requires Application Default Credentials (https://cloud.google.com/docs/authentication/application-default-credentials). Get credentials with `gcloud auth application-default login` before calling MCP tools."
		}
	}

	var s *mcp.Server
	s = mcp.NewServer(
		&mcp.Implementation{
			Name:    "GKE MCP Server",
			Version: version,
		},
		&mcp.ServerOptions{
			Instructions: instructions,
			Capabilities: &mcp.ServerCapabilities{
				Tools:     &mcp.ToolCapabilities{ListChanged: true},
				Resources: &mcp.ResourceCapabilities{ListChanged: true},
				Prompts:   &mcp.PromptCapabilities{ListChanged: true},
			},
			InitializedHandler: func(ctx context.Context, req *mcp.InitializedRequest) {
				params := req.Session.InitializeParams()
				if !c.MockMode() && supportsMCPApps(params.Capabilities) {
					log.Println("Verified: Client host supports MCP Apps. Registering apps...")
					if err := apps.InstallApps(ctx, s, c); err != nil {
						log.Printf("Failed to install apps: %v\n", err)
					}
				}
			},
		},
	)

	resource := &mcp.Resource{
		URI:         geminiInstructionsURI,
		Name:        "GEMINI.md",
		Description: "Instructions for how to use the GKE MCP server",
		MIMEType:    "text/markdown",
	}

	s.AddResource(resource, func(_ context.Context, _ *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{
				{
					URI:      geminiInstructionsURI,
					MIMEType: "text/markdown",
					Text:     string(install.GeminiMarkdown),
				},
			},
		}, nil
	})

	if err := prompts.Install(ctx, s, c); err != nil {
		log.Fatalf("Failed to install prompts: %v\n", err)
	}

	if err := tools.Install(ctx, s, c); err != nil {
		log.Fatalf("Failed to install tools: %v\n", err)
	}

	if c.MockMode() {
		log.Println("MockMode active: Installing apps tools synchronously during server startup...")
		if err := apps.InstallApps(ctx, s, c); err != nil {
			log.Fatalf("Failed to install apps tools in MockMode: %v\n", err)
		}
	}

	// start server in the right mode
	log.Printf("Starting GKE MCP Server (%s) in mode '%s'", version, opts.serverMode)
	var err error

	switch opts.serverMode {
	case "stdio":
		tr := &mcp.LoggingTransport{Transport: &mcp.StdioTransport{}, Writer: log.Writer()}
		err = s.Run(ctx, tr)
	case "http":
		mcpHandler := mcp.NewStreamableHTTPHandler(func(_ *http.Request) *mcp.Server {
			return s
		}, nil)

		// Create a new CORS handler
		c := cors.New(cors.Options{
			AllowedOrigins: allowedOrigins,
			Debug:          true, // Enable debug logging to see what the library is doing
		})
		corsHandler := c.Handler(mcpHandler)

		addr := fmt.Sprintf("%s:%d", opts.serverHost, opts.serverPort)
		log.Printf("Listening for HTTP connections on port: %s", addr)
		server := &http.Server{
			Addr:              addr,
			Handler:           corsHandler,
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       5 * time.Second,
			WriteTimeout:      10 * time.Second,
			IdleTimeout:       120 * time.Second,
		}
		err = server.ListenAndServe()
	default:
		log.Printf("Unknown mode '%s', defaulting to 'stdio'", opts.serverMode)
		tr := &mcp.LoggingTransport{Transport: &mcp.StdioTransport{}, Writer: log.Writer()}
		err = s.Run(ctx, tr)
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			log.Printf("Server shutting down.")
		} else {
			log.Printf("Server error: %v\n", err)
		}
	}
}

// supportsMCPApps checks if the client host capabilities include the MCP Apps extension.
func supportsMCPApps(capabilities *mcp.ClientCapabilities) bool {
	if capabilities != nil && capabilities.Extensions != nil {
		_, ok := capabilities.Extensions[mcpAppsExtensionID]
		return ok
	}
	return false
}

func adcAuthCheck(ctx context.Context, c *config.Config) error {
	projectID := c.DefaultProjectID()
	// Can't do a pre-flight check without a default project.
	if projectID == "" {
		return nil
	}

	location := c.DefaultLocation()
	// Without a default location try checking us-central1.
	if location == "" {
		location = "us-central1"
	}

	cmClient, err := container.NewClusterManagerClient(ctx, option.WithUserAgent(c.UserAgent()))
	if err != nil {
		return fmt.Errorf("failed to create cluster manager client: %w", err)
	}
	defer func() {
		if err := cmClient.Close(); err != nil {
			log.Printf("Failed to close cluster manager client: %v\n", err)
		}
	}()

	_, err = cmClient.GetServerConfig(ctx, &containerpb.GetServerConfigRequest{
		Name: fmt.Sprintf("projects/%s/locations/%s", projectID, location),
	})
	return err
}

func installOptions() (*install.Options, error) {
	return install.NewInstallOptions(
		version,
		installProjectOnly,
		installDeveloper,
	)
}

func runInstallGeminiCLICmd(_ *cobra.Command, _ []string) {
	opts, err := installOptions()
	if err != nil {
		log.Fatalf("Failed to get install options: %v", err)
	}

	if err := install.GeminiCLIExtension(opts); err != nil {
		log.Fatalf("Failed to install for gemini-cli: %v", err)
	}
	fmt.Println("Successfully installed GKE MCP server as a gemini-cli extension.")
}

func runInstallCursorCmd(_ *cobra.Command, _ []string) {
	opts, err := installOptions()
	if err != nil {
		log.Fatalf("Failed to get install options: %v", err)
	}

	if err := install.CursorMCPExtension(opts); err != nil {
		log.Fatalf("Failed to install for cursor: %v", err)
	}
	fmt.Println("Successfully installed GKE MCP server as a cursor MCP server.")
}

func runInstallRovoCmd(_ *cobra.Command, _ []string) {
	opts, err := installOptions()
	if err != nil {
		log.Fatalf("Failed to get install options: %v", err)
	}
	if err := install.RovoCLIExtension(opts); err != nil {
		log.Fatalf("Failed to install for Rovo CLI: %v", err)
	}
	fmt.Println("Successfully installed GKE MCP server for Rovo CLI.")
}

func runInstallClaudeDesktopCmd(_ *cobra.Command, _ []string) {
	opts, err := installOptions()
	if err != nil {
		log.Fatalf("Failed to get install options: %v", err)
	}

	if err := install.ClaudeDesktopExtension(opts); err != nil {
		log.Fatalf("Failed to install for Claude Desktop: %v", err)
	}
	fmt.Println("Successfully installed GKE MCP server in Claude Desktop configuration.")
}

func runInstallClaudeCodeCmd(_ *cobra.Command, _ []string) {
	opts, err := installOptions()
	if err != nil {
		log.Fatalf("Failed to get install options: %v", err)
	}

	if err := install.ClaudeCodeExtension(opts); err != nil {
		log.Fatalf("Failed to install for Claude Code: %v", err)
	}

	fmt.Println("Successfully installed GKE MCP server for Claude Code.")
}
