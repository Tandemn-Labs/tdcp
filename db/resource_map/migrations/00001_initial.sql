-- +goose Up
CREATE TABLE public.cluster_resource_maps (
    cluster_id text NOT NULL CHECK (cluster_id <> ''),
    -- PostgreSQL bigint cannot represent the full protobuf uint64 range.
    logical_counter numeric(20, 0) NOT NULL
        CHECK (logical_counter BETWEEN 0 AND 18446744073709551615),
    accepted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    -- Serialized ClusterResourceMap, including its collected_at and current_tick.
    payload bytea NOT NULL,

    PRIMARY KEY (cluster_id, logical_counter)
);

CREATE TABLE public.latest_cluster_resource_maps (
    cluster_id text PRIMARY KEY,
    logical_counter numeric(20, 0) NOT NULL,

    -- Keep the latest snapshot even after a cluster times out.
    FOREIGN KEY (cluster_id, logical_counter)
        REFERENCES public.cluster_resource_maps (cluster_id, logical_counter)
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    RAISE EXCEPTION 'Cannot roll back the initial resource map schema: this would delete snapshot history';
END;
$$;
-- +goose StatementEnd
