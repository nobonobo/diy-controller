//go:build trigger

package main

import (
	"github.com/nobonobo/diy-controller/board"
	"github.com/nobonobo/diy-controller/utils"
)

const WithTrigger = true

var (
	slider1 = utils.NewAutoMinMax(8, 100, 0, 32767)
	slider2 = utils.NewAutoMinMax(8, 100, 0, 32767)
)

func TriggerUpdate() (int32, int32) {
	slider1.Add(-int32(board.SLIDER1.Get()))
	slider2.Add(-int32(board.SLIDER2.Get()))
	return slider1.Map(), slider2.Map()
}
