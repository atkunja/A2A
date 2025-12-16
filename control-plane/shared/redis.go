package shared

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

func NewRedisClient(addr string) (*redis.Client, error) {
	client := redis.NewClient(&redis.Options{
		Addr: addr,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to redis: %w", err)
	}

	return client, nil
}

func CheckNonce(ctx context.Context, client *redis.Client, agentID, nonce string, ttl time.Duration) (bool, error) {
	key := fmt.Sprintf("nonce:%s:%s", agentID, nonce)
	
	exists, err := client.Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}
	
	if exists > 0 {
		return false, nil // Nonce already used
	}
	
	// Set nonce with TTL
	err = client.Set(ctx, key, "1", ttl).Err()
	if err != nil {
		return false, err
	}
	
	return true, nil
}

