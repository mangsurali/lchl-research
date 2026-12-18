package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/benchmark/backend/internal/domain"
	"github.com/benchmark/backend/internal/repository"
)

type AnalyticsService struct {
	analyticsRepo *repository.AnalyticsRepo
	redisRepo     *repository.RedisRepo
}

func NewAnalyticsService(analyticsRepo *repository.AnalyticsRepo, redisRepo *repository.RedisRepo) *AnalyticsService {
	return &AnalyticsService{
		analyticsRepo: analyticsRepo,
		redisRepo:     redisRepo,
	}
}

func (s *AnalyticsService) GetReport(ctx context.Context, bypassCache bool, days int) (*domain.AnalyticsReportResponse, error) {
	if days <= 0 {
		days = 7
	}
	cacheKey := fmt.Sprintf("cache:analytics:report:%d", days)

	// Step 1: Check Redis cache if bypass_cache is false
	if !bypassCache {
		cachedBytes, err := s.redisRepo.GetAnalyticsCache(ctx, cacheKey)
		if err == nil && len(cachedBytes) > 0 {
			var cached domain.AnalyticsReportResponse
			if err := json.Unmarshal(cachedBytes, &cached); err == nil {
				cached.CacheStatus = "HIT"
				return &cached, nil
			}
		}
	}

	// Step 2: Cold Cache / Bypass Cache -> Multi-table complex join execution
	report, err := s.analyticsRepo.GenerateReport(ctx, days)
	if err != nil {
		return nil, err
	}

	if bypassCache {
		report.CacheStatus = "BYPASS"
	} else {
		report.CacheStatus = "MISS"
		// Cache asynchronously in Redis for 60 seconds
		go func(r domain.AnalyticsReportResponse) {
			bgCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			data, err := json.Marshal(r)
			if err == nil {
				if err := s.redisRepo.SetAnalyticsCache(bgCtx, cacheKey, data, 60*time.Second); err != nil {
					log.Printf("Failed to cache analytics report: %v", err)
				}
			}
		}(*report)
	}

	return report, nil
}
