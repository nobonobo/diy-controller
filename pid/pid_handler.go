// Package pid はHID USB Force Feedbackプロトコルの実装を提供します。
// PIDHandler はホスト（PC）からのForce Feedbackコマンドを受信・処理し、
// エフェクトの管理、力覚計算、USB HIDレポートの送受信を制御します。
package pid

import (
	"errors"
	"machine"
	"machine/usb"
	"machine/usb/hid"

	"github.com/nobonobo/q16"

	"github.com/nobonobo/diy-controller/effects"
	"github.com/nobonobo/diy-controller/utils"
)

// ============================================================================
// PIDHandler 構造体
// ============================================================================

// PIDHandler はForce Feedbackデバイスの主要制御構造体です。
// ホストからのHIDコマンドを受信し、エフェクトの状態管理、
// 力覚フィードバックの計算、USB HIDレポートの送受信を処理します。
type PIDHandler struct {
	// effectPool はエフェクト状態を管理するプールです。
	effectPool *effects.EffectPool

	// pidBlockLoad はHIDレポート0x06（PID Block Load Feature Report）のデータです。
	// ホストがエフェクトブロックの読み込みステータスをクエリする際に使用します。
	pidBlockLoad PIDBlockLoadFeatureData

	// pidPool はHIDレポート0x07（PID Pool Feature Report）のデータです。
	// デバイスのPIDメモリプールの情報をホストに返します。
	pidPool PIDPoolFeatureData

	// ramPoolSize は実プールのブロック数から決まるRAMプール総サイズです。
	ramPoolSize uint16

	// enabled はアクチュエータが有効かどうかの状態を示すフラグです。
	// trueの場合、力覚フィードバックが出力されます。
	enabled bool

	// paused はエフェクトが一時停止中かどうかを示すフラグです。
	// trueの場合、CalcForces()はゼロ力を返します。
	paused bool

	cnt int // for debug
}

// NewPIDHandler はPIDHandlerの新しいインスタンスを生成して返します。
// 全てのエフェクト状態をMEFFECTSTATE_FREEに初期化し、
// PIDプール情報とデフォルトゲイン値を設定します。
//
// Parameters:
//   - effectPool: エフェクト状態を管理するプール
//
// Returns:
//   - 初期化されたPIDHandlerポインタ
func NewPIDHandler(effectPool *effects.EffectPool) *PIDHandler {
	// 申告するプール情報は実プールのブロック数に合わせる
	ramPoolSize := SIZE_EFFECT * uint16(effectPool.Len())
	handler := &PIDHandler{
		effectPool:  effectPool,
		ramPoolSize: ramPoolSize,
		pidBlockLoad: PIDBlockLoadFeatureData{
			RamPoolAvailable: ramPoolSize,
			b:                make([]byte, 5),
		},
		pidPool: PIDPoolFeatureData{
			ReportID:               7,
			RamPoolSize:            ramPoolSize,
			MaxSimultaneousEffects: uint8(effectPool.Len()),
			MemoryManagement:       3,
			b:                      make([]byte, 5),
		},
	}
	return handler
}

// ============================================================================
// HIDレポート処理 — ホストからのコマンド受信
// ============================================================================

