package actuators

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/benchmark/orchestrator/pkg/telemetry"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type PgBouncerTuner struct {
	adminDSN    string
	maxPoolSize int64
}

func NewPgBouncerTuner(adminDSN string) *PgBouncerTuner {
	maxPool := int64(280) // Scaled up to maximize database capacity (e.g. matching 300 max_connections)
	if envVal := os.Getenv("PGBOUNCER_MAX_POOL_SIZE"); envVal != "" {
		if val, err := strconv.ParseInt(envVal, 10, 64); err == nil && val > 25 {
			maxPool = val
		}
	}
	log.Printf("[INIT] PgBouncerTuner initialized with dynamic maxPoolSize cap: %d", maxPool)
	return &PgBouncerTuner{
		adminDSN:    telemetry.SimpleProtocolDSN(adminDSN),
		maxPoolSize: maxPool,
	}
}

// SetPoolSizeOnTheFly executes SET default_pool_size on pgbouncer admin console without pod restart.
// Note: RELOAD is NOT called because RELOAD reverts configuration back to pgbouncer.ini on disk.
func (t *PgBouncerTuner) SetPoolSizeOnTheFly(ctx context.Context, targetPoolSize int64) error {
	if targetPoolSize > t.maxPoolSize {
		targetPoolSize = t.maxPoolSize
	}
	if targetPoolSize < 25 {
		targetPoolSize = 25
	}

	ctxTimeout, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	db, err := sql.Open("pgx", t.adminDSN)
	if err != nil {
		return fmt.Errorf("failed to connect to pgbouncer admin console: %w", err)
	}
	defer db.Close()

	// Update runtime pool size immediately in memory
	querySet := fmt.Sprintf("SET default_pool_size = %d;", targetPoolSize)
	if _, err := db.ExecContext(ctxTimeout, querySet); err != nil {
		return fmt.Errorf("failed to execute SET default_pool_size: %w", err)
	}

	log.Printf("[TIER 2 ACTION] PgBouncer tuned on-the-fly -> default_pool_size = %d (applied in-memory)", targetPoolSize)
	return nil
}

func (t *PgBouncerTuner) GetMaxPoolSize() int64 {
	return t.maxPoolSize
}

func (t *PgBouncerTuner) SetMaxPoolSize(val int64) {
	if val >= 25 {
		t.maxPoolSize = val
	}
}
