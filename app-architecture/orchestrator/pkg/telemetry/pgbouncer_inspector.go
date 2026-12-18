package telemetry

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"sync"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// PgBouncerInspector reads SHOW POOLS, SHOW STATS and SHOW CONFIG from the
// PgBouncer admin console.
//
// v3 change: AvgWaitTimeMs used to be a heuristic (maxwait / 2). It is now the
// mean client wait per transaction computed from SHOW STATS counter deltas
// between two polls, and the same deltas give the Little's-law inputs
// lambda (TxnRate) and W (AvgXactTimeMs) used by Tier 2.
type PgBouncerInspector struct {
	adminDSN string
	database string // "" = every pool except the admin "pgbouncer" database

	mu        sync.Mutex
	prevTime  time.Time
	prevXact  int64 // total_xact_count
	prevXTime int64 // total_xact_time (microseconds)
	prevWait  int64 // total_wait_time (microseconds)
	hasPrev   bool
}

func NewPgBouncerInspector(adminDSN string, database ...string) *PgBouncerInspector {
	db := ""
	if len(database) > 0 {
		db = database[0]
	}
	return &PgBouncerInspector{adminDSN: SimpleProtocolDSN(adminDSN), database: db}
}

func (p *PgBouncerInspector) wanted(db string) bool {
	if db == "pgbouncer" {
		return false
	}
	return p.database == "" || p.database == db
}

func (p *PgBouncerInspector) Inspect(ctx context.Context) (PgBouncerState, error) {
	state := PgBouncerState{}

	db, err := sql.Open("pgx", p.adminDSN)
	if err != nil {
		return state, fmt.Errorf("failed to open pgbouncer admin connection: %w", err)
	}
	defer db.Close()

	ctxTimeout, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	// 1. SHOW POOLS: waiting / active clients and servers
	if rows, err := scanAdmin(ctxTimeout, db, "SHOW POOLS;"); err == nil {
		var maxWaitSec float64
		for _, r := range rows {
			if !p.wanted(str(r["database"])) {
				continue
			}
			state.WaitingClients += toInt64(r["cl_waiting"])
			state.ClientActive += toInt64(r["cl_active"])
			state.ServerActive += toInt64(r["sv_active"])
			mw := toFloat64(r["maxwait"]) + toFloat64(r["maxwait_us"])/1e6
			if mw > maxWaitSec {
				maxWaitSec = mw
			}
		}
		state.MaxWaitTimeMs = maxWaitSec * 1000.0
	} else {
		return state, fmt.Errorf("SHOW POOLS failed: %w", err)
	}

	// 2. SHOW STATS: cumulative counters -> per-interval rates
	if rows, err := scanAdmin(ctxTimeout, db, "SHOW STATS;"); err == nil {
		var xact, xtime, wait int64
		for _, r := range rows {
			if !p.wanted(str(r["database"])) {
				continue
			}
			xact += toInt64(r["total_xact_count"])
			xtime += toInt64(r["total_xact_time"])
			wait += toInt64(r["total_wait_time"])
		}
		now := time.Now()
		p.mu.Lock()
		if p.hasPrev {
			dt := now.Sub(p.prevTime).Seconds()
			dx := xact - p.prevXact
			if dt > 0 && dx >= 0 {
				state.TxnRate = float64(dx) / dt
			}
			if dx > 0 {
				state.AvgXactTimeMs = float64(xtime-p.prevXTime) / float64(dx) / 1000.0
				state.AvgWaitTimeMs = float64(wait-p.prevWait) / float64(dx) / 1000.0
			}
		}
		p.prevTime, p.prevXact, p.prevXTime, p.prevWait, p.hasPrev = now, xact, xtime, wait, true
		p.mu.Unlock()
	}
	// Fallback when stats are not yet available (first poll): keep the old heuristic.
	if state.AvgWaitTimeMs == 0 && state.WaitingClients > 0 {
		state.AvgWaitTimeMs = state.MaxWaitTimeMs / 2.0
	}

	// 3. SHOW CONFIG: current default_pool_size
	if rows, err := scanAdmin(ctxTimeout, db, "SHOW CONFIG;"); err == nil {
		for _, r := range rows {
			if str(r["key"]) == "default_pool_size" {
				if sz, err := strconv.ParseInt(str(r["value"]), 10, 64); err == nil {
					state.ActivePoolSize = sz
				}
			}
		}
	}
	if state.ActivePoolSize == 0 {
		state.ActivePoolSize = 25 // default fallback
	}

	return state, nil
}

// scanAdmin runs an admin-console command and returns rows as column->value maps,
// so the code is robust to column additions between PgBouncer versions.
func scanAdmin(ctx context.Context, db *sql.DB, q string) ([]map[string]interface{}, error) {
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []map[string]interface{}
	for rows.Next() {
		vals := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			continue
		}
		m := make(map[string]interface{}, len(cols))
		for i, c := range cols {
			m[c] = vals[i]
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func str(v interface{}) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return val
	case []byte:
		return string(val)
	default:
		return fmt.Sprint(val)
	}
}

func toInt64(v interface{}) int64 {
	switch val := v.(type) {
	case int64:
		return val
	case int32:
		return int64(val)
	case int:
		return int64(val)
	case []byte:
		n, _ := strconv.ParseInt(string(val), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(val, 10, 64)
		return n
	case float64:
		return int64(val)
	default:
		return 0
	}
}

func toFloat64(v interface{}) float64 {
	switch val := v.(type) {
	case float64:
		return val
	case float32:
		return float64(val)
	case int64:
		return float64(val)
	case int32:
		return float64(val)
	case int:
		return float64(val)
	case []byte:
		f, _ := strconv.ParseFloat(string(val), 64)
		return f
	case string:
		f, _ := strconv.ParseFloat(val, 64)
		return f
	default:
		return 0
	}
}

// SimpleProtocolDSN makes sure pgx talks to the PgBouncer admin console with
// the simple query protocol (the admin console does not support the extended
// protocol that pgx uses by default).
func SimpleProtocolDSN(dsn string) string {
	if dsn == "" || containsParam(dsn, "default_query_exec_mode") {
		return dsn
	}
	sep := "?"
	for _, c := range dsn {
		if c == '?' {
			sep = "&"
			break
		}
	}
	return dsn + sep + "default_query_exec_mode=simple_protocol"
}

func containsParam(dsn, key string) bool {
	return len(dsn) >= len(key) && (indexOf(dsn, key+"=") >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