// RxHandler はホストからの出力レポート（HID Output Report）を受信した際に呼び出されます。
// レポートIDに基づいて対応するハンドラメソッドをディスパッチします。
// これはInterruptOut（USBインターフェースのOUTエンドポイント）からのデータを処理します。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) RxHandler(b []byte) {
	if len(b) == 0 {
		return
	}
	reportId := b[0]
	/*
		utils.PrintString("Rx:")
		utils.PrintBytes(b)
		utils.Println()
	*/
	switch reportId {
	case ReportSetEffect: // 0x01 — エフェクトパラメータ設定
		m.SetEffect(b)
	case ReportSetEnvelope: // 0x02 — エンベロープ（Attack/Fade）パラメータ設定
		m.SetEnvelope(b)
	case ReportSetCondition: // 0x03 — ばね/摩擦/慣性条件パラメータ設定
		m.SetCondition(b)
	case ReportSetPeriodic: // 0x04 — 周期性エフェクトパラメータ設定
		m.SetPeriodic(b)
	case ReportSetConstantForce: // 0x05 — 定常力パラメータ設定
		m.SetConstantForce(b)
	case ReportSetRampForce: // 0x06 — ランプ力パラメータ設定
		m.SetRampForce(b)
	case ReportSetCustomForceData: // 0x07 — カスタム力波形データ設定
		m.SetCustomForceData(b)
	case ReportSetDownloadForceSample: // 0x08 — ダウンロード力サンプル設定
		m.SetDownloadForceSample(b)
	case ReportEffectOperation: // 0x0a — エフェクト操作（開始/停止）
		m.EffectOperation(b)
	case ReportBlockFree: // 0x0b — エフェクトブロック解放
		m.BlockFree(b)
	case ReportDeviceControl: // 0x0c — デバイス制御コマンド
		m.DeviceControl(b)
	case ReportDeviceGain: // 0x0d — デバイスゲイン設定
		m.DeviceGain(b)
	case ReportSetCustomForce: // 0x0e — カスタム力エフェクトパラメータ設定
		m.SetCustomForce(b)
	}
}

// ============================================================================
// USB HID制御要求ハンドラ
// ============================================================================

var ErrorOutOfMemory = errors.New("out of memory")

// CreateNewEffect は新しいエフェクトブロックの作成を処理します。
// ホストからのCreate New Effect Feature Report（レポートID 0x11）に対応し、
// 空いているエフェクトブロックを割り当てて状態をMEFFECTSTATE_ALLOCATEDに設定します。
//
// Parameters:
//   - data: ホストから受信したCreateNewEffectFeatureData
//
// Returns:
//   - エラーが発生した場合（既に満杯など）
func (m *PIDHandler) CreateNewEffect(data CreateNewEffectFeatureData) error {
	m.pidBlockLoad.ReportID = 6
	// 会計を先に確認し、失敗時に確保済みブロックをリークさせない
	if m.pidBlockLoad.RamPoolAvailable < SIZE_EFFECT {
		m.pidBlockLoad.LoadStatus = 2 // 1=Success, 2=Full, 3=Error
		return ErrorOutOfMemory
	}
	m.pidBlockLoad.EffectBlockIndex = m.effectPool.Allocate()
	if m.pidBlockLoad.EffectBlockIndex == 0 {
		m.pidBlockLoad.LoadStatus = 2 // 1=Success, 2=Full, 3=Error
		return ErrorOutOfMemory
	}
	m.pidBlockLoad.RamPoolAvailable -= SIZE_EFFECT
	m.pidBlockLoad.LoadStatus = 1 // 1=Success, 2=Full, 3=Error
	return nil
}

// GetReport はHID INPUTレポートおよびFEATUREレポートのリクエストに応答してデータを返します。
// USB制御エンドポイントからのGET_REPORT要求を処理します。
//
// Parameters:
//   - setup: USBセットアップパケット（リクエスト情報を含む）
//
// Returns:
//   - true: 処理が成功した場合、false: 未対応のレポートIDなど
func (m *PIDHandler) GetReport(setup usb.Setup) bool {
	reportId := setup.WValueL
	switch setup.WValueH {
	case hid.REPORT_TYPE_INPUT:
	case hid.REPORT_TYPE_OUTPUT:
	case hid.REPORT_TYPE_FEATURE:
		switch reportId {
		case 6: // PID Block Load Feature Report
			b, _ := m.pidBlockLoad.MarshalBinary()
			machine.SendUSBInPacket(0, b)
			return true
		case 7: // PID Pool Feature Report
			b, _ := m.pidPool.MarshalBinary()
			machine.SendUSBInPacket(0, b)
			return true
		}
	}
	return false
}

