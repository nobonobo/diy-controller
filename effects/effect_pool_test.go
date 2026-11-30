package effects

import (
	"testing"

	"github.com/nobonobo/q16"
)

var (
	half  = q16.Div(q16.FromInt(1), q16.FromInt(2))
	delta = q16.Div(q16.FromInt(1), q16.FromInt(1000))
)

func startSpring(t *testing.T, pool *EffectPool) *Effect {
	t.Helper()
	id := pool.Allocate()
	if id == 0 {
		t.Fatal("Allocate failed")
	}
	eff := pool.Get(id)
	eff.SetEffectParam(EffectParam{EffectType: EffSpring, Gain: q16.FromInt(1)})
	eff.SetCondition(0, Condition{
		PositiveCoefficient: q16.FromInt(1),
		NegativeCoefficient: q16.FromInt(1),
		PositiveSaturation:  q16.FromInt(1),
		NegativeSaturation:  q16.FromInt(1),
	})
	eff.Start()
	return eff
}

// 軸分離: axis0 にだけ条件を設定したバネは axis1 に力を出さない
func TestCalcSeparatesAxes(t *testing.T) {
	pool := NewEffectPool(2)
	startSpring(t, pool)
	params := &Params{Delta: delta, Angle: half}

	if got := pool.Calc(params, 0); got != -half {
		t.Errorf("axis0 torque = %v, want %v", got, -half)
	}
	if got := pool.Calc(params, 1); got != q16.Zero {
		t.Errorf("axis1 torque = %v, want 0", got)
	}
}

// 経過時間はプール Calc 1回で Delta ちょうど進む（軸ループで2倍にならない）
func TestCalcAdvancesElapsedOncePerCall(t *testing.T) {
	pool := NewEffectPool(2)
	eff := startSpring(t, pool)
	params := &Params{Delta: delta, Angle: half}

	pool.Calc(params, 0)
	if got := eff.ElapsedTime(); got != delta {
		t.Errorf("elapsed after 1 Calc = %v, want %v", got, delta)
	}
	pool.Calc(params, 0)
	if got, want := eff.ElapsedTime(), delta*2; got != want {
		t.Errorf("elapsed after 2 Calc = %v, want %v", got, want)
	}
}

// 定常力の振幅が軸ループで2倍にならない
func TestConstantForceNotDoubled(t *testing.T) {
	pool := NewEffectPool(2)
	id := pool.Allocate()
	eff := pool.Get(id)
	eff.SetEffectParam(EffectParam{EffectType: EffConstant, Gain: q16.FromInt(1)})
	eff.SetPeriodicParam(PeriodicParam{Magnitude: half})
	eff.Start()

	params := &Params{Delta: delta}
	// 定常力は ConstantGain の符号反転仕様で -Magnitude になる
	if got := pool.Calc(params, 0); got != -half {
		t.Errorf("constant torque = %v, want %v", got, -half)
	}
}

// 範囲外の軸への SetCondition / Condition は panic せず無視される
func TestSetConditionOutOfRangeAxis(t *testing.T) {
	pool := NewEffectPool(1)
	id := pool.Allocate()
	eff := pool.Get(id)

	eff.SetCondition(2, Condition{PositiveCoefficient: q16.FromInt(1)})
	eff.SetCondition(255, Condition{PositiveCoefficient: q16.FromInt(1)})
	if got := eff.Condition(2); got.PositiveCoefficient != q16.Zero {
		t.Errorf("Condition(2) = %+v, want zero", got)
	}
	if got := eff.Condition(0); got.PositiveCoefficient != q16.Zero {
		t.Errorf("Condition(0) polluted: %+v", got)
	}
}

// 範囲外の軸で Calc しても panic せず 0 を返す
func TestCalcOutOfRangeAxis(t *testing.T) {
	pool := NewEffectPool(1)
	startSpring(t, pool)
	params := &Params{Delta: delta, Angle: half}
	if got := pool.Calc(params, 2); got != q16.Zero {
		t.Errorf("Calc(axis=2) = %v, want 0", got)
	}
	if got := pool.Calc(params, -1); got != q16.Zero {
		t.Errorf("Calc(axis=-1) = %v, want 0", got)
	}
}

