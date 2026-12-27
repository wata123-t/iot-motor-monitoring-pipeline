package telemetry

import (
	"context"
	"os"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// ┌─────────────────────────────────────────────────────────────────────────┐
// │ InitOTel：OpenTelemetry（Prometheus メトリクス ＆ Tempo トレース）初期化 │
// │  ├─ [1] サービス識別用リソース定義（ServiceName / ServiceVersion）      │
// │  ├─ [2] Prometheus Exporter の初期化（/metrics 公開用 MeterProvider）   │
// │  ├─ [3] Tempo (OTLP gRPC) Exporter の初期化（バッチ非同期送信）         │
// │  └─ [4] グレースフルシャットダウン用クリーンアップ関数の返却            │
// └─────────────────────────────────────────────────────────────────────────┘
func InitOTel(ctx context.Context) (func(context.Context) error, error) {
	// ── [1] サービス識別用リソース属性の定義（Grafana/Tempo上での識別子） ──
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName("iot-backend-server"),
			semconv.ServiceVersion("v3.0.0"),
		),
	)
	if err != nil {
		return nil, err
	}

	// ── [2] Prometheus Exporter の初期化（/metrics で公開される） ──
	promExporter, err := prometheus.New()
	if err != nil {
		return nil, err
	}
	meterProvider := metric.NewMeterProvider(
		metric.WithResource(res),
		metric.WithReader(promExporter),
	)
	otel.SetMeterProvider(meterProvider)

	// ── [3] Tempo (OTLP gRPC) Exporter の初期化 ──
	tempoEndpoint := os.Getenv("TEMPO_ENDPOINT")
	if tempoEndpoint == "" {
		tempoEndpoint = "tempo-svc:4317"
	}

	traceExporter, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(tempoEndpoint),
		otlptracegrpc.WithInsecure(),
	)
	if err != nil {
		return nil, err
	}

	// 全パケットでトレースすると重いため、バッチ送信しつつアプリ側（1%サンプリング）で間引く設定
	tracerProvider := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithBatcher(traceExporter),
	)
	otel.SetTracerProvider(tracerProvider)

	// ── [4] シャットダウン用関数を返却（終了時に未送信のトレースをフラッシュ） ──
	return func(c context.Context) error {
		_ = meterProvider.Shutdown(c)
		return traceExporter.Shutdown(c)
	}, nil
}
