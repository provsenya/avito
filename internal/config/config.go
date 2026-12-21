package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/provsenya/avito/internal/infra/resilience"
)

const (
	HTTPAddr        = "HTTP_ADDR"
	LogLevel        = "LOG_LEVEL"
	ShutdownTimeout = "SHUTDOWN_TIMEOUT"

	DatabaseURL             = "DATABASE_URL"
	DatabaseMaxConns        = "DATABASE_MAX_CONNS"
	DatabaseMinConns        = "DATABASE_MIN_CONNS"
	DatabaseMaxConnLifetime = "DATABASE_MAX_CONN_LIFETIME"
	DatabaseConnectTimeout  = "DATABASE_CONNECT_TIMEOUT"
	DatabaseQueryTimeout    = "DATABASE_QUERY_TIMEOUT"

	HTTPReadTimeout       = "HTTP_READ_TIMEOUT"
	HTTPReadHeaderTimeout = "HTTP_READ_HEADER_TIMEOUT"
	writeTimeoutEnv       = "HTTP_WRITE_TIMEOUT"
	HTTPIdleTimeout       = "HTTP_IDLE_TIMEOUT"
)

type Config struct {
	Retry           resilience.Policy
	Outbox          OutboxConfig
	HTTPAddr        string
	GRPCAddr        string
	Kafka           KafkaConfig
	LogLevel        slog.Level
	ShutdownTimeout time.Duration

	Database  DatabaseConfig
	Telemetry TelemetryConfig
	Positions PositionConfig
	Push      PushConfig

	ReadTimeout       time.Duration
	ReadHeaderTimeout time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
}

type DatabaseConfig struct {
	URL             string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	ConnectTimeout  time.Duration
	QueryTimeout    time.Duration
}

type TelemetryConfig struct{ Endpoint, Protocol, Sampler string }

type PositionConfig struct {
	CheckInterval, StaleAfter time.Duration
	Workers, QueueSize        int
}
type PushConfig struct {
	RPS            float64
	Burst          int
	Address        string
	RequestTimeout time.Duration
}

