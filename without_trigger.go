//go:build !trigger

package main

const WithTrigger = false

func TriggerUpdate() (int32, int32) { return 0, 0 }
