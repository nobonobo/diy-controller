package effects

import (
	"github.com/nobonobo/q16"

	"github.com/nobonobo/diy-controller/settings"
	"github.com/nobonobo/diy-controller/utils"
)

type Params struct {
	Delta    q16.Fixed // Delta Time [sec]
	Angle    q16.Fixed // Angle [rad]
	Velocity q16.Fixed // Velocity [rad/sec]
	Accel    q16.Fixed // Acceleration [rad/sec^2]
	Buttons  uint16    // デバイスのボタン状態（bit i = ボタン i+1、TriggerButton 判定用）
}

type EffectParam struct {
	EffectType            EffectType // エフェクトタイプ（定数参照）
	Duration              q16.Fixed  // エフェクトの継続時間（秒数、0は無限）
	TriggerRepeatInterval q16.Fixed  // トリガー再発生インターバル（秒数、0は無限）
	SamplePeriod          q16.Fixed  // サンプリング期間（秒数、0は無限）
	Gain                  q16.Fixed  // ゲイン値（0-1.0、物理的には0-10000にマッピング可能） // 単位: ratio (Torque = Gain * MaxTorque [Nm])
	TriggerButton         uint8      // トリガーボタンID（0-8、0は常時有効）
	EnableAxis            uint8      // 軸有効化ビットマスク: Bit0=X, Bit1=Y, Bit2=DirectionEnable
	DirectionX            uint8      // X方向角度（0=0度 .. 255=360度）
	DirectionY            uint8      // Y方向角度（0=0度 .. 255=360度）
	StartDelay            q16.Fixed  // 開始遅延時間（0-1.0s） // 単位: sec
}

type PeriodicParam struct {
	Magnitude q16.Fixed // 力覚の振幅（0-1.0） // 単位: fraction of MaxTorque [Nm]
	Offset    q16.Fixed // オフセット（中心位置） // 単位: fraction of MaxTorque [Nm]
	Phase     q16.Fixed // 位相（0-2π rad） // 単位: rad
	Period    q16.Fixed // 周期（秒） // 単位: sec
}

type Envelope struct {
	AttackLevel q16.Fixed // Attackレベル（0-1.0力覚の開始強度） // 単位: fraction of MaxTorque [Nm]
	FadeLevel   q16.Fixed // Fadeレベル（-1.0-1.0力覚の終了強度、符号あり） // 単位: fraction of MaxTorque [Nm]
	AttackTime  q16.Fixed // Attack時間（秒） // 単位: sec
	FadeTime    q16.Fixed // Fade時間（秒） // 単位: sec
}

type RampParam struct {
	StartMagnitude q16.Fixed // 0.0-1.0力覚の開始強度
	EndMagnitude   q16.Fixed // 0.0-1.0力覚の終了強度
}

// MaxCustomSamples はカスタム力エフェクトが保持できるサンプル数の上限です。
// HIDレポートの SampleCount（uint8）の最大値に合わせています。
const MaxCustomSamples = 255

// CustomParam はカスタム力エフェクト（ダウンロード波形）のパラメータです。
type CustomParam struct {
	SampleCount  int       // サンプル数
	SamplePeriod q16.Fixed // サンプル周期 [sec]
	Loop         bool      // true の場合は波形を繰り返し再生する
}

type Condition struct {
	CpOffset            q16.Fixed // Cpオフセット（-1.0-1.0）
	PositiveCoefficient q16.Fixed // 正方向係数（0-1.0） // 単位: ratio (Torque = coeff * MaxTorque [Nm])
	NegativeCoefficient q16.Fixed // 負方向係数（0-1.0） // 単位: ratio (Torque = coeff * MaxTorque [Nm])
	PositiveSaturation  q16.Fixed // 正方向飽和（0-1.0） // 単位: ratio (max Torque = sat * MaxTorque [Nm])
	NegativeSaturation  q16.Fixed // 負方向飽和（-1.0-0.0） // 単位: ratio (min Torque = sat * MaxTorque [Nm])
	DeadBand            q16.Fixed // デッドバンド（0-2πラジアン） // 単位: rad
}

