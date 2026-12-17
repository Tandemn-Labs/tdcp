package resourcemap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	rm "github.com/Tandemn-Labs/tdcp/resource-map/bindings/go/v1alpha1"
)

type Server struct {
	rm.UnimplementedResourceMapServiceServer
	pool           *pgxpool.Pool
	clusterTimeout time.Duration
}

func NewServer(pool *pgxpool.Pool, clusterTimeout time.Duration) *Server {
	return &Server{pool: pool, clusterTimeout: clusterTimeout}
}

func (s *Server) SubmitClusterRM(ctx context.Context, request *rm.SubmitClusterRMRequest) (*rm.SubmitClusterRMResponse, error) {
	newSnapshot := request.GetClusterResourceMap()
	clusterID := newSnapshot.GetCluster().GetClusterId()
	if newSnapshot == nil || clusterID == "" || strings.ContainsRune(clusterID, 0) {
		return nil, status.Error(codes.InvalidArgument, "cluster_resource_map requires a nonempty cluster_id without NUL characters")
	}
	if err := newSnapshot.GetCollectedAt().CheckValid(); err != nil {
		return nil, status.Error(codes.InvalidArgument, "a valid collected_at timestamp is required")
	}
	payload, err := proto.Marshal(newSnapshot)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "cluster_resource_map cannot be encoded")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return nil, storageError(ctx, "begin submission", err)
	}
	defer tx.Rollback(ctx)

	// Creates a lock key using the cluster-id as a seed, and attempts to acquire the lock (blocking)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, clusterID); err != nil {
		return nil, storageError(ctx, "lock cluster", err)
	}
	var latestCounterText string
	err = tx.QueryRow(ctx, `
		SELECT logical_counter::text
		FROM public.latest_cluster_resource_maps
		WHERE cluster_id = $1
	`, clusterID).Scan(&latestCounterText)

	// ErrNoRows is a valid error (first submission)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, storageError(ctx, "read latest counter", err)
	}

	// Existing row found
	if err == nil {
		latestCounter, err := strconv.ParseUint(latestCounterText, 10, 64)
		if err != nil {
			return nil, storageError(ctx, "parse latest counter", err)
		}
		if newSnapshot.LogicalCounter < latestCounter {
			return nil, status.Error(codes.FailedPrecondition, "logical_counter is below the latest for this cluster-id")
		}
		if newSnapshot.LogicalCounter == latestCounter {
			return nil, status.Error(codes.AlreadyExists, "logical_counter for this cluster-id already exists")
		}
	}

	// Update or first submission
	// Bind counters as decimal text so values above MaxInt64 remain exact.
	counterText := strconv.FormatUint(newSnapshot.LogicalCounter, 10)
	// shortcut: history is unbounded; add cleanup once the replay retention window is defined.
	if _, err := tx.Exec(ctx, `
		INSERT INTO public.cluster_resource_maps (cluster_id, logical_counter, payload)
		VALUES ($1, $2::text::numeric, $3)
	`, clusterID, counterText, payload); err != nil {
		return nil, storageError(ctx, "insert snapshot", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO public.latest_cluster_resource_maps (cluster_id, logical_counter)
		VALUES ($1, $2::text::numeric)
		ON CONFLICT (cluster_id) DO UPDATE SET logical_counter = EXCLUDED.logical_counter
	`, clusterID, counterText); err != nil {
		return nil, storageError(ctx, "advance latest snapshot", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, storageError(ctx, "commit submission", err)
	}
	return &rm.SubmitClusterRMResponse{}, nil
}

func (s *Server) GetCurrGlobalRM(ctx context.Context, _ *rm.GetCurrGlobalRMRequest) (*rm.GetCurrGlobalRMResponse, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT snapshot.cluster_id, snapshot.logical_counter::text, snapshot.payload
		FROM public.latest_cluster_resource_maps AS latest
		JOIN public.cluster_resource_maps AS snapshot USING (cluster_id, logical_counter)
		WHERE snapshot.accepted_at > statement_timestamp() - ($1::bigint * interval '1 microsecond')
		ORDER BY snapshot.cluster_id COLLATE "C"
	`, s.clusterTimeout.Microseconds())
	if err != nil {
		return nil, storageError(ctx, "query current map", err)
	}
	global, err := readGlobalMap(rows)
	if err != nil {
		return nil, storageError(ctx, "read current map", err)
	}
	return &rm.GetCurrGlobalRMResponse{GlobalResourceMap: global}, nil
}

