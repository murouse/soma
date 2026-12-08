package metrics

import (
	"fmt"
	"time"
)

func Default() *Config {
	return &Config{
		Port:            1484,
		Path:            "/metrics",
		ShutdownTimeout: time.Second,
	}
}

func DefaultWith(opts ...Option) (*Config, error) {
	cfg := Default()
	if err := cfg.Apply(opts...); err != nil {
		return nil, fmt.Errorf("apply options: %w", err)
	}
	return cfg, nil
}
