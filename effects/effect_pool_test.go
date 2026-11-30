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
