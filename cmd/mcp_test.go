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
	"strings"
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
	listenAddr := fmt.Sprintf("127.0.0.1:%d", port)

	workDir := t.TempDir()

	server, err := newKubectlMCPServer(ctx, "", toolset, workDir, false, "streamable-http", listenAddr, mcpauth.Config{})
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- server.Serve(ctx)
	}()

	waitForHTTPServer(t, listenAddr)

	select {
	case err := <-serverErr:
		if err != nil {
			t.Fatalf("server exited early: %v", err)
		}
	default:
	}

	clientConfig := mcp.ClientConfig{
		Name:         "test-client",
		URL:          fmt.Sprintf("http://%s/mcp", listenAddr),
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

func TestKubectlMCPServerEmptyListenAddress(t *testing.T) {
	ctx := context.Background()
	toolset := tools.Tools{}
	toolset.Init()

	server, err := newKubectlMCPServer(ctx, "", toolset, t.TempDir(), false, "streamable-http", "", mcpauth.Config{})
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	if err := server.Serve(ctx); err == nil {
		t.Fatal("expected error when serving streamable-http with empty listen address, got nil")
	}
}

func TestKubectlMCPServerIPv6LoopbackListenAddress(t *testing.T) {
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	toolset := tools.Tools{}
	toolset.Init()
	toolset.RegisterTool(&stubTool{})

	listenAddr := fmt.Sprintf("[::1]:%d", port)
	server, err := newKubectlMCPServer(ctx, "", toolset, t.TempDir(), false, "streamable-http", listenAddr, mcpauth.Config{})
	if err != nil {
		t.Fatalf("failed to create MCP server: %v", err)
	}

	go func() {
		_ = server.Serve(ctx)
	}()

	waitForHTTPServer(t, listenAddr)

	// Confirm the server is bound only to [::1] and not IPv4 loopback.
	if conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond); err == nil {
		conn.Close()
		t.Fatalf("expected MCP server bound to %s not to accept IPv4 loopback connections", listenAddr)
	}
}

func TestOptionsInitDefaultsMCPListenAddress(t *testing.T) {
	var opt Options
	opt.InitDefaults()

	if opt.MCPListenAddress != "localhost:9080" {
		t.Errorf("MCPListenAddress = %q, want %q", opt.MCPListenAddress, "localhost:9080")
	}
	if opt.HTTPPort != 0 {
		t.Errorf("HTTPPort = %d, want 0", opt.HTTPPort)
	}
}

func TestMCPListenAddressResolution(t *testing.T) {
	tests := []struct {
		name       string
		configYAML string
		args       []string
		want       string
		wantErr    string
	}{
		{
			name: "default binds to localhost:9080",
			want: "localhost:9080",
		},
		{
			name: "explicit --mcp-listen-address all interfaces",
			args: []string{"--mcp-listen-address", "0.0.0.0:9080"},
			want: "0.0.0.0:9080",
		},
		{
			name: "explicit --mcp-listen-address IPv6 loopback",
			args: []string{"--mcp-listen-address", "[::1]:9080"},
			want: "[::1]:9080",
		},
		{
			name: "legacy --http-port binds to localhost",
			args: []string{"--http-port", "9999"},
			want: "localhost:9999",
		},
		{
			name:    "conflict when both CLI flags are set",
			args:    []string{"--mcp-listen-address", "0.0.0.0:9080", "--http-port", "9999"},
			wantErr: "cannot set both --mcp-listen-address and --http-port",
		},
		{
			name:    "conflict when both CLI flags are set even with default values",
			args:    []string{"--mcp-listen-address", "localhost:9080", "--http-port", "9080"},
			wantErr: "cannot set both --mcp-listen-address and --http-port",
		},
		{
			name:    "empty --mcp-listen-address errors",
			args:    []string{"--mcp-listen-address", ""},
			wantErr: "--mcp-listen-address must not be empty",
		},
		{
			name:    "invalid --http-port zero",
			args:    []string{"--http-port", "0"},
			wantErr: "invalid --http-port",
		},
		{
			name:    "invalid --http-port out of range",
			args:    []string{"--http-port", "70000"},
			wantErr: "invalid --http-port",
		},
		{
			name:       "config mcpListenAddress",
			configYAML: "mcpListenAddress: \"0.0.0.0:8080\"\n",
			want:       "0.0.0.0:8080",
		},
		{
			name:       "config legacy httpPort binds to localhost",
			configYAML: "httpPort: 9999\n",
			want:       "localhost:9999",
		},
		{
			name:       "config conflict between mcpListenAddress and httpPort",
			configYAML: "mcpListenAddress: \"0.0.0.0:8080\"\nhttpPort: 9999\n",
			wantErr:    "cannot set both mcpListenAddress",
		},
		{
			name:       "CLI --mcp-listen-address overrides config httpPort",
			configYAML: "httpPort: 9999\n",
			args:       []string{"--mcp-listen-address", "0.0.0.0:8080"},
			want:       "0.0.0.0:8080",
		},
		{
			name:       "CLI --mcp-listen-address default overrides config httpPort",
			configYAML: "httpPort: 9999\n",
			args:       []string{"--mcp-listen-address", "localhost:9080"},
			want:       "localhost:9080",
		},
		{
			name:       "CLI --http-port overrides config mcpListenAddress",
			configYAML: "mcpListenAddress: \"0.0.0.0:8080\"\n",
			args:       []string{"--http-port", "9999"},
			want:       "localhost:9999",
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
			if err := cmd.ParseFlags(tc.args); err != nil {
				t.Fatalf("ParseFlags(%v) failed: %v", tc.args, err)
			}

			err = applyMCPListenFlagOverrides(&opt, cmd.Flags().Changed("mcp-listen-address"), cmd.Flags().Changed("http-port"))
			if err == nil {
				var got string
				got, err = resolveMCPListenAddress(opt)
				if err == nil {
					if tc.wantErr != "" {
						t.Fatalf("got address %q, want error containing %q", got, tc.wantErr)
					}
					if got != tc.want {
						t.Errorf("got address %q, want %q", got, tc.want)
					}
					return
				}
			}

			if tc.wantErr == "" {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func waitForHTTPServer(t *testing.T, address string) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)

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