type Effect struct {
	param         EffectParam
	periodicParam PeriodicParam
	rampParam     RampParam
	envelope      Envelope
	conditions    [MaxAxisCount]Condition

	// カスタム力エフェクト用（静的バッファ: 割り込み文脈でも確保なしで書ける）
	customParam CustomParam
	customData  [MaxCustomSamples]int8
	customLen   int  // 書き込み済みサンプルの有効数
	streamX     int8 // Download Force Sample の最新値（X軸）
	streamY     int8 // Download Force Sample の最新値（Y軸）
	streaming   bool // ストリーミングサンプルを受信済みか

	state         EffectState
	elapsedTime   q16.Fixed
	totalDuration q16.Fixed
	gains         *settings.Gains
}

func (e *Effect) TotalDuration() q16.Fixed {
	if e.totalDuration == q16.Zero {
		return e.param.Duration
	}
	return e.totalDuration
}

func (e *Effect) SetTotalDuration(totalDuration q16.Fixed) {
	e.totalDuration = totalDuration
}

func (e *Effect) Start() {
	utils.PrintString("state: ")
	utils.PrintInt(int64(e.state))
	utils.Println()
	if e.state == EffFree {
		e.state = EffAllocated
	}
	if e.state == EffAllocated {
		e.elapsedTime = q16.Zero
		e.streaming = false // 再生開始時はダウンロード波形から（ストリームは再送で有効化）
		e.state = EffPlaying
	}
}

func (e *Effect) Stop() {
	if e.state == EffPlaying {
		e.state = EffStopping
	}
}

func (e *Effect) Free() {
	e.state = EffFree
}

func (e *Effect) Clear() {
	e.elapsedTime = q16.Zero
	e.totalDuration = q16.Zero // 無効
	e.param.EffectType = EffNone
	e.param.Gain = q16.FromInt(1)               // 1.0
	e.param.Duration = q16.Zero                 // 無効
	e.param.EnableAxis = 1                      // b0:X, b1:Y
	e.param.DirectionX = 0                      // 0..255:0..360deg
	e.param.DirectionY = 0                      // 0..255:0..360deg
	e.param.StartDelay = q16.Zero               // 0 ms
	e.param.TriggerButton = 0                   // 常に有効
	e.param.SamplePeriod = q16.Zero             // 0 ms
	e.param.TriggerRepeatInterval = q16.Zero    // 0 ms
	e.periodicParam.Magnitude = q16.FromInt(1)  // 1.0
	e.periodicParam.Offset = q16.Zero           // 0.0
	e.periodicParam.Phase = q16.Zero            // 0.0
	e.periodicParam.Period = q16.Zero           // 0.0
	e.rampParam.StartMagnitude = q16.FromInt(1) // 1.0
	e.rampParam.EndMagnitude = q16.FromInt(1)   // 1.0
	e.envelope.AttackLevel = q16.FromInt(1)     // 1.0
	e.envelope.FadeLevel = q16.FromInt(1)       // 1.0
	e.envelope.AttackTime = q16.Zero            // 0 ms
	e.envelope.FadeTime = q16.Zero              // 0 ms
	e.customParam = CustomParam{}
	e.customData = [MaxCustomSamples]int8{}
	e.customLen = 0
	e.streamX = 0
	e.streamY = 0
	e.streaming = false
	for i := range e.conditions {
		e.conditions[i] = Condition{
			CpOffset:            q16.Zero,
			PositiveCoefficient: q16.Zero,
			NegativeCoefficient: q16.Zero,
			PositiveSaturation:  q16.Zero,
			NegativeSaturation:  q16.Zero,
			DeadBand:            q16.Zero,
		}
	}
}

func (e *Effect) IsPlaying() bool {
	return e.state == EffPlaying || e.state == EffStopping
}

func (e *Effect) State() EffectState {
	return e.state
}

func (e *Effect) Duration() q16.Fixed {
	return e.totalDuration
}

func (e *Effect) SetDuration(totalDuration q16.Fixed) {
	e.totalDuration = totalDuration
}

func (e *Effect) SetEffectParam(param EffectParam) {
	e.param = param
	e.totalDuration = param.Duration
}

func (e *Effect) EffectParam() EffectParam {
	return e.param
}

func (e *Effect) ElapsedTime() q16.Fixed {
	return e.elapsedTime
}

func (e *Effect) AddElapsedTime(delta q16.Fixed) {
	e.elapsedTime += delta
}

