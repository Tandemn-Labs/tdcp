package resourcemap

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	rm "tandemn.com/tdcp/gen/go/tandemn/resourcemap/v1alpha1"
)

func TestServer(t *testing.T) {
	pool := testDatabase(t)

	t.Run("empty maps and invalid inputs", func(t *testing.T) {
		resetDatabase(t, pool)
		client := testClient(t, pool)
		assertGlobalMap(t, currentMap(t, client))
		past, err := client.GetPastGlobalRM(t.Context(), &rm.GetPastGlobalRMRequest{})
		if err != nil {
			t.Fatal(err)
		}
		assertGlobalMap(t, past.GlobalResourceMap)
		invalidTimestamp := testSnapshot("cluster", 1)
		invalidTimestamp.CollectedAt.Nanos = 1_000_000_000
		for _, snapshot := range []*rm.ClusterResourceMap{
			nil,
			{},
			{Cluster: &rm.ClusterIdentity{ClusterId: "cluster"}},
			testSnapshot("", 1),
			testSnapshot("nul\x00cluster", 1),
			invalidTimestamp,
		} {
			_, err := client.SubmitClusterRM(t.Context(), &rm.SubmitClusterRMRequest{ClusterResourceMap: snapshot})
			requireCode(t, err, codes.InvalidArgument)
		}
		for _, clusterID := range []string{"", "nul\x00cluster"} {
			_, err = client.GetPastGlobalRM(t.Context(), &rm.GetPastGlobalRMRequest{VectorClock: map[string]uint64{clusterID: 1}})
			requireCode(t, err, codes.InvalidArgument)
		}
		assertGlobalMap(t, currentMap(t, client))
	})

	t.Run("counter rejection timeout and exact replay", func(t *testing.T) {
		resetDatabase(t, pool)
		client := testClient(t, pool)
		firstA := testSnapshot("a-cluster", uint64(math.MaxInt64)+1)
		firstA.ProtoReflect().SetUnknown(protowire.AppendVarint(protowire.AppendTag(nil, 1000, protowire.VarintType), 7))
		firstZ := testSnapshot("z-cluster", 0)
		submitSnapshot(t, client, firstZ)
		submitSnapshot(t, client, firstA)
		original := currentMap(t, client)
		assertGlobalMap(t, original, firstA, firstZ)
		latestA := proto.Clone(firstA).(*rm.ClusterResourceMap)
		latestA.LogicalCounter = math.MaxUint64
		latestA.CurrentTick = math.MaxUint64
		submitSnapshot(t, client, latestA)
		assertGlobalMap(t, currentMap(t, client), latestA, firstZ)
		past, err := client.GetPastGlobalRM(t.Context(), &rm.GetPastGlobalRMRequest{VectorClock: original.VectorClock})
		if err != nil {
			t.Fatal(err)
		}
		assertGlobalMap(t, past.GlobalResourceMap, firstA, firstZ)

		_, err = client.SubmitClusterRM(t.Context(), &rm.SubmitClusterRMRequest{ClusterResourceMap: latestA})
		requireCode(t, err, codes.AlreadyExists)
		conflict := proto.Clone(latestA).(*rm.ClusterResourceMap)
		conflict.Cluster.DisplayName = "different content"
		_, err = client.SubmitClusterRM(t.Context(), &rm.SubmitClusterRMRequest{ClusterResourceMap: conflict})
		requireCode(t, err, codes.AlreadyExists)
		for _, older := range []*rm.ClusterResourceMap{firstA, testSnapshot("a-cluster", math.MaxUint64-1)} {
			_, err = client.SubmitClusterRM(t.Context(), &rm.SubmitClusterRMRequest{ClusterResourceMap: older})
			requireCode(t, err, codes.FailedPrecondition)
		}

		var before, after time.Time
		if err := pool.QueryRow(t.Context(), `UPDATE public.cluster_resource_maps SET accepted_at = clock_timestamp() - interval '2 hours' WHERE cluster_id = 'z-cluster' RETURNING accepted_at`).Scan(&before); err != nil {
			t.Fatal(err)
		}
		assertGlobalMap(t, currentMap(t, client), latestA)
		_, err = client.SubmitClusterRM(t.Context(), &rm.SubmitClusterRMRequest{ClusterResourceMap: firstZ})
		requireCode(t, err, codes.AlreadyExists)
		if err := pool.QueryRow(t.Context(), `SELECT accepted_at FROM public.cluster_resource_maps WHERE cluster_id = 'z-cluster' AND logical_counter = 0`).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if !before.Equal(after) {
			t.Fatal("retry refreshed acceptance time")
		}
		assertGlobalMap(t, currentMap(t, client), latestA)
		past, err = client.GetPastGlobalRM(t.Context(), &rm.GetPastGlobalRMRequest{VectorClock: original.VectorClock})
		if err != nil {
			t.Fatal(err)
		}
		assertGlobalMap(t, past.GlobalResourceMap, firstA, firstZ)
		latestZ := testSnapshot("z-cluster", 1)
		submitSnapshot(t, client, latestZ)
		assertGlobalMap(t, currentMap(t, client), latestA, latestZ)
		for _, clock := range []map[string]uint64{
			{"a-cluster": math.MaxUint64, "missing-cluster": 1},
			{"z-cluster": 99},
		} {
			response, err := client.GetPastGlobalRM(t.Context(), &rm.GetPastGlobalRMRequest{VectorClock: clock})
			requireCode(t, err, codes.NotFound)
			if response != nil {
				t.Fatal("missing history returned a partial response")
			}
		}
	})

	t.Run("concurrent submissions and consistent reads across servers", func(t *testing.T) {
		resetDatabase(t, pool)
		secondPool, err := pgxpool.NewWithConfig(t.Context(), pool.Config())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(secondPool.Close)
		clients := []rm.ResourceMapServiceClient{testClient(t, pool), testClient(t, secondPool)}
		start := make(chan struct{})
		var workers sync.WaitGroup
		for counter := uint64(1); counter <= 32; counter++ {
			workers.Go(func() {
				<-start
				_, err := clients[counter%2].SubmitClusterRM(t.Context(), &rm.SubmitClusterRMRequest{ClusterResourceMap: testSnapshot("racing-cluster", counter)})
				code := status.Code(err)
				if code != codes.OK && code != codes.FailedPrecondition {
					t.Errorf("counter %d: %v", counter, err)
				}
				if counter == 32 && err != nil {
					t.Errorf("highest counter was rejected: %v", err)
				}
			})
		}
		for _, client := range clients {
			workers.Go(func() {
				<-start
				for range 32 {
					response, err := client.GetCurrGlobalRM(t.Context(), &rm.GetCurrGlobalRMRequest{})
					if err != nil {
						t.Error(err)
						return
					}
					global := response.GlobalResourceMap
					if global == nil || len(global.ClusterResourceMaps) != len(global.VectorClock) {
						t.Error("inconsistent current map membership")
						return
					}
					for _, snapshot := range global.ClusterResourceMaps {
						if snapshot.CurrentTick != snapshot.LogicalCounter || global.VectorClock[snapshot.Cluster.ClusterId] != snapshot.LogicalCounter {
							t.Error("current payload and vector clock disagree")
						}
					}
				}
			})
		}
		close(start)
		workers.Wait()
		assertGlobalMap(t, currentMap(t, clients[0]), testSnapshot("racing-cluster", 32))

		var accepted atomic.Int32
		for index := range 16 {
			workers.Go(func() {
				_, err := clients[index%2].SubmitClusterRM(t.Context(), &rm.SubmitClusterRMRequest{ClusterResourceMap: testSnapshot("first-retry-cluster", 1)})
				if err == nil {
					accepted.Add(1)
				} else if status.Code(err) != codes.AlreadyExists {
					t.Errorf("concurrent first retry: %v", err)
				}
			})
		}
		workers.Wait()
		if got := accepted.Load(); got != 1 {
			t.Fatalf("%d identical first submissions succeeded, want 1", got)
		}
		var count int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM public.cluster_resource_maps WHERE cluster_id = 'first-retry-cluster'`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("identical first submissions stored %d snapshots", count)
		}
	})

	t.Run("deadline while waiting for a cluster lock rolls back", func(t *testing.T) {
		resetDatabase(t, pool)
		client := testClient(t, pool)
		tx, err := pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(context.Background())
		if _, err := tx.Exec(t.Context(), `SELECT pg_advisory_xact_lock(hashtextextended('locked-cluster', 0))`); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		_, err = client.SubmitClusterRM(ctx, &rm.SubmitClusterRMRequest{ClusterResourceMap: testSnapshot("locked-cluster", 1)})
		requireCode(t, err, codes.DeadlineExceeded)
		if err := tx.Rollback(t.Context()); err != nil {
			t.Fatal(err)
		}
		submitSnapshot(t, client, testSnapshot("locked-cluster", 2))
		_, err = client.GetPastGlobalRM(t.Context(), &rm.GetPastGlobalRMRequest{VectorClock: map[string]uint64{"locked-cluster": 1}})
		requireCode(t, err, codes.NotFound)
		assertGlobalMap(t, currentMap(t, client), testSnapshot("locked-cluster", 2))
	})

	t.Run("pointer update failure rolls back snapshot insertion", func(t *testing.T) {
		resetDatabase(t, pool)
		client := testClient(t, pool)
		if _, err := pool.Exec(t.Context(), `ALTER TABLE public.latest_cluster_resource_maps ADD CONSTRAINT test_reject_cluster CHECK (cluster_id <> 'rejected-cluster')`); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := pool.Exec(context.Background(), `ALTER TABLE public.latest_cluster_resource_maps DROP CONSTRAINT test_reject_cluster`); err != nil {
				t.Error(err)
			}
		})
		_, err := client.SubmitClusterRM(t.Context(), &rm.SubmitClusterRMRequest{ClusterResourceMap: testSnapshot("rejected-cluster", 1)})
		requireCode(t, err, codes.Internal)
		var count int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM public.cluster_resource_maps`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatal("failed latest-pointer update left an orphan snapshot")
		}
		assertGlobalMap(t, currentMap(t, client))
	})

	t.Run("corrupt payloads never produce partial maps", func(t *testing.T) {
		resetDatabase(t, pool)
		client := testClient(t, pool)
		submitSnapshot(t, client, testSnapshot("a-valid", 1))
		submitSnapshot(t, client, testSnapshot("z-corrupt", 1))
		wrongID, err := proto.Marshal(testSnapshot("wrong-cluster", 1))
		if err != nil {
			t.Fatal(err)
		}
		wrongCounter, err := proto.Marshal(testSnapshot("z-corrupt", 2))
		if err != nil {
			t.Fatal(err)
		}
		for _, payload := range [][]byte{{0xff}, wrongID, wrongCounter} {
			if _, err := pool.Exec(t.Context(), `UPDATE public.cluster_resource_maps SET payload = $1 WHERE cluster_id = 'z-corrupt'`, payload); err != nil {
				t.Fatal(err)
			}
			_, err := client.SubmitClusterRM(t.Context(), &rm.SubmitClusterRMRequest{ClusterResourceMap: testSnapshot("z-corrupt", 1)})
			requireCode(t, err, codes.AlreadyExists)
			current, err := client.GetCurrGlobalRM(t.Context(), &rm.GetCurrGlobalRMRequest{})
			requireCode(t, err, codes.Internal)
			past, err := client.GetPastGlobalRM(t.Context(), &rm.GetPastGlobalRMRequest{VectorClock: map[string]uint64{"a-valid": 1, "z-corrupt": 1}})
			requireCode(t, err, codes.Internal)
			if current != nil || past != nil {
				t.Fatal("corrupt storage returned a partial response")
			}
		}
	})
}

