package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"math/rand"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"motor-lgmt/pkg/protocol"
)

// ┌─────────────────────────────────────────────────────────────────────────┐
// │ ① デバイス異常モード定義 ＆ スレッドセーフな状態管理（StateManager）    │
// │  ├─ FaultMode    ：normal（正常）/ bearing（摩耗）/ spike（衝撃）の3種   │
// │  └─ StateManager ：HTTP APIと10並列Goroutine間の競合を防ぐRWMutex管理    │
// └─────────────────────────────────────────────────────────────────────────┘

// モーターの状態モード
type FaultMode string

const (
	ModeNormal  FaultMode = "normal"
	ModeBearing FaultMode = "bearing" // ベアリング摩耗（高周波振動＋温度上昇）
	ModeSpike   FaultMode = "spike"   // 突発的衝撃（高尖度スパイク）
)

// デバイス状態管理（Mutexでスレッドセーフに保護）
type StateManager struct {
	mu    sync.RWMutex
	modes map[uint32]FaultMode
}

func NewStateManager() *StateManager {
	m := make(map[uint32]FaultMode)
	for i := uint32(1); i <= 10; i++ {
		m[i] = ModeNormal
	}
	return &StateManager{modes: m}
}

func (s *StateManager) SetMode(id uint32, mode FaultMode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.modes[id] = mode
}

func (s *StateManager) GetMode(id uint32) FaultMode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.modes[id]
}

func (s *StateManager) GetAll() map[uint32]FaultMode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make(map[uint32]FaultMode)
	for k, v := range s.modes {
		cp[k] = v
	}
	return cp
}

// ┌─────────────────────────────────────────────────────────────────────────┐
// │ ② AWS NLBのIP変動に追従する動的DNS解決（DynamicUDPTarget）              │
// │  ├─ 課題：NLBはAZ障害やスケール時にパブリックIPが動的に切り替わる        │
// │  └─ 対策：30秒ごとに非同期でDNS再解決し、最新のUDP宛先アドレスを保持    │
// └─────────────────────────────────────────────────────────────────────────┘

// AWS NLBのIP変動に追従するための動的UDPターゲット管理
type DynamicUDPTarget struct {
	rawAddr string
	mu      sync.RWMutex
	udpAddr *net.UDPAddr
}

func NewDynamicUDPTarget(rawAddr string) (*DynamicUDPTarget, error) {
	t := &DynamicUDPTarget{rawAddr: rawAddr}
	if err := t.resolve(); err != nil {
		return nil, err
	}
	// 30秒ごとにDNSを再解決してNLBのIP変更に追従
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if err := t.resolve(); err != nil {
				log.Printf("⚠️ DNS re-resolve warning for %s: %v", t.rawAddr, err)
			}
		}
	}()
	return t, nil
}

func (t *DynamicUDPTarget) resolve() error {
	addr, err := net.ResolveUDPAddr("udp", t.rawAddr)
	if err != nil {
		return err
	}
	t.mu.Lock()
	t.udpAddr = addr
	t.mu.Unlock()
	return nil
}

func (t *DynamicUDPTarget) Get() *net.UDPAddr {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.udpAddr
}

// ┌─────────────────────────────────────────────────────────────────────────┐
// │ ③ エントリポイント：UDPソケット開設・制御API起動・10台並列起動          │
// │  ├─ [3-1] 動的DNSターゲットの初期化 ＆ 非接続型UDPソケット（ListenUDP） │
// │  ├─ [3-2] カオスエンジニアリング用 制御HTTP APIサーバー起動 (:8080)     │
// │  └─ [3-3] モーター1〜10号機を1msずつ位相をずらして並列起動（バースト防止）│
// └─────────────────────────────────────────────────────────────────────────┘
func main() {
	targetAddr := os.Getenv("TARGET_UDP_ADDR")
	if targetAddr == "" {
		targetAddr = "127.0.0.1:9000"
	}

	// ── [3-1] 動的DNS解決ターゲットを初期化 ──
	dynTarget, err := NewDynamicUDPTarget(targetAddr)
	if err != nil {
		log.Fatalf("Failed to resolve initial UDP addr: %v", err)
	}

	// 接続固定(DialUDP)ではなく、任意の宛先へ送れるUDPソケットを開く
	conn, err := net.ListenUDP("udp", nil)
	if err != nil {
		log.Fatalf("Failed to listen UDP: %v", err)
	}
	defer conn.Close()

	stateMgr := NewStateManager()

	// ── [3-2] 制御プレーン: 異常注入用のHTTP APIサーバー起動 (:8080) ──
	go startControlAPI(stateMgr)

	fmt.Printf("🚀 Edge Simulator v2 started. Sending 10 motors @ 100Hz to %s\n", targetAddr)

	// ── [3-3] 10台のモーターGoroutineを起動（1msずつずらして送信タイミングを分散） ──
	var wg sync.WaitGroup
	for id := uint32(1); id <= 10; id++ {
		wg.Add(1)
		go runMotor(id, conn, dynTarget, stateMgr, &wg)
		time.Sleep(1 * time.Millisecond)
	}
	wg.Wait()
}