// GetIdle はHID SET_IDLE/GET_IDLE リクエストを処理します。
// IDLE状態のインターバル値を取得しますが、現在は単純にZLP（ゼロ長さパケット）を返すだけです。
//
// Parameters:
//   - setup: USBセットアップパケット
//
// Returns:
//   - true: 常にtrue
func (m *PIDHandler) GetIdle(setup usb.Setup) bool {
	machine.SendZlp()
	return true
}

// GetProtocol はHID GET_PROTOCOL リクエストを処理します。
// プロトコルモード（BOOT MODEまたはREPORT PROTOCOL）を取得しますが、
// 現在は単純にZLPを返すだけです。
//
// Parameters:
//   - setup: USBセットアップパケット
//
// Returns:
//   - true: 常にtrue
func (m *PIDHandler) GetProtocol(setup usb.Setup) bool {
	machine.SendZlp()
	return true
}

// SetReport はHID SET_REPORT リクエストを処理します。
// ホストからのエフェクトブロック作成リクエスト（レポートID 0x05）を解析し、
// CreateNewEffectを呼び出します。
//
// Parameters:
//   - setup: USBセットアップパケット
//
// Returns:
//   - true: 処理が成功した場合
func (m *PIDHandler) SetReport(setup usb.Setup) bool {
	//println("set report:", setup.WValueL, setup.WValueH, setup.WIndex, setup.WLength)
	reportId := setup.WValueL
	switch setup.WValueH {
	case hid.REPORT_TYPE_INPUT:
		machine.SendZlp()
		return true
	case hid.REPORT_TYPE_OUTPUT:
		machine.SendZlp()
		return true
	case hid.REPORT_TYPE_FEATURE:
		if setup.WLength == 0 {
			machine.ReceiveUSBControlPacket()
			machine.SendZlp()
			return true
		}
		if reportId == 5 {
			b, err := machine.ReceiveUSBControlPacket()
			if err != nil {
				//println("ReceiveUSBControlPacket Failed:", err.Error())
				return false
			}
			v := CreateNewEffectFeatureData{}
			v.UnmarshalBinary(b[:4])
			if err := m.CreateNewEffect(v); err != nil {
				//println("CreateNewEffect Failed:", err.Error())
				return false
			}
			machine.SendZlp()
			return true
		}
	}
	return false
}

// SetIdle はHID SET_IDLE リクエストを処理します。
// IDLE状態のインターバル値を設定しますが、現在は単純にZLPを返すだけです。
//
// Parameters:
//   - setup: USBセットアップパケット
//
// Returns:
//   - true: 常にtrue
func (m *PIDHandler) SetIdle(setup usb.Setup) bool {
	machine.SendZlp()
	return true
}

// SetProtocol はHID SET_PROTOCOL リクエストを処理します。
// プロトコルモードを設定しますが、現在は単純にZLPを返すだけです。
//
// Parameters:
//   - setup: USBセットアップパケット
//
// Returns:
//   - true: 常にtrue
func (m *PIDHandler) SetProtocol(setup usb.Setup) bool {
	machine.SendZlp()
	return true
}