func TestOptionalFabricID(t *testing.T) {
	for _, fabricID := range []*string{nil, proto.String(""), proto.String("fabric")} {
		nodeType := &rm.NodeType{FabricId: fabricID}
		payload, err := proto.Marshal(nodeType)
		if err != nil {
			t.Fatal(err)
		}
		decoded := &rm.NodeType{}
		if err := proto.Unmarshal(payload, decoded); err != nil {
			t.Fatal(err)
		}
		if !proto.Equal(nodeType, decoded) {
			t.Fatalf("fabric_id presence changed after round trip: got %v, want %v", decoded, nodeType)
		}
	}
}

func TestDirectRequestValidation(t *testing.T) {
	server := NewServer(nil, time.Hour)
	// Invalid UTF-8 cannot pass the gRPC client's protobuf encoder.
	for _, request := range []*rm.SubmitClusterRMRequest{
		nil,
		{ClusterResourceMap: testSnapshot("\xff", 1)},
	} {
		response, err := server.SubmitClusterRM(t.Context(), request)
		requireCode(t, err, codes.InvalidArgument)
		if response != nil {
			t.Fatal("invalid submission returned a response")
		}
	}
}

func testDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	// shortcut: integration tests need local PostgreSQL; install its binaries in CI to enforce them.
	for _, command := range []string{"initdb", "pg_ctl"} {
		if _, err := exec.LookPath(command); err != nil {
			t.Skip("PostgreSQL integration tests require initdb and pg_ctl on PATH")
		}
	}
	if os.Geteuid() == 0 {
		t.Skip("PostgreSQL integration tests must run as a non-root user")
	}
	directory := t.TempDir()
	data := filepath.Join(directory, "data")
	log := filepath.Join(directory, "postgres.log")
	if output, err := exec.Command("initdb", "--pgdata", data, "--username", "resource_map_test", "--encoding=UTF8", "--no-locale", "--auth-local=trust", "--auth-host=reject", "--no-sync").CombinedOutput(); err != nil {
		t.Fatalf("initdb: %v\n%s", err, output)
	}
	if output, err := exec.Command("pg_ctl", "--pgdata", data, "--log", log, "--wait", "--options", fmt.Sprintf("-k %s -c listen_addresses=''", directory), "start").CombinedOutput(); err != nil {
		serverLog, _ := os.ReadFile(log)
		t.Fatalf("start PostgreSQL: %v\n%s\n%s", err, output, serverLog)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if output, err := exec.CommandContext(ctx, "pg_ctl", "--pgdata", data, "--mode=fast", "--wait", "stop").CombinedOutput(); err != nil {
			t.Errorf("stop PostgreSQL: %v\n%s", err, output)
		}
	})
	databaseURL := url.URL{
		Scheme: "postgres", User: url.User("resource_map_test"), Path: "/postgres",
		RawQuery: url.Values{"host": {directory}, "port": {"5432"}}.Encode(),
	}
	connection, err := pgx.Connect(t.Context(), databaseURL.String())
	if err != nil {
		t.Fatal(err)
	}
	_, err = connection.Exec(t.Context(), `CREATE DATABASE resource_map`)
	connection.Close(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	databaseURL.Path = "/resource_map"
	config, err := pgxpool.ParseConfig(databaseURL.String())
	if err != nil {
		t.Fatal(err)
	}
	config.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	migrationDB := stdlib.OpenDBFromPool(pool)
	defer migrationDB.Close()
	migrations := os.DirFS(filepath.Join("..", "..", "db", "resource_map", "migrations"))
	provider, err := goose.NewProvider(goose.DialectPostgres, migrationDB, migrations, goose.WithTableName("public.goose_db_version"))
	if err != nil {
		t.Fatalf("initialize Goose: %v", err)
	}
	if _, err := provider.Up(t.Context()); err != nil {
		t.Fatalf("apply resource map migrations: %v", err)
	}
	return pool
}