// ┌─────────────────────────────────────────────────────────────────────────┐
// │ ④ カオスエンジニアリング用 制御HTTP API（:8080）                        │
// │  ├─ POST /api/sim/fault     ：指定モーターへ異常（bearing / spike）注入 │
// │  ├─ POST /api/sim/reset     ：指定モーターを正常状態へ復旧              │
// │  ├─ POST /api/sim/reset-all ：全モーターを一括で正常状態へ復旧          │
// │  └─ GET  /api/sim/status    ：全10台の現在モードをJSON形式で返却        │
// └─────────────────────────────────────────────────────────────────────────┘
func startControlAPI(stateMgr *StateManager) {
	mux := http.NewServeMux()

	// 異常注入: POST /api/sim/fault?device_id=3&type=bearing
	mux.HandleFunc("/api/sim/fault", func(w http.ResponseWriter, r *http.Request) {
		idStr := r.URL.Query().Get("device_id")
		faultType := r.URL.Query().Get("type")
		id, err := strconv.Atoi(idStr)
		if err != nil || id < 1 || id > 10 {
			http.Error(w, "invalid device_id (1-10)", http.StatusBadRequest)
			return
		}

		mode := ModeBearing
		if faultType == "spike" {
			mode = ModeSpike
		}
		stateMgr.SetMode(uint32(id), mode)
		fmt.Printf("⚠️ [FAULT INJECTED] Device %d set to mode: %s\n", id, mode)
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "Device %d set to %s\n", id, mode)
	})

	// 正常復旧: POST /api/sim/reset?device_id=3
	mux.HandleFunc("/api/sim/reset", func(w http.ResponseWriter, r *http.Request) {
		idStr := r.URL.Query().Get("device_id")
		id, err := strconv.Atoi(idStr)
		if err != nil || id < 1 || id > 10 {
			http.Error(w, "invalid device_id (1-10)", http.StatusBadRequest)
			return
		}
		stateMgr.SetMode(uint32(id), ModeNormal)
		fmt.Printf("✅ [RESET] Device %d restored to normal\n", id)
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "Device %d reset to normal\n", id)
	})

	// 全台リセット: POST /api/sim/reset-all
	mux.HandleFunc("/api/sim/reset-all", func(w http.ResponseWriter, r *http.Request) {
		for i := uint32(1); i <= 10; i++ {
			stateMgr.SetMode(i, ModeNormal)
		}
		fmt.Println("✅ [RESET ALL] All devices restored to normal")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "All devices reset to normal")
	})

	// 状態一覧確認: GET /api/sim/status
	mux.HandleFunc("/api/sim/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(stateMgr.GetAll())
	})

	fmt.Println("🎛️ Control API listening on HTTP :8080")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatalf("Control API failed: %v", err)
	}
}

// ┌─────────────────────────────────────────────────────────────────────────┐
// │ ⑤ モーター1台分の100Hzテレメトリ生成・36Bバイナリ送信ループ             │
// │  ├─ [5-1] 10ms周期（100Hz）ティッカー ＆ 再利用送信バッファの確保       │
// │  ├─ [5-2] 状態モードに応じた物理波形生成（正常 / 38Hz摩耗 / 突発衝撃）  │
// │  └─ [5-3] 36バイトバイナリへのエンコード ＆ 最新NLB宛先へのUDP送信      │
// └─────────────────────────────────────────────────────────────────────────┘
func runMotor(deviceID uint32, conn *net.UDPConn, dynTarget *DynamicUDPTarget, stateMgr *StateManager, wg *sync.WaitGroup) {
	defer wg.Done()

	// ── [5-1] 100Hz（10ms間隔）周期タイマーと36B送信バッファの確保 ──
	ticker := time.NewTicker(10 * time.Millisecond) // 100Hz
	defer ticker.Stop()

	var seqNum uint64 = 0
	buf := make([]byte, protocol.PacketSize)
	startTime := time.Now()
	baseTemp := 48.0 + float64(deviceID)*0.5
	currentTemp := baseTemp

	for now := range ticker.C {
		seqNum++
		elapsed := now.Sub(startTime).Seconds()
		mode := stateMgr.GetMode(deviceID)

		// ── [5-2] 基本の正常波形生成 ＆ 異常モード別の波形重畳 ──
		// 基本波形：回転数 3000RPM、基本振動 12Hzのサイン波 + ガウスノイズ
		rpm := 3000.0 + rand.NormFloat64()*5.0
		vib := 2.0 + 0.4*math.Sin(2*math.Pi*12.0*elapsed) + rand.NormFloat64()*0.1
		var flag uint32 = 0

		switch mode {
		case ModeNormal:
			// 温度は徐々に基準値へ戻る
			if currentTemp > baseTemp {
				currentTemp -= 0.02
			}
		case ModeBearing:
			// ベアリング摩耗: 38Hzの高周波振動が強く発生 + 温度上昇 + 回転数やや低下
			flag = 1
			rpm -= 45.0
			vib += 3.5 * math.Sin(2*math.Pi*38.0*elapsed) // 38Hzの強い異常ピーク
			if currentTemp < 95.0 {
				currentTemp += 0.05 // 1秒間に約5℃上昇
			}
		case ModeSpike:
			// 突発スパイク: 50回に1回（0.5秒に1回）激しい衝撃が発生
			flag = 2
			if seqNum%50 == 0 {
				vib += 9.5
			}
			if currentTemp < 75.0 {
				currentTemp += 0.02
			}
		}

		// ── [5-3] テレメトリ構造体の組み立て・36Bエンコード・UDP送信 ──
		pkt := protocol.TelemetryPacket{
			DeviceID:    deviceID,
			SeqNum:      seqNum,
			TimestampNs: now.UnixNano(),
			RPM:         float32(rpm),
			Vibration:   float32(vib),
			Temp:        float32(currentTemp + rand.NormFloat64()*0.05),
			Flags:       flag,
		}

		if err := pkt.Encode(buf); err == nil {
			if dest := dynTarget.Get(); dest != nil {
				_, _ = conn.WriteToUDP(buf, dest)
			}
		}
	}
}
