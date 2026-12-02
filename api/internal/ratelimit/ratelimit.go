// Package ratelimit limits how often one caller may call the API, so that
// a flood of requests from one address or one account cannot take the
// service down for everyone (decision 0021). Counts are kept in Redis,
// shared by every copy of the API.
//
// A key names who is counted: a client address or a user id. Keys are
// hashed before they reach Redis, so no address sits there in the clear.
// Never log a key.
package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/go-redis/redis_rate/v10"
	"github.com/redis/go-redis/v9"
)

// Limit is how many requests are allowed per period, with bursts of up to
// Burst at once.
type Limit struct {
	Rate   int
	Burst  int
	Period time.Duration
}

// PerMinute is n requests a minute, with bursts of n.
func PerMinute(n int) Limit { return Limit{Rate: n, Burst: n, Period: time.Minute} }

// Decision says whether a request may go ahead and, if not, when the
// caller may try again.
type Decision struct {
	Allowed    bool
	RetryAfter time.Duration
}

// Limiter decides whether one more request for key is within the limit.
// An error means it could not tell; callers let the request through.
type Limiter interface {
	Allow(ctx context.Context, scope, key string, l Limit) (Decision, error)
}

// Redis is a Limiter that keeps its counts in Redis, with the generic cell
// rate algorithm: a burst is allowed, then requests are spread out.
type Redis struct {
	client  *redis.Client
	limiter *redis_rate.Limiter
}

// NewRedis connects to the Redis at url (redis:// or rediss://). Close
// it when done. The URL may hold a password, so errors never repeat it.
func NewRedis(url string) (*Redis, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("ratelimit: REDIS_URL is not a valid Redis URL")
	}
	client := redis.NewClient(opts)
	return &Redis{client: client, limiter: redis_rate.NewLimiter(client)}, nil
}

// Allow counts one request for key within scope.
func (r *Redis) Allow(ctx context.Context, scope, key string, l Limit) (Decision, error) {
	res, err := r.limiter.Allow(ctx, Key(scope, key), redis_rate.Limit{Rate: l.Rate, Burst: l.Burst, Period: l.Period})
	if err != nil {
		return Decision{}, fmt.Errorf("ratelimit: %w", err)
	}
	return Decision{Allowed: res.Allowed > 0, RetryAfter: max(res.RetryAfter, 0)}, nil
}

// Ping checks that Redis answers.
func (r *Redis) Ping(ctx context.Context) error {
	if err := r.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("ratelimit: %w", err)
	}
	return nil
}

// Close closes the connection.
func (r *Redis) Close() error { return r.client.Close() }

// Key is what is stored in Redis for key within scope: the scope and a
// hash of the key.
func Key(scope, key string) string {
	sum := sha256.Sum256([]byte(scope + "\x00" + key))
	return "writ:rl:" + scope + ":" + hex.EncodeToString(sum[:16])
}
