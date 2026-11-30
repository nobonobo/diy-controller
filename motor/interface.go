package motor

import (
	"errors"
	"runtime"
	"time"

	"github.com/nobonobo/q16"
	"tinygo.org/x/drivers/mcp2515"
)

// ResponseTimeout はモーターコントローラーからのCAN応答待ちの上限です。
// 応答がないまま待ち続けるとメインループ全体が止まるため、必ずタイムアウトします。
const ResponseTimeout = 5 * time.Millisecond

// ErrResponseTimeout はモーターコントローラーから応答がなかった場合のエラーです。
var ErrResponseTimeout = errors.New("motor response timeout")

// WaitFrame はCANフレームを1つ受信するまで待ちます（タイムアウト付き）。
func WaitFrame(can *mcp2515.Device) (*mcp2515.CANMsg, error) {
	deadline := time.Now().Add(ResponseTimeout)
	for !can.Received() {
		if time.Now().After(deadline) {
			return nil, ErrResponseTimeout
		}
		runtime.Gosched()
	}
	return can.Rx()
}

type Motor interface {
	Setup() error
	Enable() error
	Disable() error
	State() (*State, error)
	Output(pow q16.Fixed) error
}
