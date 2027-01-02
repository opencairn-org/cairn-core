-- +goose Up
-- +goose NO TRANSACTION
-- One-time cleanup: before v0.8.2, permanently deleting an activity or a user
-- removed the parent rows but left the activity_streams samples (GPS, heart
-- rate, power) behind, because activity_streams is a TimescaleDB hypertable
-- with no foreign key and so never cascaded. Those orphaned samples — and
-- their downsampled copies in the 5s/30s continuous aggregates, which keep
-- latitude/longitude/altitude — outlived the account or activity they came
-- from. Delete the orphaned raw samples, then rematerialise both aggregates
-- over their whole range so the orphaned GPS buckets disappear too.
--
-- NB: NO TRANSACTION because refresh_continuous_aggregate cannot run inside a
-- transaction block; goose splits on ';' and runs each statement on its own.
-- The full refresh is a one-time cost; ongoing deletes are purged by window in
-- the application (stream_repo.go refreshStreamAggregates).

DELETE FROM activity_streams s
 WHERE NOT EXISTS (SELECT 1 FROM activity_sources a WHERE a.id = s.activity_source_id);

CALL refresh_continuous_aggregate('activity_streams_5s', NULL, NULL);

CALL refresh_continuous_aggregate('activity_streams_30s', NULL, NULL);

-- +goose Down
-- +goose NO TRANSACTION
-- Irreversible: deleted samples cannot be restored.
SELECT 1;
