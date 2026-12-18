package service

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/benchmark/backend/internal/domain"
	"github.com/benchmark/backend/internal/repository"
	"github.com/redis/go-redis/v9"
)

type ProductService struct {
	productRepo *repository.ProductRepo
	redisRepo   *repository.RedisRepo
}

func NewProductService(productRepo *repository.ProductRepo, redisRepo *repository.RedisRepo) *ProductService {
	return &ProductService{
		productRepo: productRepo,
		redisRepo:   redisRepo,
	}
}

// GetProductByID returns the product and a cache indicator ("HIT" or "MISS")
func (s *ProductService) GetProductByID(ctx context.Context, id int) (*domain.Product, string, error) {
	// 1. Check Redis Cache
	cached, err := s.redisRepo.GetProductCache(ctx, id)
	if err == nil && cached != nil {
		return cached, "HIT", nil
	}

	if err != nil && !errors.Is(err, redis.Nil) {
		log.Printf("Redis cache get error for product %d: %v", id, err)
	}

	// 2. Fetch from Database
	product, err := s.productRepo.GetByID(ctx, id)
	if err != nil {
		return nil, "MISS", err
	}

	// 3. Populate Redis Cache asynchronously or with 60s TTL
	go func(p *domain.Product) {
		bgCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := s.redisRepo.SetProductCache(bgCtx, p, 60*time.Second); err != nil {
			log.Printf("Failed to set Redis cache for product %d: %v", p.ID, err)
		}
	}(product)

	return product, "MISS", nil
}

func (s *ProductService) ListSample(ctx context.Context, limit int) ([]domain.Product, error) {
	return s.productRepo.ListSample(ctx, limit)
}