// SetupHandler はUSB制御エンドポイントでのSETUPパケットを処理します。
// リクエストタイプ（DEVICE_TO_HOST/HOST_TO_DEVICE）とBRequestに基づいて、
// 対応するハンドラメソッド（GetReport, SetReport, GetIdle, SetIdle, etc.）にディスパッチします。
//
// Parameters:
//   - setup: USBセットアップパケット
//
// Returns:
//   - true: 処理が成功した場合、false: 未対応のリクエスト
func (m *PIDHandler) SetupHandler(setup usb.Setup) bool {
	utils.PrintString("Setup:")
	utils.PrintString(" tp:")
	utils.PrintUint(uint64(setup.BmRequestType))
	utils.PrintString(" rq:")
	utils.PrintInt(int64(setup.BRequest))
	utils.PrintString(" id:")
	utils.PrintInt(int64(setup.WIndex))
	utils.PrintString(" wv:")
	utils.PrintUint(uint64(setup.WValueH<<8 | setup.WValueL))
	utils.PrintString(" ln:")
	utils.PrintInt(int64(setup.WLength))
	switch setup.BmRequestType {
	case usb.REQUEST_DEVICETOHOST_CLASS_INTERFACE: //usb.GET_REPORT: // デバイスからホストへ（クラス指定、インターフェース）
		switch setup.BRequest {
		case usb.GET_REPORT:
			utils.Println()
			return m.GetReport(setup)
		case usb.GET_IDLE:
			utils.Println()
			return m.GetIdle(setup)
		case usb.GET_PROTOCOL:
			utils.Println()
			return m.GetProtocol(setup)
		}
	case usb.REQUEST_HOSTTODEVICE_CLASS_INTERFACE: // usb.SET_REPORT: // ホストからデバイスへ（クラス指定、インターフェース）
		switch setup.BRequest {
		case usb.SET_REPORT:
			utils.Println()
			return m.SetReport(setup)
		case usb.SET_IDLE:
			utils.Println()
			return m.SetIdle(setup)
		case usb.SET_PROTOCOL:
			utils.Println()
			return m.SetProtocol(setup)
		}
	}
	utils.PrintString(", unknown setup")
	utils.Println()
	return false
}

// ============================================================================
// エフェクト管理 — 割り当て・開始・停止・解放
// ============================================================================

// StopAllEffects はすべてのエフェクトを停止します。
// 各エフェクトのStopEffect()を呼び出します。
func (m *PIDHandler) StopAllEffects() {
	m.effectPool.StopAll()
}

// StartEffect は指定されたインデックスのエフェクトを開始します。
// エフェクトの状態にMEFFECTSTATE_PLAYINGをセットし、
// 経過時間をリセットして開始時刻を更新します。
//
// Parameters:
//   - id: 開始するエフェクトのブロックインデックス
func (m *PIDHandler) StartEffect(id uint8) {
	m.effectPool.Start(id)
}

// StopEffect は指定されたインデックスのエフェクトを停止します。
// エフェクトの状態からMEFFECTSTATE_PLAYINGフラグをクリアし、
// RAMプールの利用可能量を元に戻します。
//
// Parameters:
//   - id: 停止するエフェクトのブロックインデックス
func (m *PIDHandler) StopEffect(id uint8) {
	m.effectPool.Stop(id)
}

// FreeAllEffects はすべてのエフェクトを解放します。
// 全エフェクト状態をMEFFECTSTATE_FREEにリセットし、
// RAMプールの利用可能量を総サイズに戻し、nextEIDを1にリセットします。
func (m *PIDHandler) FreeAllEffects() {
	m.effectPool.FreeAll()
	m.pidBlockLoad.RamPoolAvailable = m.ramPoolSize
}

// FreeEffect は指定されたインデックスのエフェクトを解放します。
// エフェクト状態をMEFFECTSTATE_FREEに設定し、
// nextEIDを必要に応じて更新して再利用可能にします。
//
// Parameters:
//   - id: 解放するエフェクトのブロックインデックス
func (m *PIDHandler) FreeEffect(id uint8) {
	effect := m.effectPool.Get(id)
	if effect == nil || effect.State() == effects.EffFree {
		return
	}
	m.effectPool.Free(id)
	if m.pidBlockLoad.RamPoolAvailable+SIZE_EFFECT <= m.ramPoolSize {
		m.pidBlockLoad.RamPoolAvailable += SIZE_EFFECT
	}
}

// ============================================================================
// エフェクトパラメータ設定 — 各HIDレポート対応
// ============================================================================

