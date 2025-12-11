package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
)

const (
	windowSize       = 50
	redisListKey     = "metrics"
	redisHistorySize = windowSize * 10
)

type Metric struct {
	Timestamp int64   `json:"timestamp"`
	CPU       float64 `json:"cpu"`
	RPS       float64 `json:"rps"`
}

type AnalyticsResult struct {
	Count          int       `json:"count"`
	AvgRPS         float64   `json:"avg_rps"`
	StdRPS         float64   `json:"std_rps"`
	LastRPS        float64   `json:"last_rps"`
	LastZScore     float64   `json:"last_zscore"`
	IsLastAnomaly  bool      `json:"is_last_anomaly"`
	WindowRPS      []float64 `json:"window_rps"`
	AnomalyRate    float64   `json:"anomaly_rate"`
	LastUpdateTime time.Time `json:"last_update_time"`
}

type AnalyticsState struct {
	mu  sync.RWMutex
	res AnalyticsResult
}

func NewAnalyticsState() *AnalyticsState {
	return &AnalyticsState{}
}

func (s *AnalyticsState) Update(res AnalyticsResult) {
	s.mu.Lock()
	s.res = res
	s.mu.Unlock()
}

func (s *AnalyticsState) Snapshot() AnalyticsResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	copyWindow := append([]float64(nil), s.res.WindowRPS...)
	res := s.res
	res.WindowRPS = copyWindow
	return res
}

var (
	httpRequestsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total HTTP requests by endpoint and status.",
		},
		[]string{"endpoint", "status"},
	)
	httpLatency = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "http_request_latency_seconds",
			Help:    "HTTP request latency by endpoint and status.",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"endpoint", "status"},
	)
	anomaliesTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "anomalies_total",
			Help: "Total anomalies detected.",
		},
	)
	anomalyRateGauge = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "anomaly_rate",
			Help: "Current anomaly rate in the sliding window.",
		},
	)
	currentRPSGauge = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "current_rps",
			Help: "Last observed RPS value.",
		},
	)
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func prometheusMiddleware(endpoint string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next(rec, r)
		duration := time.Since(start).Seconds()
		statusCode := strconv.Itoa(rec.status)
		httpRequestsTotal.WithLabelValues(endpoint, statusCode).Inc()
		httpLatency.WithLabelValues(endpoint, statusCode).Observe(duration)
	}
}

func ingestHandler(rdb *redis.Client, ch chan<- Metric) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var m Metric
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			http.Error(w, "bad request: "+err.Error(), http.StatusBadRequest)
			return
		}
		if m.Timestamp == 0 {
			m.Timestamp = time.Now().Unix()
		}

		payload, err := json.Marshal(m)
		if err != nil {
			http.Error(w, "failed to marshal metric", http.StatusInternalServerError)
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 750*time.Millisecond)
		defer cancel()
		if err := rdb.LPush(ctx, redisListKey, payload).Err(); err != nil {
			log.Printf("redis LPUSH failed: %v", err)
		}
		if err := rdb.LTrim(ctx, redisListKey, 0, redisHistorySize-1).Err(); err != nil {
			log.Printf("redis LTRIM failed: %v", err)
		}

		select {
		case ch <- m:
		default:
			log.Printf("analytics channel full, dropping metric")
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "queued"})
	}
}

func analyzeHandler(state *AnalyticsState) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result := state.Snapshot()
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(result); err != nil {
			http.Error(w, "failed to encode response", http.StatusInternalServerError)
			return
		}
	}
}

func healthHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func analyticsWorker(ctx context.Context, ch <-chan Metric, state *AnalyticsState) {
	window := make([]float64, 0, windowSize)

	for {
		select {
		case <-ctx.Done():
			return
		case m := <-ch:
			window = append(window, m.RPS)
			if len(window) > windowSize {
				window = window[len(window)-windowSize:]
			}

			count := len(window)
			if count == 0 {
				continue
			}

			var sum float64
			for _, v := range window {
				sum += v
			}
			mean := sum / float64(count)

			var variance float64
			for _, v := range window {
				diff := v - mean
				variance += diff * diff
			}
			variance /= float64(count)
			std := math.Sqrt(variance)

			lastRPS := window[count-1]
			var z float64
			if std > 0 {
				z = (lastRPS - mean) / std
			}

			anomalies := 0
			if std > 0 {
				for _, v := range window {
					if math.Abs((v-mean)/std) > 2 {
						anomalies++
					}
				}
			}
			anomalyRate := 0.0
			if count > 0 {
				anomalyRate = float64(anomalies) / float64(count)
			}

			isAnomaly := std > 0 && math.Abs(z) > 2
			if isAnomaly {
				anomaliesTotal.Inc()
			}
			anomalyRateGauge.Set(anomalyRate)
			currentRPSGauge.Set(lastRPS)

			state.Update(AnalyticsResult{
				Count:          count,
				AvgRPS:         mean,
				StdRPS:         std,
				LastRPS:        lastRPS,
				LastZScore:     z,
				IsLastAnomaly:  isAnomaly,
				WindowRPS:      append([]float64(nil), window...),
				AnomalyRate:    anomalyRate,
				LastUpdateTime: time.Now(),
			})
		}
	}
}

func mustParseDB(value string) (int, error) {
	if value == "" {
		return 0, nil
	}
	db, err := strconv.Atoi(value)
	if err != nil {
		return 0, errors.New("REDIS_DB must be an integer")
	}
	return db, nil
}

func getenv(key, fallback string) string {
	val := os.Getenv(key)
	if val == "" {
		return fallback
	}
	return val
}

func main() {
	prometheus.MustRegister(httpRequestsTotal, httpLatency, anomaliesTotal, anomalyRateGauge, currentRPSGauge)

	redisAddr := getenv("REDIS_ADDR", "redis:6379")
	redisDBVal := getenv("REDIS_DB", "0")
	httpAddr := getenv("HTTP_ADDR", ":8090")

	dbIdx, err := mustParseDB(redisDBVal)
	if err != nil {
		log.Fatalf("invalid REDIS_DB: %v", err)
	}

	rdb := redis.NewClient(&redis.Options{
		Addr: redisAddr,
		DB:   dbIdx,
	})

	ctxPing, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	if err := rdb.Ping(ctxPing).Err(); err != nil {
		log.Printf("redis ping failed (continuing): %v", err)
	}
	cancel()

	metricsCh := make(chan Metric, 1024)
	state := NewAnalyticsState()
	go analyticsWorker(context.Background(), metricsCh, state)

	mux := http.NewServeMux()
	mux.Handle("/ingest", prometheusMiddleware("ingest", ingestHandler(rdb, metricsCh)))
	mux.Handle("/analyze", prometheusMiddleware("analyze", analyzeHandler(state)))
	mux.Handle("/healthz", prometheusMiddleware("healthz", healthHandler))
	mux.Handle("/metrics", promhttp.Handler())

	server := &http.Server{
		Addr:              httpAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("starting server on %s (redis at %s db %d)", httpAddr, redisAddr, dbIdx)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server error: %v", err)
	}
}
