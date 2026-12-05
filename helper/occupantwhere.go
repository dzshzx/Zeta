package main

import (
	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/occupancy"
)

// clientDevice 返回客户端 c 所在的设备；未握手时返回未知。
func clientDevice(c *core.Client) conv.Device {
	d := occupancy.IntroducedDevice(c.Introduced())
	return conv.Device{Name: d.Name, Local: d.Local}
}