// SetEffect はHIDレポート0x01（Set Effect Output）を処理します。
// エフェクトの基本パラメータ（持続時間、方向、ゲイン、タイプ、軸有効化など）を設定します。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) SetEffect(b []byte) {
	var v SetEffectOutputData
	_ = v.UnmarshalBinary(b)
	effect := m.effectPool.Get(v.EffectBlockIndex)
	if effect == nil {
		return
	}
	effect.SetEffectParam(effects.EffectParam{
		EffectType:            effects.EffectType(v.EffectType),
		Duration:              q16.Fixed(int64(v.Duration) * int64(q16.Scale) / 1000),
		TriggerRepeatInterval: q16.Fixed(int64(v.TriggerRepeatInterval) * int64(q16.Scale) / 1000),
		SamplePeriod:          q16.Fixed(int64(v.SamplePeriod) * int64(q16.Scale) / 1000),
		Gain:                  q16.Fixed(int32(v.Gain) * q16.Scale / 255),
		TriggerButton:         v.TriggerButton,
		EnableAxis:            v.EnableAxis,
		DirectionX:            v.DirectionX,
		DirectionY:            v.DirectionY,
		StartDelay:            q16.Fixed(int64(v.StartDelay) * int64(q16.Scale) / 1000),
	})
	utils.PrintString("SetEffect: ")
	utils.PrintUint(uint64(v.EffectBlockIndex))
	utils.PrintString(", ")
	utils.PrintUint(uint64(v.EffectType))
	utils.PrintString(", ")
	utils.PrintUint(uint64(v.Gain))
	utils.Println()
}

// SetEnvelope はHIDレポート0x02（Set Envelope Output）を処理します。
// エフェクトのエンベロープパラメータ（Attackレベル/時間、Fadeレベル/時間）を設定します。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) SetEnvelope(b []byte) {
	var v SetEnvelopeOutputData
	_ = v.UnmarshalBinary(b)
	effect := m.effectPool.Get(v.EffectBlockIndex)
	if effect == nil {
		return
	}
	effect.SetEnvelope(effects.Envelope{
		AttackLevel: q16.Fixed(int64(v.AttackLevel) * int64(q16.Scale) / 255),
		FadeLevel:   q16.Fixed(int64(v.FadeLevel) * int64(q16.Scale) / 255),
		AttackTime:  q16.Fixed(int64(v.AttackTime) * int64(q16.Scale) / 1000),
		FadeTime:    q16.Fixed(int64(v.FadeTime) * int64(q16.Scale) / 1000),
	})
}

// SetCondition はHIDレポート0x03（Set Condition Output）を処理します。
// ばね・摩擦・慣性エフェクトの条件パラメータ（オフセット、係数、飽和値、デッドバンド）を設定します。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) SetCondition(b []byte) {
	var v SetConditionOutputData
	_ = v.UnmarshalBinary(b)
	// ParameterBlockOffset は下位4ビット（上位は Type Specific Block Offset が同居する）
	axis := v.ParameterBlockOffset & 0x0F
	effect := m.effectPool.Get(v.EffectBlockIndex)
	if effect == nil {
		return
	}
	//println("SetCondition:", v.CpOffset, v.PositiveCoefficient, v.NegativeCoefficient, v.PositiveSaturation, v.NegativeSaturation, v.DeadBand)
	effect.SetCondition(axis, effects.Condition{
		CpOffset:            q16.Fixed(int32(v.CpOffset) * q16.Scale / 10000),
		PositiveCoefficient: q16.Fixed(int32(v.PositiveCoefficient) * q16.Scale / 10000),
		NegativeCoefficient: q16.Fixed(int32(v.NegativeCoefficient) * q16.Scale / 10000),
		PositiveSaturation:  q16.Fixed(int32(v.PositiveSaturation) * q16.Scale / 10000),
		NegativeSaturation:  q16.Fixed(int32(v.NegativeSaturation) * q16.Scale / 10000),
		DeadBand:            q16.Fixed(int32(v.DeadBand) * q16.Scale / 10000),
	})
}

