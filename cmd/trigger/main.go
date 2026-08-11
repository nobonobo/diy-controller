package main

import (
	"fmt"
	"time"

	"github.com/nobonobo/diy-controller/board"
	"github.com/nobonobo/diy-controller/utils"
)

func main() {
	slider1 := utils.NewAutoMinMax(8, 100, 0, 32767)
	slider2 := utils.NewAutoMinMax(8, 100, 0, 32767)
	for {
		time.Sleep(10 * time.Millisecond)
		slider1.Add(-int32(board.SLIDER1.Get()))
		slider2.Add(-int32(board.SLIDER2.Get()))
		fmt.Printf("\r %7d %7d", slider1.Map(), slider2.Map())
	}
}
