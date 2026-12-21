package httpapp

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type RecommendationSettings struct {
	MaxActive       int
	MaxQueue        int
	Workers         int
	BatchSize       int
	Window          int
	RankingAddr     string
	RankingTimeout  time.Duration
	RankingFallback bool
}

func defaultRecommendationSettings() RecommendationSettings {
	return RecommendationSettings{
		MaxActive:       16,
		MaxQueue:        32,
		Workers:         4,
		BatchSize:       10,
		Window:          100,
		RankingAddr:     "127.0.0.1:9090",
		RankingTimeout:  500 * time.Millisecond,
		RankingFallback: true,
	}
}

func (c Config) RecommendationSettings() RecommendationSettings {
	def := defaultRecommendationSettings()
	if c.Recommendations == (RecommendationSettings{}) {
		return def
	}

	s := c.Recommendations
	if s.RankingAddr == "" {
		s.RankingAddr = def.RankingAddr
	}
	if s.RankingTimeout <= 0 {
		s.RankingTimeout = def.RankingTimeout
	}

	return s
}

type Config struct {
	DemoMode                      bool
	Recommendations               RecommendationSettings
	Addr                          string
	UpstreamURL                   string
	CommandTimeout                time.Duration
	UpstreamTimeout               time.Duration
	UpstreamDialTimeout           time.Duration
	UpstreamResponseHeaderTimeout time.Duration
	UpstreamMaxBody               int64
	ReadHeaderTimeout             time.Duration
	IdleTimeout                   time.Duration
	MaxHeaderBytes                int
	ShutdownTimeout               time.Duration
}

func LoadConfig() (Config, error) {
	cfg := Config{
		Addr:        env("ADDR", "127.0.0.1:8080"),
		UpstreamURL: env("UPSTREAM_URL", "http://127.0.0.1:8081"),
	}

	host, port, err := net.SplitHostPort(cfg.Addr)

	if err != nil || strings.ContainsAny(host, "/ \t\r\n") {
		return Config{}, fmt.Errorf("SKILLSWAP_ADDR must be a host:port address")
	}

	if !validPort(port) {
		return Config{}, fmt.Errorf("SKILLSWAP_ADDR port must be between 1 and 65535")
	}

	upstream, err := url.Parse(cfg.UpstreamURL)

	if err != nil ||
		(upstream.Scheme != "http" && upstream.Scheme != "https") ||
		upstream.Hostname() == "" ||
		upstream.User != nil ||
		upstream.RawQuery != "" ||
		upstream.ForceQuery ||
		strings.Contains(cfg.UpstreamURL, "#") {
		return Config{}, fmt.Errorf("SKILLSWAP_UPSTREAM_URL must be an absolute HTTP(S) base URL without credentials, query, or fragment")
	}

	port = upstream.Port()

	if strings.HasSuffix(upstream.Host, ":") ||
		(port != "" && !validPort(port)) {
		return Config{}, fmt.Errorf("SKILLSWAP_UPSTREAM_URL port must be between 1 and 65535")
	}

	durations := []struct {
		key, fallback string
		target        *time.Duration
	}{
		{"COMMAND_TIMEOUT", "2s", &cfg.CommandTimeout},
		{"UPSTREAM_TIMEOUT", "3s", &cfg.UpstreamTimeout},
		{"UPSTREAM_DIAL_TIMEOUT", "500ms", &cfg.UpstreamDialTimeout},
		{"UPSTREAM_RESPONSE_HEADER_TIMEOUT", "3s", &cfg.UpstreamResponseHeaderTimeout},
		{"READ_HEADER_TIMEOUT", "2s", &cfg.ReadHeaderTimeout},
		{"IDLE_TIMEOUT", "30s", &cfg.IdleTimeout},
		{"SHUTDOWN_TIMEOUT", "5s", &cfg.ShutdownTimeout},
	}

	for _, setting := range durations {
		value, err := time.ParseDuration(
			env(setting.key, setting.fallback),
		)

		if err != nil || value <= 0 {
			return Config{}, fmt.Errorf(
				"SKILLSWAP_%s must be a positive duration",
				setting.key,
			)
		}

		*setting.target = value
	}

	cfg.UpstreamMaxBody, err = strconv.ParseInt(
		env("UPSTREAM_MAX_BODY", "65536"),
		10,
		63,
	)

	if err != nil || cfg.UpstreamMaxBody <= 0 {
		return Config{}, fmt.Errorf("SKILLSWAP_UPSTREAM_MAX_BODY must be a positive byte limit below 2^62")
	}

	headerBytes, err := strconv.ParseInt(
		env("MAX_HEADER_BYTES", "16384"),
		10,
		32,
	)

	if err != nil || headerBytes <= 0 {
		return Config{}, fmt.Errorf("SKILLSWAP_MAX_HEADER_BYTES must be a positive byte limit below 2^31")
	}

	cfg.MaxHeaderBytes = int(headerBytes)

	cfg.Recommendations = defaultRecommendationSettings()

	settings := []struct {
		key     string
		target  *int
		minimum int
	}{
		{"MAX_ACTIVE", &cfg.Recommendations.MaxActive, 1},
		{"MAX_QUEUE", &cfg.Recommendations.MaxQueue, 0},
		{"REC_WORKERS", &cfg.Recommendations.Workers, 1},
		{"REC_BATCH_SIZE", &cfg.Recommendations.BatchSize, 1},
		{"REC_WINDOW", &cfg.Recommendations.Window, 1},
	}

	for _, setting := range settings {
		value, err := strconv.Atoi(
			env(setting.key, strconv.Itoa(*setting.target)),
		)

		if err != nil || value < setting.minimum {
			return Config{}, fmt.Errorf(
				"SKILLSWAP_%s must be an integer >= %d",
				setting.key,
				setting.minimum,
			)
		}

		*setting.target = value
	}

	cfg.Recommendations.RankingAddr = env("RANKING_ADDR", cfg.Recommendations.RankingAddr)
	rankHost, rankPort, err := net.SplitHostPort(cfg.Recommendations.RankingAddr)
	if err != nil || rankHost == "" || strings.ContainsAny(rankHost, "/ \t\r\n") {
		return Config{}, fmt.Errorf("SKILLSWAP_RANKING_ADDR must be a host:port address")
	}
	if !validPort(rankPort) {
		return Config{}, fmt.Errorf("SKILLSWAP_RANKING_ADDR port must be between 1 and 65535")
	}

	cfg.Recommendations.RankingTimeout, err = time.ParseDuration(
		env("RANKING_TIMEOUT", cfg.Recommendations.RankingTimeout.String()),
	)
	if err != nil || cfg.Recommendations.RankingTimeout <= 0 {
		return Config{}, fmt.Errorf("SKILLSWAP_RANKING_TIMEOUT must be a positive duration")
	}

	cfg.Recommendations.RankingFallback, err = strconv.ParseBool(
		env("RANKING_FALLBACK", strconv.FormatBool(cfg.Recommendations.RankingFallback)),
	)
	if err != nil {
		return Config{}, fmt.Errorf("SKILLSWAP_RANKING_FALLBACK must be a boolean")
	}

	return cfg, nil
}

func env(key, fallback string) string {
	if value, ok := os.LookupEnv("SKILLSWAP_" + key); ok {
		return value
	}

	return fallback
}

func validPort(port string) bool {
	number, err := strconv.ParseUint(port, 10, 16)
	return err == nil && number > 0
}