// SetPeriodic はHIDレポート0x04（Set Periodic Force Output）を処理します。
// 周期性エフェクトのパラメータ（振幅、オフセット、位相、周期）を設定します。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) SetPeriodic(b []byte) {
	var v SetPeriodicOutputData
	_ = v.UnmarshalBinary(b)
	effect := m.effectPool.Get(v.EffectBlockIndex)
	if effect == nil {
		return
	}
	effect.SetPeriodicParam(effects.PeriodicParam{
		Magnitude: q16.Fixed(int32(v.Magnitude) * q16.Scale / 32767),
		Offset:    q16.Fixed(int32(v.Offset) * q16.Scale / 10000),
		// Phase は 0.01度単位で 0..35999（一周 = 36000）
		Phase:  q16.Mul(q16.Fixed(int64(v.Phase)*int64(q16.Scale)/36000), q16.Period),
		Period: q16.Fixed(int64(v.Period) * int64(q16.Scale) / 1000),
	})
}

// SetConstantForce はHIDレポート0x05（Set Constant Force Output）を処理します。
// 定常力エフェクトのパラメータ（力覚値）を設定します。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) SetConstantForce(b []byte) {
	var v SetConstantForceOutputData
	_ = v.UnmarshalBinary(b)
	effect := m.effectPool.Get(v.EffectBlockIndex)
	if effect == nil {
		return
	}
	p := effect.PeriodicParam()
	p.Magnitude = q16.Fixed(int32(v.Magnitude) * q16.Scale / 32767)
	effect.SetPeriodicParam(p)
}

// SetRampForce はHIDレポート0x06（Set Ramp Force Output）を処理します。
// ランプ力エフェクトのパラメータ（開始/終了の力覚値）を設定します。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) SetRampForce(b []byte) {
	var v SetRampForceOutputData
	_ = v.UnmarshalBinary(b)
	effect := m.effectPool.Get(v.EffectBlockIndex)
	if effect == nil {
		return
	}
	effect.SetRampParam(effects.RampParam{
		StartMagnitude: q16.Fixed(int32(v.StartMagnitude) * q16.Scale / 32767),
		EndMagnitude:   q16.Fixed(int32(v.EndMagnitude) * q16.Scale / 32767),
	})
}

// SetCustomForceData はHIDレポート0x07（Set Custom Force Data Output）を処理します。
// カスタム力波形のデータブロックを、指定オフセットへ書き込みます。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) SetCustomForceData(b []byte) {
	var v SetCustomForceDataOutputData
	_ = v.UnmarshalBinary(b)
	effect := m.effectPool.Get(v.EffectBlockIndex)
	if effect == nil {
		return
	}
	effect.WriteCustomData(int(v.DataOffset), v.Data[:])
}

// SetDownloadForceSample はHIDレポート0x08（Set Download Force Sample Output）を処理します。
// ストリーミングされる力サンプルの最新値を保持します。
// このレポートにはエフェクトブロックの指定がないため、プール内の全エフェクトへ渡します
// （実際に参照するのは再生中のカスタム力エフェクトだけです）。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) SetDownloadForceSample(b []byte) {
	var v SetDownloadForceSampleOutputData
	_ = v.UnmarshalBinary(b)
	for i := 1; i <= m.effectPool.Len(); i++ {
		if effect := m.effectPool.Get(uint8(i)); effect != nil {
			effect.SetStreamSample(v.X, v.Y)
		}
	}
}

// EffectOperation はHIDレポート0x0A（Effect Operation Output）を処理します。
// エフェクトの再生操作（開始、単独開始、停止）を実行します。
// LoopCountが0xFFの場合は無限ループとして扱います。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) EffectOperation(b []byte) {
	var v EffectOperationOutputData
	_ = v.UnmarshalBinary(b)
	switch v.Operation {
	case EOStart:
		effect := m.effectPool.Get(v.EffectBlockIndex)
		if effect == nil {
			return
		}
		switch v.LoopCount {
		case 0xff:
			effect.SetDuration(q16.Zero)
		default:
			// DirectInput の「無限」はドライバ側で記述子の論理最大 (32767ms) や
			// 0xFFFF に丸められて届くため、その域の Duration は無限として扱う
			if effect.EffectParam().Duration >= q16.Fixed(32767 * int64(q16.Scale) / 1000) {
				effect.SetDuration(q16.Zero)
			} else {
				effect.SetDuration(q16.Mul(effect.EffectParam().Duration, q16.FromInt(int(v.LoopCount))))
			}
		}
		m.StartEffect(v.EffectBlockIndex)
	case EOStartSolo:
		effect := m.effectPool.Get(v.EffectBlockIndex)
		if effect == nil {
			return
		}
		switch v.LoopCount {
		case 0xff:
			effect.SetDuration(q16.Zero)
		default:
			if effect.EffectParam().Duration >= q16.Fixed(32767 * int64(q16.Scale) / 1000) {
				effect.SetDuration(q16.Zero)
			} else {
				effect.SetDuration(q16.Mul(effect.EffectParam().Duration, q16.FromInt(int(v.LoopCount))))
			}
		}
		m.StopAllEffects()
		m.StartEffect(v.EffectBlockIndex)
	case EOStop:
		m.StopEffect(v.EffectBlockIndex)
	}
}

