// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/fraser-isbester/scry/internal/gateway"
	"github.com/fraser-isbester/scry/internal/remote"
	"github.com/fraser-isbester/scry/internal/server"
	"github.com/fraser-isbester/scry/internal/slogs"
	"github.com/spf13/cobra"
)

// servePhones serves the phone gateway of srv when f asks for it. The gateway
// reaches srv over an in-memory gRPC connection, so what a phone does passes the
// same gates and keeps the daemon awake in the same way as any other client.
func servePhones(ctx context.Context, srv *server.Server, f *serveFlags) (stop func(), errc <-chan error, err error) {
	if f.phoneAddr == "" {
		if f.phoneCert != "" || f.phoneKey != "" {
			return nil, nil, errors.New("--phone-tls-cert and --phone-tls-key need --phone-addr")
		}
		return func() {}, nil, nil
	}
	if (f.phoneCert == "") != (f.phoneKey == "") {
		return nil, nil, errors.New("--phone-tls-cert and --phone-tls-key go together")
	}
	useTLS := f.phoneCert != ""
	if err = gateway.CheckAddr(f.phoneAddr, useTLS); err != nil {
		return nil, nil, fmt.Errorf("--phone-addr: %w", err)
	}
	socketPath := f.socketPath
	if socketPath == "" {
		socketPath = defaultSocketPath()
	}
	storeDir, err := gateway.StoreDir(socketPath)
	if err != nil {
		return nil, nil, err
	}

	var lc net.ListenConfig
	lis, err := lc.Listen(ctx, "tcp", f.phoneAddr)
	if err != nil {
		return nil, nil, fmt.Errorf("--phone-addr: %w", err)
	}
	memLis, dialer := server.ListenBufconn(0)
	client, err := remote.DialBufconn(dialer)
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("connect the phone gateway: %w", err), lis.Close(), memLis.Close())
	}
	go func() { _ = srv.Serve(memLis) }()

	reqCtx, cancel := context.WithCancel(ctx)
	hs := gateway.New(client.Fleet(), client.Agent(), gateway.NewDeviceStore(storeDir)).HTTPServer(reqCtx)
	failed := make(chan error, 1)
	go func() {
		var err error
		if useTLS {
			err = hs.ServeTLS(lis, f.phoneCert, f.phoneKey)
		} else {
			err = hs.Serve(lis)
		}
		if !errors.Is(err, http.ErrServerClosed) {
			failed <- err
		}
	}()
	slog.Info("Scry daemon serving phones", slogs.Address, lis.Addr().String())

	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			_ = hs.Close()
			_ = client.Close()
			_ = memLis.Close()
		})
	}, failed, nil
}

func devicesCmd() *cobra.Command {
	var socketPath string
	cmd := &cobra.Command{
		Use:   "devices",
		Short: "List, pair and revoke the phones that may reach the daemon",
		Args:  cobra.NoArgs,
		RunE: withDevices(&socketPath, func(cmd *cobra.Command, store *gateway.DeviceStore, _ []string) error {
			return listDevices(cmd.OutOrStdout(), store)
		}),
	}
	cmd.PersistentFlags().StringVar(&socketPath, "socket", defaultSocketPath(),
		"Unix domain socket path of the daemon that serves the phones")
	cmd.AddCommand(devicesPairCmd(&socketPath), &cobra.Command{
		Use:   "revoke ID",
		Short: "Unpair a phone. Its open connections end within seconds",
		Args:  cobra.ExactArgs(1),
		RunE: withDevices(&socketPath, func(cmd *cobra.Command, store *gateway.DeviceStore, args []string) error {
			if err := store.Revoke(args[0]); err != nil {
				return fmt.Errorf("revoke %q: %w", args[0], err)
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "Revoked %s\n", args[0])
			return err
		}),
	})

	return cmd
}

func devicesPairCmd(socketPath *string) *cobra.Command {
	var viewer bool
	cmd := &cobra.Command{
		Use:   "pair",
		Short: "Make a code that pairs one phone",
		Long: "Make a code that pairs one phone with this machine's daemon.\n\n" +
			"The phone can read agent sessions, prompt the agent and answer its approvals,\n" +
			"with your credentials to your clusters. With --viewer it only reads.",
		Args: cobra.NoArgs,
		RunE: withDevices(socketPath, func(cmd *cobra.Command, store *gateway.DeviceStore, _ []string) error {
			access := gateway.AccessOperator
			if viewer {
				access = gateway.AccessViewer
			}
			code, err := store.NewPairing(access)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(),
				"Pairing code: %s\n\nEnter it in the Scry app with the address of this daemon. It works once, for %s, as %s.\n",
				code, "10 minutes", access)
			return err
		}),
	}
	cmd.Flags().BoolVar(&viewer, "viewer", false, "The phone may only read")

	return cmd
}

func withDevices(
	socketPath *string,
	run func(*cobra.Command, *gateway.DeviceStore, []string) error,
) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		dir, err := gateway.StoreDir(*socketPath)
		if err != nil {
			return err
		}
		return run(cmd, gateway.NewDeviceStore(dir), args)
	}
}

func listDevices(w io.Writer, store *gateway.DeviceStore) error {
	devs, err := store.List()
	if err != nil {
		return err
	}
	if len(devs) == 0 {
		_, err := fmt.Fprintln(w, "No phones are paired. Pair one with: scry devices pair")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tACCESS\tPAIRED")
	for i := range devs {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", devs[i].ID, devs[i].Name, devs[i].Access, devs[i].CreatedAt.Local().Format(time.DateTime))
	}

	return tw.Flush()
}
