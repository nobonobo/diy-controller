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
func TestTriggerButtonGatesOutput(t *testing.T) {
	pool := NewEffectPool(2)
	id := pool.Allocate()
	eff := pool.Get(id)
	eff.SetEffectParam(EffectParam{
		EffectType:    EffConstant,
		Gain:          q16.FromInt(1),
		TriggerButton: 1,
	})
	eff.SetPeriodicParam(PeriodicParam{Magnitude: half})
	eff.Start()

	if got := pool.Calc(&Params{Delta: delta, Buttons: 0}, 0); got != q16.Zero {
		t.Errorf("no button: torque = %v, want 0", got)
	}
	if got := pool.Calc(&Params{Delta: delta, Buttons: 0b10}, 0); got != q16.Zero {
		t.Errorf("wrong button: torque = %v, want 0", got)
	}
	if got := pool.Calc(&Params{Delta: delta, Buttons: 0b01}, 0); got != -half {
		t.Errorf("trigger pressed: torque = %v, want %v", got, -half)
	}
}
