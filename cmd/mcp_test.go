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

package main

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/GoogleCloudPlatform/kubectl-ai/gollm"
	"github.com/GoogleCloudPlatform/kubectl-ai/pkg/mcp"
	"github.com/GoogleCloudPlatform/kubectl-ai/pkg/mcpauth"
	"github.com/GoogleCloudPlatform/kubectl-ai/pkg/tools"
)

func TestKubectlMCPServerHTTPClientIntegration(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	toolset := tools.Tools{}
	toolset.Init()
	toolset.RegisterTool(&stubTool{})

	port := getFreePort(t)
	listenAddress := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))

	workDir := t.TempDir()

	server, err := newKubectlMCPServer(ctx, "", toolset, workDir, false, "streamable-http", listenAddress, mcpauth.Config{})
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- server.Serve(ctx)
	}()

	waitForHTTPServer(t, port)

	select {
	case err := <-serverErr:
		if err != nil {
			t.Fatalf("server exited early: %v", err)
		}
	default:
	}

	clientConfig := mcp.ClientConfig{
		Name:         "test-client",
		URL:          fmt.Sprintf("http://127.0.0.1:%d/mcp", port),
		UseStreaming: true,
		Timeout:      5,
	}

	client := mcp.NewClient(clientConfig)

	connectCtx, connectCancel := context.WithTimeout(ctx, 5*time.Second)
	defer connectCancel()

	t.Log("connecting client")

	if err := client.Connect(connectCtx); err != nil {
		t.Fatalf("failed to connect client to MCP server: %v", err)
	}
	defer func() {
		if err := client.Close(); err != nil {
			t.Errorf("failed to close MCP client: %v", err)
		}
	}()

	toolsCtx, toolsCancel := context.WithTimeout(ctx, 5*time.Second)
	defer toolsCancel()

	t.Log("listing tools")

	availableTools, err := client.ListTools(toolsCtx)
	if err != nil {
		t.Fatalf("failed to list tools from MCP server: %v", err)
	}

	t.Logf("retrieved %d tool(s)", len(availableTools))

	if !toolExists("stub", availableTools) {
		t.Fatalf("expected to find stub tool, got %v", availableTools)
	}

	cancel()

	select {
	case <-serverErr:
	case <-time.After(500 * time.Millisecond):
	}
}

func waitForHTTPServer(t *testing.T, port int) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	address := fmt.Sprintf("127.0.0.1:%d", port)

	for {
		conn, err := net.DialTimeout("tcp", address, 100*time.Millisecond)
		if err == nil {
			conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("server did not start listening on %s: %v", address, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func getFreePort(t *testing.T) int {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to acquire free port: %v", err)
	}
	defer l.Close()

	return l.Addr().(*net.TCPAddr).Port
}

func toolExists(name string, tools []mcp.Tool) bool {
	for _, tool := range tools {
		if tool.Name == name {
			return true
		}
	}
	return false
}

type stubTool struct{}

func (stubTool) Name() string {
	return "stub"
}

func (stubTool) Description() string {
	return "stub tool"
}

func (stubTool) FunctionDefinition() *gollm.FunctionDefinition {
	return &gollm.FunctionDefinition{
		Name:        "stub",
		Description: "stub tool",
		Parameters: &gollm.Schema{
			Type: gollm.TypeObject,
		},
	}
}

func (stubTool) Run(context.Context, map[string]any) (any, error) {
	return "ok", nil
}

func (stubTool) IsInteractive(map[string]any) (bool, error) {
	return false, nil
}

func (stubTool) CheckModifiesResource(map[string]any) string {
	return "no"
}

func TestOptionsInitDefaultsMCPListenAddress(t *testing.T) {
	var opt Options
	opt.InitDefaults()

	if opt.MCPListenAddress != defaultMCPListenAddress {
		t.Fatalf("expected default MCPListenAddress %q, got %q", defaultMCPListenAddress, opt.MCPListenAddress)
	}
	if opt.HTTPPort != defaultMCPHTTPPort {
		t.Fatalf("expected default HTTPPort %d, got %d", defaultMCPHTTPPort, opt.HTTPPort)
	}
}

func TestMCPListenAddressResolution(t *testing.T) {
	tests := []struct {
		name       string
		configYAML string
		args       []string
		want       string
		wantErr    bool
	}{
		{
			name: "default uses localhost:9080",
			want: "localhost:9080",
		},
		{
			name: "explicit --mcp-listen-address IPv4",
			args: []string{"--mcp-listen-address=0.0.0.0:9090"},
			want: "0.0.0.0:9090",
		},
		{
			name: "explicit --mcp-listen-address IPv6",
			args: []string{"--mcp-listen-address=[::1]:9090"},
			want: "[::1]:9090",
		},
		{
			name:    "empty --mcp-listen-address returns error",
			args:    []string{"--mcp-listen-address="},
			wantErr: true,
		},
		{
			name: "legacy --http-port binds to localhost",
			args: []string{"--http-port=9999"},
			want: "localhost:9999",
		},
		{
			name:    "out-of-range --http-port returns error",
			args:    []string{"--http-port=70000"},
			wantErr: true,
		},
		{
			name:    "zero --http-port returns error",
			args:    []string{"--http-port=0"},
			wantErr: true,
		},
		{
			name: "explicit --mcp-listen-address takes priority over --http-port",
			args: []string{"--mcp-listen-address=0.0.0.0:9090", "--http-port=9999"},
			want: "0.0.0.0:9090",
		},
		{
			name:       "config mcpListenAddress",
			configYAML: "mcpListenAddress: 127.0.0.1:9191\n",
			want:       "127.0.0.1:9191",
		},
		{
			name:       "config httpPort binds to localhost",
			configYAML: "httpPort: 9292\n",
			want:       "localhost:9292",
		},
		{
			name:       "config mcpListenAddress takes priority over config httpPort",
			configYAML: "mcpListenAddress: 127.0.0.1:9191\nhttpPort: 9292\n",
			want:       "127.0.0.1:9191",
		},
		{
			name:       "CLI --mcp-listen-address overrides config httpPort",
			configYAML: "httpPort: 9292\n",
			args:       []string{"--mcp-listen-address=0.0.0.0:9393"},
			want:       "0.0.0.0:9393",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var opt Options
			opt.InitDefaults()

			if tc.configYAML != "" {
				if err := opt.LoadConfiguration([]byte(tc.configYAML)); err != nil {
					t.Fatalf("LoadConfiguration failed: %v", err)
				}
			}

			cmd, err := BuildRootCommand(&opt)
			if err != nil {
				t.Fatalf("BuildRootCommand failed: %v", err)
			}
			if err := cmd.Flags().Parse(tc.args); err != nil {
				t.Fatalf("Parse failed: %v", err)
			}

			got, err := resolveMCPListenAddress(opt)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got listen address %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("expected listen address %q, got %q", tc.want, got)
			}
		})
	}
}

func TestKubectlMCPServerEmptyListenAddress(t *testing.T) {
	ctx := context.Background()
	toolset := tools.Tools{}
	toolset.Init()

	server, err := newKubectlMCPServer(ctx, "", toolset, t.TempDir(), false, "streamable-http", "", mcpauth.Config{})
	if err != nil {
		t.Fatalf("newKubectlMCPServer failed: %v", err)
	}
	if err := server.Serve(ctx); err == nil {
		t.Fatal("expected Serve to fail with empty listen address")
	}
}
