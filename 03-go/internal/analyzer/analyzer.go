package analyzer

import (
	"math"
)

// ┌─────────────────────────────────────────────────────────────────────────┐
// │ 定数 ＆ 解析結果データ構造（AnalysisResult）                            │
// │  ├─ WindowSize     ：判定に用いる直近サンプル数（256件 = 2.56秒分）     │
// │  └─ AnalysisResult ：統計指標（RMS/尖度/高周波）と異常スコア・RUL構造体 │
// └─────────────────────────────────────────────────────────────────────────┘
const (
	WindowSize = 256 // 直近256サンプル（2.56秒分）で判定
)

// AnalysisResult は1回の解析結果サマリー
type AnalysisResult struct {
	RMS            float64 `json:"rms"`
	Kurtosis       float64 `json:"kurtosis"`
	HighFreqEnergy float64 `json:"high_freq_energy"` // 振動の急激な変化率（ガタつき指標）
	AnomalyScore   float64 `json:"anomaly_score"`
	RULSeconds     float64 `json:"rul_seconds"`
	Status         int     `json:"status"` // 0:正常, 1:警告, 2:異常
}

// ┌─────────────────────────────────────────────────────────────────────────┐
// │ Analyze：直近256サンプルの振動波形 ＆ 最新温度からの異常検知・RUL推計   │
// │  ├─ [1] 統計指標の算出（平均・RMS・尖度・高周波エネルギー）             │
// │  ├─ [2] 総合異常スコア（0.0 〜 1.0）の重み付け算出とフェイルセーフ補正  │
// │  └─ [3] 3段階ステータス判定（正常/警告/異常）と RUL（余寿命）推計       │
// └─────────────────────────────────────────────────────────────────────────┘
func Analyze(samples []float64, currentTemp float64) AnalysisResult {
	n := len(samples)
	if n < WindowSize {
		return AnalysisResult{Status: 0, RULSeconds: 3600}
	}

	// ── [1-1] 平均値の算出 ──
	var sum float64
	for _, v := range samples {
		sum += v
	}
	mean := sum / float64(n)

	// ── [1-2] 実効値 (RMS)・尖度 (Kurtosis)・隣接差分の1パス走査計算 ──
	var sqSum, diff2Sum, diff4Sum, stepDiffSum float64
	for i, v := range samples {
		sqSum += v * v
		d := v - mean
		d2 := d * d
		diff2Sum += d2
		diff4Sum += d2 * d2

		// 1つ前のサンプルとの変化量を積算（細かく激しい揺れほど大きくなる）
		if i > 0 {
			stepDiffSum += math.Abs(v - samples[i-1])
		}
	}

	rms := math.Sqrt(sqSum / float64(n))
	variance := diff2Sum / float64(n)
	var kurtosis float64
	if variance > 1e-9 {
		kurtosis = (diff4Sum / float64(n)) / (variance * variance)
	}
	highFreqEnergy := stepDiffSum / float64(n-1)

	// ── [2] 総合異常スコア（0.0 〜 1.0）の算出 ──
	// 高周波(50%)・尖度(30%)・温度(20%)を正規化して合算
	hfScore := math.Min(highFreqEnergy/1.5, 1.0)
	kurtScore := math.Min(math.Max((kurtosis-3.5)/6.0, 0.0), 1.0)
	tempScore := math.Min(math.Max((currentTemp-60.0)/30.0, 0.0), 1.0)

	anomalyScore := math.Min(hfScore*0.5+kurtScore*0.3+tempScore*0.2, 1.0)
	// 単一指標が極端に悪化（0.7超）した場合は下限を0.85に引き上げ（安全側判定）
	if hfScore > 0.7 || kurtScore > 0.7 {
		anomalyScore = math.Max(anomalyScore, 0.85)
	}

	// ── [3] ステータス判定（0:正常, 1:警告, 2:異常）と RUL（余寿命）推計 ──
	status := 0
	rul := 3600.0
	if anomalyScore >= 0.75 {
		status = 2 // 異常
		rul = math.Max(10.0, (1.0-anomalyScore)*600.0)
	} else if anomalyScore >= 0.40 {
		status = 1 // 警告
		rul = 300.0 + (1.0-anomalyScore)*1200.0
	}

	return AnalysisResult{
		RMS:            math.Round(rms*100) / 100,
		Kurtosis:       math.Round(kurtosis*100) / 100,
		HighFreqEnergy: math.Round(highFreqEnergy*100) / 100,
		AnomalyScore:   math.Round(anomalyScore*100) / 100,
		RULSeconds:     math.Round(rul),
		Status:         status,
	}
}