func (e *Effect) SetPeriodicParam(param PeriodicParam) {
	e.periodicParam = param
}

func (e *Effect) PeriodicParam() PeriodicParam {
	return e.periodicParam
}

func (e *Effect) SetRampParam(param RampParam) {
	e.rampParam = param
}

func (e *Effect) RampParam() RampParam {
	return e.rampParam
}

func (e *Effect) SetCustomParam(param CustomParam) {
	e.customParam = param
}

func (e *Effect) CustomParam() CustomParam {
	return e.customParam
}

// WriteCustomData はカスタム力波形データをオフセット位置へ書き込みます。
// 範囲外の部分は切り捨てられます。割り込み文脈から呼ばれるため、
// 静的バッファへの書き込みのみでヒープ確保はしません。
func (e *Effect) WriteCustomData(offset int, data []byte) {
	for i, v := range data {
		idx := offset + i
		if idx < 0 || idx >= MaxCustomSamples {
			continue
		}
		e.customData[idx] = int8(v)
		if idx+1 > e.customLen {
			e.customLen = idx + 1
		}
	}
}

// SetStreamSample は Download Force Sample の最新値を保持します。
// ストリーミング中はダウンロード波形よりこちらが優先されます。
func (e *Effect) SetStreamSample(x, y int8) {
	e.streamX = x
	e.streamY = y
	e.streaming = true
}

func (e *Effect) SetEnvelope(envelope Envelope) {
	e.envelope = envelope
}

func (e *Effect) Envelope() Envelope {
	return e.envelope
}

func (e *Effect) SetCondition(axis uint8, condition Condition) {
	if int(axis) >= len(e.conditions) {
		return
	}
	e.conditions[axis] = condition
}

func (e *Effect) Condition(axis uint8) Condition {
	if int(axis) >= len(e.conditions) {
		return Condition{}
	}
	return e.conditions[axis]
}

func (e *Effect) ApplyEnvelope(torque q16.Fixed) q16.Fixed {
	t := e.elapsedTime
	// Fadeを最優先
	if e.totalDuration > 0 && e.envelope.FadeTime > 0 {
		fadeStart := e.totalDuration
		// FadeTime >= totalDuration の場合は、開始時からFade
		if e.envelope.FadeTime >= e.totalDuration {
			fadeStart = 0
		} else {
			fadeStart = e.totalDuration - e.envelope.FadeTime
		}
		if t >= fadeStart {
			progress := q16.Div(
				t-fadeStart,
				e.envelope.FadeTime,
			)
			// AttackLevel → FadeLevel
			level :=
				e.envelope.AttackLevel +
					q16.Mul(
						e.envelope.FadeLevel-e.envelope.AttackLevel,
						progress,
					)
			return q16.Mul(torque, level)
		}
	}
	// Attack: 0 → AttackLevel
	// AttackTime == 0 の場合は即座にAttackLevel
	if e.envelope.AttackTime > 0 && t < e.envelope.AttackTime {
		progress := q16.Div(t, e.envelope.AttackTime)
		level := q16.Mul(e.envelope.AttackLevel, progress)
		return q16.Mul(torque, level)
	}
	// Sustain
	return q16.Mul(torque, e.envelope.AttackLevel)
}

// Tick はエフェクトの経過時間を進め、再生・停止の完了を判定します。
// プールの Calc から1ティックに1回だけ呼ばれる前提で、Calc 本体とは分離されています。
func (e *Effect) Tick(delta q16.Fixed) {
	if !e.IsPlaying() {
		return
	}
	e.elapsedTime += delta
	// 有限時間エフェクトは総時間に達したら自動停止する
	// （フェードは totalDuration の内側で完了する前提）
	if e.state == EffPlaying && e.totalDuration > 0 && e.elapsedTime >= e.totalDuration {
		e.state = EffAllocated
		return
	}
	if e.state == EffStopping && e.elapsedTime >= e.totalDuration+e.envelope.FadeTime {
		e.state = EffAllocated
	}
}