func approxEq(got, want q16.Fixed, tol float32) bool {
	d := got - want
	if d < 0 {
		d = -d
	}
	return d <= q16.FromFloat32(tol)
}

func startPeriodic(t *testing.T, pool *EffectPool, typ EffectType, pp PeriodicParam) *Effect {
	t.Helper()
	id := pool.Allocate()
	if id == 0 {
		t.Fatal("Allocate failed")
	}
	eff := pool.Get(id)
	eff.SetEffectParam(EffectParam{EffectType: typ, Gain: q16.FromInt(1)})
	eff.SetPeriodicParam(pp)
	eff.Start()
	return eff
}

// 有限時間エフェクトは総時間に達したら自動停止する
func TestFiniteEffectAutoStops(t *testing.T) {
	pool := NewEffectPool(2)
	id := pool.Allocate()
	eff := pool.Get(id)
	eff.SetEffectParam(EffectParam{
		EffectType: EffConstant,
		Gain:       q16.FromInt(1),
		Duration:   delta * 10,
	})
	eff.SetPeriodicParam(PeriodicParam{Magnitude: half})
	eff.Start()
	params := &Params{Delta: delta}

	for i := 0; i < 9; i++ {
		if got := pool.Calc(params, 0); got != -half {
			t.Fatalf("tick %d: torque = %v, want %v (still playing)", i+1, got, -half)
		}
	}
	if got := pool.Calc(params, 0); got != q16.Zero {
		t.Errorf("tick 10: torque = %v, want 0 (auto-stopped)", got)
	}
	if eff.State() != EffAllocated {
		t.Errorf("state = %v, want EffAllocated", eff.State())
	}
}

// 再生中の再スタートで経過時間がリセットされ、自動停止が先送りされる
func TestRestartExtendsFiniteEffect(t *testing.T) {
	pool := NewEffectPool(2)
	id := pool.Allocate()
	eff := pool.Get(id)
	eff.SetEffectParam(EffectParam{
		EffectType: EffConstant,
		Gain:       q16.FromInt(1),
		Duration:   delta * 10,
	})
	eff.SetPeriodicParam(PeriodicParam{Magnitude: half})
	eff.Start()
	params := &Params{Delta: delta}

	for i := 0; i < 9; i++ {
		pool.Calc(params, 0)
	}
	eff.Start() // ホストからの再スタート
	for i := 0; i < 9; i++ {
		if got := pool.Calc(params, 0); got != -half {
			t.Fatalf("after restart tick %d: torque = %v, want %v (still playing)", i+1, got, -half)
		}
	}
	if got := pool.Calc(params, 0); got != q16.Zero {
		t.Errorf("after restart tick 10: torque = %v, want 0 (auto-stopped)", got)
	}
}

// Phase オフセットが正弦波の位相をずらす
func TestSinePhaseOffset(t *testing.T) {
	pool := NewEffectPool(2)
	// Phase = π/2: 開始直後から最大になる
	eff := startPeriodic(t, pool, EffSine, PeriodicParam{
		Magnitude: q16.FromInt(1),
		Period:    q16.FromInt(1),
		Phase:     q16.Div(q16.Pi, q16.FromInt(2)),
	})
	_ = eff
	params := &Params{Delta: delta}
	got := pool.Calc(params, 0)
	if !approxEq(got, q16.FromInt(1), 0.02) {
		t.Errorf("sine(phase=π/2, t≈0) = %v, want ≈1", got)
	}

	// Phase = π: 開始直後はほぼ 0
	pool2 := NewEffectPool(2)
	startPeriodic(t, pool2, EffSine, PeriodicParam{
		Magnitude: q16.FromInt(1),
		Period:    q16.FromInt(1),
		Phase:     q16.Pi,
	})
	got = pool2.Calc(params, 0)
	if !approxEq(got, q16.Zero, 0.02) {
		t.Errorf("sine(phase=π, t≈0) = %v, want ≈0", got)
	}
}

