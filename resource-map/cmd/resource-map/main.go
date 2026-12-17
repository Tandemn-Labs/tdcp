package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"

	rm "github.com/Tandemn-Labs/tdcp/resource-map/bindings/go/v1alpha1"
	"github.com/Tandemn-Labs/tdcp/resource-map/internal/resourcemap"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]...); err != nil {
		slog.Error("resource map service stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args ...string) error {

	// Config
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// Parse errors can include the connection string and its credentials.
		return errors.New("DATABASE_URL is invalid")
	}
	if len(args) != 0 {
		if len(args) != 1 || (args[0] != "migrate" && args[0] != "check-schema") {
			return errors.New("usage: resource-map [migrate|check-schema]")
		}
		return runSchemaCommand(ctx, config.ConnConfig, args[0])
	}
	clusterTimeout, err := time.ParseDuration(os.Getenv("CLUSTER_TIMEOUT"))
	if err != nil || clusterTimeout < time.Microsecond {
		return errors.New("CLUSTER_TIMEOUT must be a duration of at least 1us")
	}

	// Database connection setup
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return errors.New("cannot initialize database pool")
	}
	defer pool.Close()
	startupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, err = pool.Exec(startupCtx, `
		SELECT snapshot.payload, latest.logical_counter
		FROM public.latest_cluster_resource_maps AS latest
		JOIN public.cluster_resource_maps AS snapshot USING (cluster_id, logical_counter)
		LIMIT 0
	`)
	cancel()
	if err != nil {
		return fmt.Errorf("verify resource map database and schema: %w", err)
	}

	// Set up socket address for gRPC
	address := os.Getenv("GRPC_LISTEN_ADDR")
	if address == "" {
		address = "127.0.0.1:50051"
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("listen for gRPC: %w", err)
	}
	defer listener.Close()

	// Set up gRPC
	server := grpc.NewServer()
	defer server.Stop()
	rm.RegisterResourceMapServiceServer(server, resourcemap.NewServer(pool, clusterTimeout))
	serveError := make(chan error, 1)
	go func() { serveError <- server.Serve(listener) }()
	slog.Info("resource map service listening", "address", listener.Addr().String())

	// Waits for server.Serve() to return or for ctx.Done()
	select {
	case err := <-serveError:
		return fmt.Errorf("serve gRPC: %w", err)
	case <-ctx.Done(): // Attempts graceful stop, then a short timer wait before hard stop
		stopped := make(chan struct{})
		go func() {
			server.GracefulStop()
			close(stopped)
		}()
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		select {
		case <-stopped:
		case <-timer.C:
			server.Stop()
			<-stopped
		}
		return nil
	}
}
