package main

import (
	"runtime"
	"time"

	"machine/usb"
	"machine/usb/hid/joystick"

	"github.com/marben/irpc"
	"github.com/nobonobo/q16"

	"github.com/nobonobo/diy-controller/board"
	"github.com/nobonobo/diy-controller/controller"
	"github.com/nobonobo/diy-controller/effects"
	"github.com/nobonobo/diy-controller/motor"
	"github.com/nobonobo/diy-controller/pid"
	"github.com/nobonobo/diy-controller/service"
	"github.com/nobonobo/diy-controller/stdio"
)

const MaxUserEffects = 8

var (
	pool = effects.NewEffectPool(MaxUserEffects)
	ph   = pid.NewPIDHandler(pool)
	js   = joystick.UseSettings(pid.Definitions,
		ph.RxHandler, ph.SetupHandler, pid.Descriptor)
)

// steeringToHID converts a controller angle to a HID
// axis value in -32767..32767. The lock position
// (±half) maps to full scale: the effective range is
// shortened by half/16384 (about one sensor
// quantization step), so the value saturates slightly
// before the lock and both directions reach exactly
// ±32767 at full lock despite sensor quantization.
// The result is rounded to the nearest count.
func steeringToHID(angle, half q16.Fixed) int {
	h := int64(half)
	if h <= 0 {
		return 0
	}
	r := h - h/16384
	v := 32767 * int64(angle)
	if v >= 0 {
		v = (v + r/2) / r
	} else {
		v = (v - r/2) / r
	}
	if v > 32767 {
		return 32767
	}
	if v < -32767 {
		return -32767
	}
	return int(v)
}

func run(cntl *controller.Controller) {
	impl := &Service{controller: cntl}
	svc := service.NewServiceIrpcService(impl)
	if err := impl.Load(); err != nil {
		impl.Reset()
		//impl.Store()
	}
	conn := stdio.NewStdio()
	defer conn.Close()
	ep := irpc.NewEndpoint(conn, irpc.WithEndpointServices(svc))
	defer ep.Close()
	<-ep.Context().Done()
}

func init() {
	//usb.VendorID = 0x2341
	//usb.ProductID = 0x8036
	usb.Product = "DIY Steering Controller"
	usb.Manufacturer = "Switch Science"
	board.LCD.Show(board.Logo)
	board.LCD.Display()
}

func main() {
	/*
		for !machine.Serial.DTR() {
			time.Sleep(100 * time.Millisecond)
		}
	*/
	can, err := board.NewCan(motor.CanRate, motor.CanExtended)
	if err != nil {
		//println(err)
		select {}
	}
	cntl := controller.New(pool)
	cntl.SetSettings(motor.DefaultSettings())
	mot := motor.New(can)
	// モーターの電源が後から入っても復帰できるよう、応答があるまでリトライする
	for err := mot.Setup(); err != nil; err = mot.Setup() {
		time.Sleep(100 * time.Millisecond)
	}
	tick := time.NewTicker(time.Millisecond)
	input := new(controller.Input)
	cnt := 0
	// Idle detection: if every axis stays within the threshold of its
	// reference value for 180s, stop sending HID reports until an axis
	// moves beyond the threshold again.
	const axisThreshold = 2000
	const idleTimeout = 180 * time.Second
	var refAxes [6]int
	refInit := false
	idleBegin := time.Now()
	idle := false
	//println("setup completed")
	go func() {
		for {
			run(cntl)
			runtime.GC()
		}
	}()
	for range tick.C {
		cnt++
		if (cnt/500)%2 == 0 {
			board.LED2.Low()
		} else {
			board.LED2.High()
		}
		state, err := mot.State()
		if err != nil {
			// モーター無応答時はこのティックを捨てて次のティックで再試行する
			continue
		}
		input.Angle = state.Angle
		input.Velocity = state.Velocity
		out := cntl.Update(input, 0)
		steering := steeringToHID(out.Angle, cntl.Settings().HalfOfL2L)
		if cnt%10 == 0 {
			var axes [6]int
			axes[0] = steering
			axes[2] = steering
			js.SetAxis(0, steering)
			js.SetAxis(2, steering)
			if WithTrigger {
				slider1, slider2 := TriggerUpdate()
				axes[4] = int(slider1)
				axes[5] = int(slider2)
				js.SetAxis(4, int(slider1))
				js.SetAxis(5, int(slider2))
			}
			gamepad := cntl.GamePad()
			if gamepad != nil {
				axes[1] = int(gamepad.YAxis)
				axes[3] = int(gamepad.RxAxis)
				js.SetAxis(1, int(gamepad.YAxis))
				js.SetAxis(3, int(gamepad.RxAxis))
				if !WithTrigger {
					axes[4] = int(gamepad.RyAxis)
					axes[5] = int(gamepad.RzAxis)
					js.SetAxis(4, int(gamepad.RyAxis))
					js.SetAxis(5, int(gamepad.RzAxis))
				}
				/*
					js.Buttons[0] = byte(gamepad.Buttons & 0xff)
					js.Buttons[1] = byte(gamepad.Buttons >> 8 & 0xff)
					js.SetHat(0, joystick.HatDirection(gamepad.Hat))
					js.SetHat(1, joystick.HatDirection(gamepad.Hat))
				*/
			}
			if !refInit {
				refAxes = axes
				refInit = true
			}
			active := false
			for i, v := range axes {
				d := v - refAxes[i]
				if d < 0 {
					d = -d
				}
				if d > axisThreshold {
					active = true
				}
			}
			now := time.Now()
			if active {
				refAxes = axes
				idleBegin = now
				idle = false
			} else if now.Sub(idleBegin) > idleTimeout {
				idle = true
			}
			if !idle {
				js.SendState()
			}
		}
		/*
			if cnt%1000 == 0 {
				fmt.Printf("steering: %d, out: %+v\n", steering, out)
			}
		*/
		// 出力失敗は致命的ではないので無視し、次のティックで再送する
		mot.Output(out.Power)
	}
}