func testClient(t *testing.T, pool *pgxpool.Pool) rm.ResourceMapServiceClient {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	rm.RegisterResourceMapServiceServer(server, NewServer(pool, time.Hour))
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			t.Errorf("serve test gRPC: %v", err)
		}
	}()
	connection, err := grpc.NewClient("passthrough:///resource-map-test",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
	)
	if err != nil {
		server.Stop()
		listener.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		connection.Close()
		server.Stop()
		listener.Close()
	})
	return rm.NewResourceMapServiceClient(connection)
}

func resetDatabase(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `TRUNCATE public.latest_cluster_resource_maps, public.cluster_resource_maps`); err != nil {
		t.Fatal(err)
	}
}

func testSnapshot(clusterID string, counter uint64) *rm.ClusterResourceMap {
	return &rm.ClusterResourceMap{
		Cluster:        &rm.ClusterIdentity{ClusterId: clusterID},
		CollectedAt:    timestamppb.New(time.Unix(1_700_000_000, 123_000)),
		LogicalCounter: counter,
		CurrentTick:    counter,
		Jobs: []*rm.JobState{{
			JobId: "job",
			Ranks: []*rm.RankState{{
				RankId: "rank",
				Runtime: &rm.RuntimeConfig{
					Engine: "vllm",
				},
			}},
		}},
	}
}

