package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/influxdata/influxdb-client-go/v2"
	"github.com/influxdata/influxdb-client-go/v2/api"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"motor-lgmt/internal/analyzer"
	"motor-lgmt/internal/telemetry"
	"motor-lgmt/pkg/protocol"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// Prometheus カスタムメトリクス定義
var (
	packetsReceivedTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "iot_packets_received_total",
		Help: "Total number of valid 36B UDP packets received",
	})
	packetsDroppedTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "iot_packets_dropped_total",
		Help: "Total number of dropped or out-of-order packets",
	})
	analysisDurationSeconds = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "iot_analysis_duration_seconds",
		Help:    "Latency of anomaly detection and RUL estimation in seconds",
		Buckets: []float64{0.00001, 0.00005, 0.0001, 0.0005, 0.001, 0.005, 0.01}, // 10us 〜 10ms
	})
)

var bufPool = sync.Pool{
	New: func() any {
		return make([]byte, protocol.PacketSize)
	},
}

// Workerへ渡すパケットとトレースコンテキストのラッパー
type PacketTask struct {
	Packet protocol.TelemetryPacket
	Ctx    context.Context
	Span   trace.Span
}

// 最新解析結果のインメモリキャッシュ（Grafana HTTP API用）
type ResultStore struct {
	mu      sync.RWMutex
	results map[uint32]analyzer.AnalysisResult
}

func NewResultStore() *ResultStore {
	return &ResultStore{
		results: make(map[uint32]analyzer.AnalysisResult),
	}
}

func (s *ResultStore) Update(id uint32, res analyzer.AnalysisResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results[id] = res
}

func (s *ResultStore) Get(id uint32) (analyzer.AnalysisResult, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	res, ok := s.results[id]
	return res, ok
}

func main() {
	// JSON構造化ログの初期化（Loki連携用）
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// OpenTelemetry (Tempo トレース) の初期化
	shutdownOTel, err := telemetry.InitOTel(ctx)
	if err != nil {
		slog.Warn("Failed to initialize OpenTelemetry (continuing without trace)", "error", err)
	} else {
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = shutdownOTel(shutdownCtx)
		}()
		slog.Info("OpenTelemetry initialized successfully")
	}

	tracer := otel.Tracer("iot-backend-server")

	listenPort := getEnv("UDP_PORT", ":9000")
	apiPort := getEnv("API_PORT", ":8081")
	influxURL := getEnv("INFLUX_URL", "http://influxdb-svc:8086")
	influxToken := getEnv("INFLUX_TOKEN", "my-super-secret-auth-token")
	influxOrg := getEnv("INFLUX_ORG", "iot-org")
	influxBucket := getEnv("INFLUX_BUCKET", "motor-metrics")

	// InfluxDB クライアント初期化
	client := influxdb2.NewClientWithOptions(influxURL, influxToken,
		influxdb2.DefaultOptions().SetBatchSize(100).SetFlushInterval(100))
	defer client.Close()
	writeAPI := client.WriteAPI(influxOrg, influxBucket)

	resultStore := NewResultStore()

	// デバイス1〜10用の専用ChannelとWorker Goroutineを10並列で起動
	workerChans := make(map[uint32]chan PacketTask)
	for id := uint32(1); id <= 10; id++ {
		ch := make(chan PacketTask, 256)
		workerChans[id] = ch
		go runDeviceWorker(id, ch, writeAPI, resultStore, tracer)
	}

	// Grafana向け HTTP API & Prometheus /metrics (:8081)
	go startHTTPServer(apiPort, resultStore)

	// UDP受信開始
	addr, err := net.ResolveUDPAddr("udp", listenPort)
	if err != nil {
		slog.Error("Failed to resolve UDP addr", "error", err)
		os.Exit(1)
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		slog.Error("Failed to listen UDP", "error", err)
		os.Exit(1)
	}
	defer conn.Close()

	slog.Info("IoT Backend Server started", "udp_port", listenPort, "api_port", apiPort)

	var recvCount, dropCount uint64
	lastSeq := make(map[uint32]uint64)

	// 1秒ごとのシステムメトリクス監視ログ
	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r := atomic.SwapUint64(&recvCount, 0)
				d := atomic.SwapUint64(&dropCount, 0)
				slog.Info("Telemetry throughput", "packets_per_sec", r, "dropped_packets", d)
			}
		}
	}()

	// 高速UDP受信・振分ループ
	for {
		select {
		case <-ctx.Done():
			slog.Info("Shutting down UDP receiver...")
			return
		default:
		}

		buf := bufPool.Get().([]byte)
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			bufPool.Put(buf)
			continue
		}

		if n == protocol.PacketSize {
			pkt, err := protocol.Decode(buf)
			if err == nil && pkt.DeviceID >= 1 && pkt.DeviceID <= 10 {
				atomic.AddUint64(&recvCount, 1)
				packetsReceivedTotal.Inc()

				// シーケンス番号によるパケット欠損検知
				if prev, ok := lastSeq[pkt.DeviceID]; ok && pkt.SeqNum > prev+1 {
					missed := pkt.SeqNum - prev - 1
					atomic.AddUint64(&dropCount, missed)
					packetsDroppedTotal.Add(float64(missed))
				}
				lastSeq[pkt.DeviceID] = pkt.SeqNum

				// 1%サンプリング（100回に1回、かつ解析実行タイミングである10の倍数時）で分散トレースを開始
				// 通常時は1%サンプリング、異常フラグあり(Flags != 0)の場合は100%トレース開始
				var taskCtx context.Context
				var rootSpan trace.Span
				if pkt.SeqNum%100 == 0 || (pkt.Flags != 0 && pkt.SeqNum%10 == 0) {
					taskCtx, rootSpan = tracer.Start(context.Background(), "process_telemetry_pipeline",
						trace.WithAttributes(
							attribute.Int("device.id", int(pkt.DeviceID)),
							attribute.Int64("packet.seq_num", int64(pkt.SeqNum)),
						),
					)
				}
				////////////////////////////////////////////////////
				task := PacketTask{
					Packet: pkt,
					Ctx:    taskCtx,
					Span:   rootSpan,
				}

				// ノンブロッキングでデバイス別Workerへ転送
				select {
				case workerChans[pkt.DeviceID] <- task:
				default:
					atomic.AddUint64(&dropCount, 1)
					packetsDroppedTotal.Inc()
					if rootSpan != nil {
						rootSpan.End()
					}
				}
			}
		}
		bufPool.Put(buf)
	}
}