// phaseAngle は周期波形の現在の位相角 [0, 2π) を返します。
// 経過時間を周期で割った小数部から求め、PeriodicParam.Phase のオフセットを加えます。
// Period が 0 の場合は 0 を返します。
func (e *Effect) phaseAngle() q16.Fixed {
	p := e.periodicParam.Period
	if p == q16.Zero {
		return q16.Zero
	}
	cycles := q16.Div(e.elapsedTime, p)
	frac := cycles - q16.Trunc(cycles)
	angle := q16.Mul(q16.Period, frac) + e.periodicParam.Phase
	if angle >= q16.Period {
		angle -= q16.Period
	}
	return angle
}

// Calc は指定軸に対するトルクを計算します（経過時間は進めません）。
func (e *Effect) Calc(params *Params, axis int) (torque q16.Fixed) {
	if !e.IsPlaying() {
		return q16.Zero
	}
	// トリガーボタン指定時は、そのボタンが押されている間だけ力を出す
	if e.param.TriggerButton != 0 {
		if params.Buttons&(1<<(e.param.TriggerButton-1)) == 0 {
			return q16.Zero
		}
	}
	switch e.param.EffectType {
	case EffConstant:
		// なぜかConstantGainだけ符号反転を期待されている
		return q16.Mul(-e.gains.ConstantGain, q16.Mul(e.param.Gain, e.ApplyEnvelope(e.periodicParam.Magnitude)))
	case EffRamp:
		if e.param.Duration != q16.Zero {
			torque = e.rampParam.StartMagnitude + q16.Mul(q16.Div(e.rampParam.EndMagnitude-e.rampParam.StartMagnitude, e.param.Duration), e.elapsedTime)
		}
		return q16.Mul(e.gains.RampGain, q16.Mul(e.param.Gain, torque))
	case EffSquare: // Periodic
		if e.periodicParam.Period != q16.Zero {
			wave := q16.Sin(e.phaseAngle())
			torque = q16.Mul(e.periodicParam.Magnitude, q16.Sign(wave))
		}
		torque = q16.Mul(e.param.Gain, e.ApplyEnvelope(torque))
		torque += e.periodicParam.Offset
		return q16.Mul(e.gains.SquareGain, torque)
	case EffSine: // Periodic
		if e.periodicParam.Period != q16.Zero {
			wave := q16.Sin(e.phaseAngle())
			torque = q16.Mul(e.periodicParam.Magnitude, wave)
		}
		torque = q16.Mul(e.param.Gain, e.ApplyEnvelope(torque))
		torque += e.periodicParam.Offset
		return q16.Mul(e.gains.SineGain, torque)
	case EffTriangle: // Periodic
		torque = q16.Zero
		if e.periodicParam.Period != q16.Zero {
			angle := e.phaseAngle()
			halfPi := q16.Div(q16.Pi, q16.FromInt(2))
			var shape q16.Fixed
			switch {
			case angle < halfPi: // 0 → +1
				shape = q16.Div(angle, halfPi)
			case angle < q16.Pi: // +1 → 0
				shape = q16.FromInt(2) - q16.Div(angle, halfPi)
			case angle < q16.Pi+halfPi: // 0 → -1
				shape = -q16.Div(angle-q16.Pi, halfPi)
			default: // -1 → 0
				shape = q16.Div(angle-q16.Period, halfPi)
			}
			torque = q16.Mul(e.periodicParam.Magnitude, shape)
		}
		torque = q16.Mul(e.param.Gain, e.ApplyEnvelope(torque))
		torque += e.periodicParam.Offset
		return q16.Mul(e.gains.TriangleGain, torque)
	case EffSawtoothDown: // Periodic
		if e.periodicParam.Period != q16.Zero {
			torque = q16.Mul(e.periodicParam.Magnitude, q16.FromInt(1)-q16.Div(e.phaseAngle(), q16.Period))
		}
		torque = q16.Mul(e.param.Gain, e.ApplyEnvelope(torque))
		torque += e.periodicParam.Offset
		return q16.Mul(e.gains.SawtoothDownGain, torque)
	case EffSawtoothUp: // Periodic
		if e.periodicParam.Period != q16.Zero {
			torque = q16.Mul(e.periodicParam.Magnitude, q16.Div(e.phaseAngle(), q16.Period))
		}
		torque = q16.Mul(e.param.Gain, e.ApplyEnvelope(torque))
		torque += e.periodicParam.Offset
		return q16.Mul(e.gains.SawtoothUpGain, torque)
	case EffSpring:
		cond := e.conditions[axis]
		angle := params.Angle - cond.CpOffset
		if q16.Abs(angle) < cond.DeadBand {
			torque = q16.Zero
		} else if angle > q16.Zero {
			angle -= cond.DeadBand
			torque = q16.Mul(-cond.PositiveCoefficient, angle)
		} else {
			angle += cond.DeadBand
			torque = q16.Mul(-cond.NegativeCoefficient, angle)
		}
		if torque > cond.PositiveSaturation {
			torque = cond.PositiveSaturation
		} else if torque < -cond.NegativeSaturation {
			torque = -cond.NegativeSaturation
		}
		return q16.Mul(e.gains.SpringGain, torque)
	case EffDamper:
		cond := e.conditions[axis]
		vel := params.Velocity - cond.CpOffset
		if q16.Abs(vel) < cond.DeadBand {
			torque = q16.Zero
		} else if vel > q16.Zero {
			vel -= cond.DeadBand
			torque = q16.Mul(-cond.PositiveCoefficient, vel)
		} else {
			vel += cond.DeadBand
			torque = q16.Mul(-cond.NegativeCoefficient, vel)
		}
		if torque > cond.PositiveSaturation {
			torque = cond.PositiveSaturation
		} else if torque < -cond.NegativeSaturation {
			torque = -cond.NegativeSaturation
		}
		return q16.Mul(e.gains.DamperGain, torque)
	case EffInertia:
		cond := e.conditions[axis]
		acc := params.Accel - cond.CpOffset
		if q16.Abs(acc) < cond.DeadBand {
			torque = q16.Zero
		} else if acc > q16.Zero {
			acc -= cond.DeadBand
			torque = q16.Mul(-cond.PositiveCoefficient, acc)
		} else {
			acc += cond.DeadBand
			torque = q16.Mul(-cond.NegativeCoefficient, acc)
		}
		if torque > cond.PositiveSaturation {
			torque = cond.PositiveSaturation
		} else if torque < -cond.NegativeSaturation {
			torque = -cond.NegativeSaturation
		}
		return q16.Mul(e.gains.InertiaGain, torque)
	case EffFriction:
		cond := e.conditions[axis]
		vel := params.Velocity - cond.CpOffset
		if q16.Abs(vel) < cond.DeadBand {
			torque = q16.Zero
		} else if vel > q16.Zero {
			vel -= cond.DeadBand
			torque = q16.Mul(-cond.PositiveCoefficient, vel)
		} else {
			vel += cond.DeadBand
			torque = q16.Mul(-cond.NegativeCoefficient, vel)
		}
		if torque > cond.PositiveSaturation {
			torque = cond.PositiveSaturation
		} else if torque < -cond.NegativeSaturation {
			torque = -cond.NegativeSaturation
		}
		return q16.Mul(e.gains.FrictionGain, torque)
	case EffCustom:
		// ストリーミング（Download Force Sample）が有効なら最新サンプルを出す
		if e.streaming {
			s := e.streamX
			if axis == 1 {
				s = e.streamY
			}
			torque = q16.Div(q16.FromInt(int(s)), q16.FromInt(127))
			return q16.Mul(e.gains.CustomGain, q16.Mul(e.param.Gain, e.ApplyEnvelope(torque)))
		}
		// ダウンロード波形: 経過時間 / サンプル周期 でサンプルを引く
		count := e.customParam.SampleCount
		if count > e.customLen {
			count = e.customLen
		}
		if count == 0 || e.customParam.SamplePeriod == q16.Zero {
			return q16.Zero
		}
		idx := q16.Div(e.elapsedTime, e.customParam.SamplePeriod).Int()
		if e.customParam.Loop {
			idx %= count // ループ再生: 波形の先頭へ巻き戻る
		} else if idx >= count {
			idx = count - 1 // 最終サンプルで保持（終了は総時間の自動停止に任せる）
		}
		torque = q16.Div(q16.FromInt(int(e.customData[idx])), q16.FromInt(127))
		return q16.Mul(e.gains.CustomGain, q16.Mul(e.param.Gain, e.ApplyEnvelope(torque)))
	}
	return q16.Zero
}