// 三角波は周期の 1/4 で +最大、3/4 で -最大になる
// （1/1000 秒は q16 で割り切れず位相がずれるため、割り切れる 1/1024 秒刻みで検証する）
func TestTriangleWaveShape(t *testing.T) {
	pool := NewEffectPool(2)
	startPeriodic(t, pool, EffTriangle, PeriodicParam{
		Magnitude: q16.FromInt(1),
		Period:    q16.FromInt(1),
	})
	params := &Params{Delta: q16.Div(q16.FromInt(1), q16.FromInt(1024))}
	var got q16.Fixed
	for i := 0; i < 256; i++ {
		got = pool.Calc(params, 0)
	}
	if !approxEq(got, q16.FromInt(1), 0.02) {
		t.Errorf("triangle(t=1/4 period) = %v, want ≈1", got)
	}
	for i := 0; i < 512; i++ {
		got = pool.Calc(params, 0)
	}
	if !approxEq(got, -q16.FromInt(1), 0.02) {
		t.Errorf("triangle(t=3/4 period) = %v, want ≈-1", got)
	}
}

// 鋸波（上り）は周期の半分で Magnitude の半分になる
func TestSawtoothUpMidpoint(t *testing.T) {
	pool := NewEffectPool(2)
	startPeriodic(t, pool, EffSawtoothUp, PeriodicParam{
		Magnitude: q16.FromInt(1),
		Period:    q16.FromInt(1),
	})
	params := &Params{Delta: delta}
	var got q16.Fixed
	for i := 0; i < 500; i++ {
		got = pool.Calc(params, 0)
	}
	if !approxEq(got, half, 0.02) {
		t.Errorf("sawtoothUp(t=1/2 period) = %v, want ≈%v", got, half)
	}
}

// TriggerButton 指定時はそのボタンが押されている間だけ力が出る
// カスタム波形: ダウンロードしたサンプルがサンプル周期ごとに再生される
func TestCustomForcePlayback(t *testing.T) {
	pool := NewEffectPool(2)
	id := pool.Allocate()
	eff := pool.Get(id)
	eff.SetEffectParam(EffectParam{EffectType: EffCustom, Gain: q16.FromInt(1)})
	eff.SetCustomParam(CustomParam{
		SampleCount:  3,
		SamplePeriod: q16.Div(q16.FromInt(1), q16.FromInt(10)), // 100ms
	})
	eff.WriteCustomData(0, []byte{127, 0, 129}) // +127, 0, -127
	eff.Start()

	step := q16.Div(q16.FromInt(3), q16.FromInt(50)) // 60ms
	params := &Params{Delta: step}
	// t=60ms → サンプル0 (+1.0)
	if got := pool.Calc(params, 0); !approxEq(got, q16.FromInt(1), 0.02) {
		t.Errorf("t=60ms: torque = %v, want ≈1", got)
	}
	// t=120ms → サンプル1 (0)
	if got := pool.Calc(params, 0); got != q16.Zero {
		t.Errorf("t=120ms: torque = %v, want 0", got)
	}
	// t=180ms → サンプル1 のまま (0)
	if got := pool.Calc(params, 0); got != q16.Zero {
		t.Errorf("t=180ms: torque = %v, want 0", got)
	}
	// t=240ms → サンプル2 (-1.0)
	if got := pool.Calc(params, 0); !approxEq(got, -q16.FromInt(1), 0.02) {
		t.Errorf("t=240ms: torque = %v, want ≈-1", got)
	}
	// t=360ms → 範囲外は最終サンプルで保持 (-1.0)
	pool.Calc(params, 0)
	if got := pool.Calc(params, 0); !approxEq(got, -q16.FromInt(1), 0.02) {
		t.Errorf("t=360ms: torque = %v, want ≈-1 (clamped)", got)
	}
}

