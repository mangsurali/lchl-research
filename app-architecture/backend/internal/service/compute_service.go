package service

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"time"

	"github.com/benchmark/backend/internal/domain"
	"golang.org/x/crypto/pbkdf2"
)

type ComputeService struct{}

func NewComputeService() *ComputeService {
	return &ComputeService{}
}

func (s *ComputeService) ExecuteHashVerify(ctx context.Context, iterations int, payload string) (*domain.ComputeHashResponse, error) {
	if iterations <= 0 {
		iterations = 2000
	}
	if iterations > 20000 {
		iterations = 20000
	}

	start := time.Now()

	if payload == "" {
		payload = "benchmark-cpu-stress-workload-payload-string"
	}

	salt := []byte("fixed-benchmark-salt-token-value")
	
	// CPU compute pass 1: PBKDF2 key derivation with SHA-256
	// iterations parameter directly controls CPU cycles
	derivedKey := pbkdf2.Key([]byte(payload), salt, iterations, 64, sha256.New)

	// CPU compute pass 2: Recursive Gzip compression & decompression passes to stress CPU L1/L2 cache
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(derivedKey)
	zw.Close()

	zr, _ := gzip.NewReader(&buf)
	decompressed, _ := io.ReadAll(zr)
	zr.Close()

	// Final hashing
	finalHash := sha256.Sum256(decompressed)
	hashStr := hex.EncodeToString(finalHash[:])

	durationMs := time.Since(start).Seconds() * 1000.0

	return &domain.ComputeHashResponse{
		Iterations: iterations,
		HashResult: hashStr,
		DurationMs: durationMs,
		Algorithm:  "PBKDF2-SHA256+GzipMultiPass",
	}, nil
}

// GenerateRandomBytes helper
func GenerateRandomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}