func Load() (Config, error) {
	var cfg Config
	var err error

	if cfg.HTTPAddr, err = required(HTTPAddr); err != nil {
		return Config{}, err
	}

	rawLevel, err := required(LogLevel)
	if err != nil {
		return Config{}, err
	}
	if err := cfg.LogLevel.UnmarshalText([]byte(rawLevel)); err != nil {
		return Config{}, fmt.Errorf("invalid LOG_LEVEL: %w", err)
	}

	if cfg.ShutdownTimeout, err = positiveDuration(ShutdownTimeout); err != nil {
		return Config{}, err
	}

	if cfg.ReadTimeout, err = positiveDuration(HTTPReadTimeout); err != nil {
		return Config{}, err
	}
	if cfg.ReadHeaderTimeout, err = positiveDuration(HTTPReadHeaderTimeout); err != nil {
		return Config{}, err
	}
	if cfg.WriteTimeout, err = positiveDuration(writeTimeoutEnv); err != nil {
		return Config{}, err
	}
	if cfg.IdleTimeout, err = positiveDuration(HTTPIdleTimeout); err != nil {
		return Config{}, err
	}

	if err := loadDatabase(&cfg.Database); err != nil {
		return Config{}, err
	}
	if err := loadTelemetry(&cfg.Telemetry); err != nil {
		return Config{}, err
	}
	if err := loadPositions(&cfg.Positions, &cfg.Push); err != nil {
		return Config{}, err
	}
	if cfg.GRPCAddr, err = required("GRPC_ADDR"); err != nil {
		return Config{}, err
	}
	if err := loadKafka(&cfg.Kafka); err != nil {
		return Config{}, err
	}
	if err := loadResilience(&cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func loadDatabase(db *DatabaseConfig) error {
	var err error
	if db.URL, err = required(DatabaseURL); err != nil {
		return err
	}
	if db.MaxConns, err = int32Value(DatabaseMaxConns); err != nil {
		return err
	}
	if db.MinConns, err = int32Value(DatabaseMinConns); err != nil {
		return err
	}
	if db.MaxConns < 1 || db.MinConns < 0 || db.MinConns > db.MaxConns {
		return fmt.Errorf("invalid database pool sizes")
	}

	if db.MaxConnLifetime, err = positiveDuration(DatabaseMaxConnLifetime); err != nil {
		return err
	}
	if db.ConnectTimeout, err = positiveDuration(DatabaseConnectTimeout); err != nil {
		return err
	}
	if db.QueryTimeout, err = positiveDuration(DatabaseQueryTimeout); err != nil {
		return err
	}
	return nil
}

func loadTelemetry(cfg *TelemetryConfig) error {
	var err error

	if cfg.Endpoint, err = required("OTEL_EXPORTER_OTLP_ENDPOINT"); err != nil {
		return err
	}
	if cfg.Protocol, err = required("OTEL_EXPORTER_OTLP_PROTOCOL"); err != nil {
		return err
	}
	if cfg.Protocol != "grpc" && cfg.Protocol != "http/protobuf" {
		return fmt.Errorf("invalid OTEL_EXPORTER_OTLP_PROTOCOL")
	}
	if cfg.Sampler, err = required("OTEL_TRACES_SAMPLER"); err != nil {
		return err
	}
	return nil
}

func required(name string) (string, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return "", fmt.Errorf("%s is required", name)
	}

	return value, nil
}

func positiveDuration(name string) (time.Duration, error) {
	value, err := required(name)
	if err != nil {
		return 0, err
	}

	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	if duration <= 0 {
		return 0, fmt.Errorf("%s must be positive", name)
	}
	return duration, nil
}

func int32Value(name string) (int32, error) {
	value, err := required(name)
	if err != nil {
		return 0, err
	}

	number, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	return int32(number), nil
}

func loadPositions(positions *PositionConfig, push *PushConfig) error {
	var err error
	if positions.CheckInterval, err = positiveDuration("POSITION_CHECK_INTERVAL"); err != nil {
		return err
	}
	if positions.StaleAfter, err = positiveDuration("POSITION_STALE_AFTER"); err != nil {
		return err
	}
	workers, err := int32Value("POSITION_WORKERS")
	if err != nil {
		return err
	}
	size, err := int32Value("POSITION_QUEUE_SIZE")
	if err != nil {
		return err
	}
	if workers <= 0 || size <= 0 {
		return fmt.Errorf("POSITION_WORKERS and POSITION_QUEUE_SIZE must be positive")
	}
	positions.Workers, positions.QueueSize = int(workers), int(size)
	if push.Address, err = required("PUSH_GRPC_ADDR"); err != nil {
		return err
	}

	if push.RequestTimeout, err = positiveDuration("PUSH_REQUEST_TIMEOUT"); err != nil {
		return err
	}
	return nil
}

type KafkaConfig struct {
	Brokers                                     []string
	EventsTopic, CommandsTopic, DLQTopic, Group string
	Workers                                     int
	Timeout, ProcessingTimeout                  time.Duration
}

func loadKafka(cfg *KafkaConfig) error {
	raw, err := required("BROKER_BROKERS")
	if err != nil {
		return err
	}
	for _, broker := range strings.Split(raw, ",") {
		broker = strings.TrimSpace(broker)
		if broker == "" {
			return fmt.Errorf("BROKER_BROKERS contains an empty address")
		}
		cfg.Brokers = append(cfg.Brokers, broker)
	}
	for name, target := range map[string]*string{"TRIP_EVENTS_TOPIC": &cfg.EventsTopic, "TRIP_COMMANDS_TOPIC": &cfg.CommandsTopic, "TRIP_COMMANDS_DLQ_TOPIC": &cfg.DLQTopic, "CONSUMER_GROUP": &cfg.Group} {
		value, err := required(name)
		if err != nil {
			return err
		}
		*target = value
	}
	workers, err := int32Value("CONSUMER_WORKERS")
	if err != nil {
		return err
	}
	if workers <= 0 {
		return fmt.Errorf("CONSUMER_WORKERS must be positive")
	}
	cfg.Workers = int(workers)
	if cfg.Timeout, err = positiveDuration("BROKER_REQUEST_TIMEOUT"); err != nil {
		return err
	}
	if cfg.Timeout < time.Second {
		return fmt.Errorf("BROKER_REQUEST_TIMEOUT must be at least 1s")
	}
	if cfg.ProcessingTimeout, err = positiveDuration("COMMAND_PROCESSING_TIMEOUT"); err != nil {
		return err
	}
	return nil
}
