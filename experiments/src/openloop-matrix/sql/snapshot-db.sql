\pset format csv
\pset footer off
SELECT datname, xact_commit, xact_rollback, deadlocks, conflicts, blks_read, blks_hit, tup_inserted, tup_updated
FROM pg_stat_database WHERE datname = 'app_db';
