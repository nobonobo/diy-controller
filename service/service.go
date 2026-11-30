package service

//go:generate irpc $GOFILE

type Vibration struct {
	Gain       int32
	EffectType uint8
	Duration   int32
	Frequency  int32
}

type Envelope struct {
	AttackLevel int32
	FadeLevel   int32
	AttackTime  int32
	FadeTime    int32
}

type GamePad struct {
	XAxis   int16
	YAxis   int16
	ZAxis   int16
	RxAxis  int16
	RyAxis  int16
	RzAxis  int16
	Buttons uint16
	Hat     uint8
}

type Service interface {
	Gains() map[string]int32
	SetGains(s map[string]int32)
	Settings() map[string]int32
	SetSettings(s map[string]int32)
	Store() error
	Load() error
	Reset() error
	// additional effects
	SetVibration(index int, params *Vibration) error
	SetEnvelope(index int, params *Envelope) error
	StartVibration(index int) error
	StopVibration(index int) error
	StopAll() error
	ShowVibration(index int) (string, error)
	// SetCustomWaveform はカスタム波形を振動スロットへ設定します。
	// samplePeriod はサンプル周期 [sec] の q16 値、samples は -127..127 のサンプル列（バイト列）、
	// loop は 0=ワンショット / 1=ループ再生です。
	SetCustomWaveform(index int, samplePeriod int32, samples []byte, loop int32) error
	// gamepad
	Send(params *GamePad) error
}
