package main

import (
	"encoding/json"

	"github.com/dzshzx/Zeta/helper/conv"
	"github.com/dzshzx/Zeta/helper/core"
	"github.com/dzshzx/Zeta/helper/occupancy"
)

// hostClientFile 是托管目录里记着客户端设备 JSON 的文件名，供另一个包查别处占用时读取。
const hostClientFile = occupancy.LegacyClientFile

// keepHostClient 把设备 d 记进本包托管进程 key 的托管目录。
func (e *env) keepHostClient(key string, d conv.Device) error {
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return e.writeHostFile(key, hostClientFile, string(data))
}

// clientDevice 返回客户端 c 所在的设备；未握手时返回未知。
func clientDevice(c *core.Client) conv.Device {
	d := occupancy.IntroducedDevice(c.Introduced())
	return conv.Device{Name: d.Name, Local: d.Local}
}
