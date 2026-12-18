-- Per-query execution profile via pg_stat_statements (top 50 by total execution time)
\pset format csv
\pset footer off
SELECT queryid,
       left(regexp_replace(query, '\s+', ' ', 'g'), 300) AS query,
       calls, rows,
       round(total_exec_time::numeric, 3)  AS total_exec_ms,
       round(mean_exec_time::numeric, 3)   AS mean_exec_ms,
       round(stddev_exec_time::numeric, 3) AS stddev_exec_ms,
       round(max_exec_time::numeric, 3)    AS max_exec_ms,
       shared_blks_hit, shared_blks_read,
       round(blk_read_time::numeric, 3)    AS blk_read_ms,
       round(blk_write_time::numeric, 3)   AS blk_write_ms
FROM pg_stat_statements
WHERE dbid = (SELECT oid FROM pg_database WHERE datname = 'app_db')
ORDER BY total_exec_time DESC
LIMIT 50;
