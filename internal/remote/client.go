// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

// Package remote provides the gRPC client SDK for talking to a scry core
// server over Unix domain sockets or in-process bufconn transports, along with
// workspace-FSM-backed implementations of agent.Navigator.
package remote

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/fraser-isbester/scry/internal/api/scryv1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Dialer establishes a network connection for custom transports such as bufconn.
type Dialer func(context.Context, string) (net.Conn, error)

// Client wraps a gRPC connection to a scry core server and exposes typed
// service clients.
type Client struct {
	conn      *grpc.ClientConn
	fleet     scryv1.FleetServiceClient
	workspace scryv1.WorkspaceServiceClient
	terminal  scryv1.TerminalServiceClient
	agent     scryv1.AgentServiceClient
}

// NewClient wraps an existing gRPC client connection.
func NewClient(conn *grpc.ClientConn) (*Client, error) {
	if conn == nil {
		return nil, errors.New("remote client: nil grpc.ClientConn")
	}
	return &Client{
		conn:      conn,
		fleet:     scryv1.NewFleetServiceClient(conn),
		workspace: scryv1.NewWorkspaceServiceClient(conn),
		terminal:  scryv1.NewTerminalServiceClient(conn),
		agent:     scryv1.NewAgentServiceClient(conn),
	}, nil
}

// DialUnix connects to a scry core server listening on a local Unix domain
// socket.
func DialUnix(socketPath string, opts ...grpc.DialOption) (*Client, error) {
	path := strings.TrimSpace(socketPath)
	if path == "" {
		return nil, errors.New("remote client: socket path is required")
	}

	dialOpts := make([]grpc.DialOption, 0, len(opts)+2)
	dialOpts = append(dialOpts,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", path)
		}),
	)
	dialOpts = append(dialOpts, opts...)

	conn, err := grpc.NewClient("passthrough:///scry-unix", dialOpts...)
	if err != nil {
		return nil, fmt.Errorf("remote client: dial unix %q: %w", path, err)
	}
	return NewClient(conn)
}

// DialBufconn connects to an in-process scry core server using a custom dialer
// such as bufconn.Listener.DialContext.
func DialBufconn(dialer Dialer, opts ...grpc.DialOption) (*Client, error) {
	if dialer == nil {
		return nil, errors.New("remote client: dialer is required")
	}

	dialOpts := make([]grpc.DialOption, 0, len(opts)+2)
	dialOpts = append(dialOpts,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(dialer),
	)
	dialOpts = append(dialOpts, opts...)

	conn, err := grpc.NewClient("passthrough:///scry-bufconn", dialOpts...)
	if err != nil {
		return nil, fmt.Errorf("remote client: dial bufconn: %w", err)
	}
	return NewClient(conn)
}

// Conn returns the underlying gRPC client connection.
func (c *Client) Conn() *grpc.ClientConn {
	if c == nil {
		return nil
	}
	return c.conn
}

// Close closes the underlying gRPC client connection.
func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// Fleet returns the typed FleetService gRPC client.
func (c *Client) Fleet() scryv1.FleetServiceClient {
	if c == nil {
		return nil
	}
	return c.fleet
}

// Workspace returns the typed WorkspaceService gRPC client.
func (c *Client) Workspace() scryv1.WorkspaceServiceClient {
	if c == nil {
		return nil
	}
	return c.workspace
}

// Terminal returns the typed TerminalService gRPC client.
func (c *Client) Terminal() scryv1.TerminalServiceClient {
	if c == nil {
		return nil
	}
	return c.terminal
}

// Agent returns the typed AgentService gRPC client.
func (c *Client) Agent() scryv1.AgentServiceClient {
	if c == nil {
		return nil
	}
	return c.agent
}