// runDeviceWorker は各デバイス専用のリングバッファ保持・異常検知・RUL予測を実行する
func runDeviceWorker(deviceID uint32, ch <-chan PacketTask, writeAPI api.WriteAPI, store *ResultStore, tracer trace.Tracer) {
	ringBuf := make([]float64, 0, analyzer.WindowSize)
	var lastAlertTime time.Time

	for task := range ch {
		pkt := task.Packet

		// リングバッファに振動値を蓄積（最大256個）
		if len(ringBuf) >= analyzer.WindowSize {
			copy(ringBuf, ringBuf[1:])
			ringBuf[analyzer.WindowSize-1] = float64(pkt.Vibration)
		} else {
			ringBuf = append(ringBuf, float64(pkt.Vibration))
		}

		// 100Hzのうち10回に1回（10Hz = 100ms間隔）で統計解析＆DB保存を実行
		if pkt.SeqNum%10 == 0 {
			// トレース有効時は異常検知解析の子スパンを記録
			var analysisSpan trace.Span
			if task.Span != nil {
				_, analysisSpan = tracer.Start(task.Ctx, "anomaly_and_rul_analysis")
			}

			startAnalysis := time.Now()
			res := analyzer.Analyze(ringBuf, float64(pkt.Temp))
			analysisDurationSeconds.Observe(time.Since(startAnalysis).Seconds())

			if analysisSpan != nil {
				analysisSpan.SetAttributes(
					attribute.Float64("anomaly.score", res.AnomalyScore),
					attribute.Int("motor.status", res.Status),
				)
				analysisSpan.End()
			}

			store.Update(deviceID, res)

			// 異常検知時は構造化WARNログを出力（1デバイスあたり5秒に1回まで抑制）
			if res.Status == 2 && time.Since(lastAlertTime) > 5*time.Second {
				lastAlertTime = time.Now()

				// ★ここを追加：現在のスパンから trace_id を取得
				traceID := ""
				if task.Span != nil && task.Span.SpanContext().HasTraceID() {
					traceID = task.Span.SpanContext().TraceID().String()
				}

				slog.Warn("Anomaly detected on motor",
					"device_id", deviceID,
					"anomaly_score", res.AnomalyScore,
					"rul_seconds", res.RULSeconds,
					"rms", res.RMS,
					"kurtosis", res.Kurtosis,
					"high_freq_energy", res.HighFreqEnergy,
					"temp", pkt.Temp,
					"trace_id", traceID, // ★ここを追加
				)
			}

			// トレース有効時はInfluxDB書き込みの子スパンを記録
			var dbSpan trace.Span
			if task.Span != nil {
				_, dbSpan = tracer.Start(task.Ctx, "influxdb_write_point")
			}

			latencyUs := (time.Now().UnixNano() - pkt.TimestampNs) / 1000
			p := influxdb2.NewPointWithMeasurement("motor_telemetry").
				AddTag("device_id", fmt.Sprintf("%d", deviceID)).
				AddField("rpm", pkt.RPM).
				AddField("vibration", pkt.Vibration).
				AddField("temp", pkt.Temp).
				AddField("rms", res.RMS).
				AddField("kurtosis", res.Kurtosis).
				AddField("high_freq_energy", res.HighFreqEnergy).
				AddField("anomaly_score", res.AnomalyScore).
				AddField("rul_seconds", res.RULSeconds).
				AddField("status", res.Status).
				AddField("latency_us", latencyUs).
				SetTime(time.Unix(0, pkt.TimestampNs))
			writeAPI.WritePoint(p)

			if dbSpan != nil {
				dbSpan.End()
			}
		}

		// ルートスパンが開始されていれば終了
		if task.Span != nil {
			task.Span.End()
		}
	}
}

func startHTTPServer(port string, store *ResultStore) {
	mux := http.NewServeMux()

	// Prometheus メトリクス公開エンドポイント (/metrics)
	mux.Handle("/metrics", promhttp.Handler())

	// GET /api/summary?device_id=1 -> 最新解析サマリーを返却
	mux.HandleFunc("/api/summary", func(w http.ResponseWriter, r *http.Request) {
		idStr := r.URL.Query().Get("device_id")
		id, err := strconv.Atoi(idStr)
		if err != nil || id < 1 || id > 10 {
			id = 1
		}
		res, ok := store.Get(uint32(id))
		if !ok {
			http.Error(w, "no data yet", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_ = json.NewEncoder(w).Encode(res)
	})

	if err := http.ListenAndServe(port, mux); err != nil {
		slog.Error("HTTP API failed", "error", err)
	}
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