func submitSnapshot(t *testing.T, client rm.ResourceMapServiceClient, snapshot *rm.ClusterResourceMap) {
	t.Helper()
	if _, err := client.SubmitClusterRM(t.Context(), &rm.SubmitClusterRMRequest{ClusterResourceMap: snapshot}); err != nil {
		t.Fatal(err)
	}
}

func currentMap(t *testing.T, client rm.ResourceMapServiceClient) *rm.GlobalResourceMap {
	t.Helper()
	response, err := client.GetCurrGlobalRM(t.Context(), &rm.GetCurrGlobalRMRequest{})
	if err != nil {
		t.Fatal(err)
	}
	return response.GlobalResourceMap
}

func assertGlobalMap(t *testing.T, actual *rm.GlobalResourceMap, snapshots ...*rm.ClusterResourceMap) {
	t.Helper()
	expected := &rm.GlobalResourceMap{ClusterResourceMaps: snapshots, VectorClock: make(map[string]uint64)}
	for _, snapshot := range snapshots {
		expected.VectorClock[snapshot.Cluster.ClusterId] = snapshot.LogicalCounter
	}
	if !proto.Equal(actual, expected) {
		t.Fatalf("global map mismatch\ngot: %v\nwant: %v", actual, expected)
	}
}

func requireCode(t *testing.T, err error, code codes.Code) {
	t.Helper()
	if status.Code(err) != code {
		t.Fatalf("got error %v, want code %s", err, code)
	}
}
