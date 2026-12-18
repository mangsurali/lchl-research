package main

import (
	"testing"
)

func TestCalculateDesiredReplicas(t *testing.T) {
	baseThreshold := 1000.0
	stepSize := 200.0
	minReplicas := 2
	maxReplicas := 8

	tests := []struct {
		name     string
		latency  float64
		expected int
	}{
		// Nominal / Below threshold -> MinReplicas (2)
		{"Zero latency", 0.0, 2},
		{"Low latency 100ms", 100.0, 2},
		{"Medium latency 500ms", 500.0, 2},
		{"Under threshold 999.9ms", 999.9, 2},

		// Base Threshold Reached (1000ms - 1199.9ms) -> 3 pods
		{"Exact Base Threshold 1000ms", 1000.0, 3},
		{"Slightly above threshold 1050ms", 1050.0, 3},
		{"Upper bound step 0 1199.9ms", 1199.9, 3},

		// Step 1: 1200ms - 1399.9ms -> 4 pods
		{"Step 1 exact 1200ms", 1200.0, 4},
		{"Step 1 mid 1300ms", 1300.0, 4},
		{"Step 1 upper 1399.9ms", 1399.9, 4},

		// Step 2: 1400ms - 1599.9ms -> 5 pods
		{"Step 2 exact 1400ms", 1400.0, 5},
		{"Step 2 mid 1500ms", 1500.0, 5},
		{"Step 2 upper 1599.9ms", 1599.9, 5},

		// Step 3: 1600ms - 1799.9ms -> 6 pods
		{"Step 3 exact 1600ms", 1600.0, 6},
		{"Step 3 mid 1700ms", 1700.0, 6},

		// Step 4: 1800ms - 1999.9ms -> 7 pods
		{"Step 4 exact 1800ms", 1800.0, 7},
		{"Step 4 mid 1950ms", 1950.0, 7},

		// Step 5: >= 2000ms -> 8 pods (Max Replicas Cap)
		{"Step 5 exact 2000ms", 2000.0, 8},
		{"Extreme Super Spike 3500ms", 3500.0, 8},
		{"Massive Spike 10000ms", 10000.0, 8},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CalculateDesiredReplicas(tt.latency, baseThreshold, stepSize, minReplicas, maxReplicas)
			if got != tt.expected {
				t.Errorf("CalculateDesiredReplicas(%.1fms) = %d; want %d", tt.latency, got, tt.expected)
			}
		})
	}
}