// BlockFree はHIDレポート0x0B（Block Free Output）を処理します。
// 指定されたエフェクトブロックを解放します。
// EffectBlockIndexが0xFFの場合は全エフェクトを解放します。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) BlockFree(b []byte) {
	var v BlockFreeOutputData
	_ = v.UnmarshalBinary(b)
	if v.EffectBlockIndex == 0xff {
		m.FreeAllEffects()
		return
	}
	m.FreeEffect(v.EffectBlockIndex)
}

// DeviceControl はHIDレポート0x0C（Device Control Output）を処理します。
// デバイスの制御コマンド（アクチュエータ有効/無効、全停止、リセット、一時停止/再開）を実行します。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) DeviceControl(b []byte) {
	var v DeviceControlOutputData
	_ = v.UnmarshalBinary(b)
	switch v.Control {
	case ControlEnableActuators:
		m.enabled = true
	case ControlDisableActuators:
		m.enabled = false
	case ControlStopAllEffects:
		m.effectPool.StopAll()
	case ControlReset:
		m.FreeAllEffects()
	case ControlPause:
		m.paused = true
	case ControlContinue:
		m.paused = false
	}
}

// DeviceGain はHIDレポート0x0D（Device Gain Output）を処理します。
// デバイスのゲイン値を設定します。この値はCalcForces()で力覚計算時に使用されます。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) DeviceGain(b []byte) {
	var v DeviceGainOutputData
	_ = v.UnmarshalBinary(b)
	m.effectPool.SetGain(q16.Fixed(int32(v.Gain) * q16.Scale / 255))
}

// SetCustomForce はHIDレポート0x0E（Set Custom Force Output）を処理します。
// カスタム力エフェクトのパラメータ（サンプル数・サンプル周期）を設定します。
//
// Parameters:
//   - b: ホストから受信したバイナリデータ
func (m *PIDHandler) SetCustomForce(b []byte) {
	var v SetCustomForceOutputData
	_ = v.UnmarshalBinary(b)
	effect := m.effectPool.Get(v.EffectBlockIndex)
	if effect == nil {
		return
	}
	effect.SetCustomParam(effects.CustomParam{
		SampleCount:  int(v.SampleCount),
		SamplePeriod: q16.Fixed(int64(v.SamplePeriod) * int64(q16.Scale) / 1000), // ms → sec
	})
}

// ============================================================================
// 力覚計算 — コア機能
// ============================================================================

// Calc はすべてのアクティブなエフェクトの力を合計して計算します。
// この関数はメインループから定期的に呼び出されることを想定しています。
//
// 処理フロー:
//  1. pausedがtrueの場合はゼロ力を返す
//  2. 各エフェクトについて、ALLOCATEDかつPLAYING状態か確認
//  3. 期限切れのエフェクトは自動停止
//  4. 各エフェクトのForce()メソッドを呼び出し、X/Y軸の力を合計
//
// Returns:
//   - q16.Fixed: 軸力
func (m *PIDHandler) Calc(params *effects.Params, axis int) q16.Fixed {
	if !m.enabled || m.paused {
		return q16.Zero
	}
	return m.effectPool.Calc(params, axis)
}