// カスタム波形: オフセット指定の書き込みが正しい位置に入る
func TestCustomForceDataOffset(t *testing.T) {
	pool := NewEffectPool(2)
	id := pool.Allocate()
	eff := pool.Get(id)
	eff.SetEffectParam(EffectParam{EffectType: EffCustom, Gain: q16.FromInt(1)})
	eff.SetCustomParam(CustomParam{
		SampleCount:  13,
		SamplePeriod: q16.Div(q16.FromInt(1), q16.FromInt(10)), // 100ms
	})
	eff.WriteCustomData(12, []byte{127})
	eff.Start()

	step := q16.Div(q16.FromInt(3), q16.FromInt(50)) // 60ms
	params := &Params{Delta: step}
	if got := pool.Calc(params, 0); got != q16.Zero {
		t.Errorf("sample0: torque = %v, want 0 (no data)", got)
	}
	var got q16.Fixed
	for i := 0; i < 19; i++ {
		got = pool.Calc(params, 0)
	}
	// t=1200ms → サンプル12 (+1.0)
	if !approxEq(got, q16.FromInt(1), 0.02) {
		t.Errorf("sample12: torque = %v, want ≈1", got)
	}
}

// カスタム波形: ストリーミングサンプルが軸ごとに反映される
func TestCustomForceStreaming(t *testing.T) {
	pool := NewEffectPool(2)
	id := pool.Allocate()
	eff := pool.Get(id)
	eff.SetEffectParam(EffectParam{EffectType: EffCustom, Gain: q16.FromInt(1)})
	eff.Start()
	params := &Params{Delta: delta}

	// データがなければ 0
	if got := pool.Calc(params, 0); got != q16.Zero {
		t.Errorf("no data: torque = %v, want 0", got)
	}
	eff.SetStreamSample(127, -127)
	if got := pool.Calc(params, 0); !approxEq(got, q16.FromInt(1), 0.02) {
		t.Errorf("stream X: torque = %v, want ≈1", got)
	}
	if got := pool.Calc(params, 1); !approxEq(got, -q16.FromInt(1), 0.02) {
		t.Errorf("stream Y: torque = %v, want ≈-1", got)
	}
}

// カスタム波形: ループ再生では末尾のあと先頭へ巻き戻る
func TestCustomForceLoop(t *testing.T) {
	pool := NewEffectPool(2)
	id := pool.Allocate()
	eff := pool.Get(id)
	eff.SetEffectParam(EffectParam{EffectType: EffCustom, Gain: q16.FromInt(1)})
	eff.SetCustomParam(CustomParam{
		SampleCount:  3,
		SamplePeriod: q16.Div(q16.FromInt(1), q16.FromInt(10)), // 100ms
		Loop:         true,
	})
	eff.WriteCustomData(0, []byte{127, 0, 129}) // +127, 0, -127
	eff.Start()

	step := q16.Div(q16.FromInt(3), q16.FromInt(50)) // 60ms
	params := &Params{Delta: step}
	pool.Calc(params, 0) // t=60ms → サンプル0
	pool.Calc(params, 0) // t=120ms → サンプル1
	pool.Calc(params, 0) // t=180ms → サンプル1
	if got := pool.Calc(params, 0); !approxEq(got, -q16.FromInt(1), 0.02) {
		t.Fatalf("t=240ms: torque = %v, want ≈-1 (sample2)", got)
	}
	pool.Calc(params, 0) // t=300ms → 末尾を越える
	// t=360ms → インデックス3 はループで 0 に巻き戻り、サンプル0 (+1.0)
	if got := pool.Calc(params, 0); !approxEq(got, q16.FromInt(1), 0.02) {
		t.Errorf("t=360ms: torque = %v, want ≈1 (looped to sample0)", got)
	}
}