func (s *Server) GetPastGlobalRM(ctx context.Context, request *rm.GetPastGlobalRMRequest) (*rm.GetPastGlobalRMResponse, error) {
	clock := request.GetVectorClock()

	// Returns empty GlobalResourceMap
	if len(clock) == 0 {
		return &rm.GetPastGlobalRMResponse{GlobalResourceMap: &rm.GlobalResourceMap{}}, nil
	}

	// Loop through cluster-ids
	clusterIDs := make([]string, 0, len(clock))
	counters := make([]string, 0, len(clock))
	for clusterID, counter := range clock {
		if clusterID == "" || strings.ContainsRune(clusterID, 0) {
			return nil, status.Error(codes.InvalidArgument, "vector_clock cluster IDs must be nonempty and contain no NUL characters")
		}
		clusterIDs = append(clusterIDs, clusterID)
		counters = append(counters, strconv.FormatUint(counter, 10))
	}
	rows, err := s.pool.Query(ctx, `
		SELECT snapshot.cluster_id, snapshot.logical_counter::text, snapshot.payload
		FROM unnest($1::text[], $2::text[]) AS requested(cluster_id, logical_counter)
		JOIN public.cluster_resource_maps AS snapshot
		  ON snapshot.cluster_id = requested.cluster_id
		 AND snapshot.logical_counter = requested.logical_counter::numeric
		ORDER BY snapshot.cluster_id COLLATE "C"
	`, clusterIDs, counters)
	if err != nil {
		return nil, storageError(ctx, "query historical map", err)
	}
	global, err := readGlobalMap(rows)
	if err != nil {
		return nil, storageError(ctx, "read historical map", err)
	}
	if len(global.ClusterResourceMaps) != len(clock) {
		return nil, status.Error(codes.NotFound, "one or more requested cluster snapshots are unavailable")
	}
	return &rm.GetPastGlobalRMResponse{GlobalResourceMap: global}, nil
}

// Constructs GlobalResourceMap object from returned rows of (cluster-id, logical-counter, binary payload)
func readGlobalMap(rows pgx.Rows) (*rm.GlobalResourceMap, error) {
	defer rows.Close()
	global := &rm.GlobalResourceMap{VectorClock: make(map[string]uint64)}
	for rows.Next() {
		var clusterID, counterText string
		var payload []byte
		if err := rows.Scan(&clusterID, &counterText, &payload); err != nil {
			return nil, err
		}
		snapshot, err := decodeSnapshot(clusterID, counterText, payload)
		if err != nil {
			return nil, err
		}
		global.ClusterResourceMaps = append(global.ClusterResourceMaps, snapshot)
		global.VectorClock[clusterID] = snapshot.LogicalCounter
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return global, nil
}

// Unmarshals binary payload into ClusterResourceMap object + check cluster-id and logical-counter matches
func decodeSnapshot(clusterID, counterText string, payload []byte) (*rm.ClusterResourceMap, error) {
	counter, err := strconv.ParseUint(counterText, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid stored logical counter: %w", err)
	}
	snapshot := &rm.ClusterResourceMap{}
	if err := proto.Unmarshal(payload, snapshot); err != nil {
		return nil, fmt.Errorf("invalid stored protobuf: %w", err)
	}
	if snapshot.GetCluster().GetClusterId() != clusterID || snapshot.LogicalCounter != counter {
		return nil, errors.New("stored snapshot does not match its cluster ID and counter")
	}
	return snapshot, nil
}

func storageError(ctx context.Context, operation string, err error) error {
	if ctx.Err() != nil {
		return status.FromContextError(ctx.Err()).Err()
	}
	slog.ErrorContext(ctx, "resource map storage operation failed", "operation", operation, "error", err)
	code := codes.Internal
	var connectionError *pgconn.ConnectError
	if errors.As(err, &connectionError) {
		code = codes.Unavailable
	}
	return status.Error(code, "resource map storage operation failed")
}
