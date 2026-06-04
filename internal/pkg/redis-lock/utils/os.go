package utils

import (
	"fmt"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
)

// 获取机器id_线程id_协层id
func GetMacAndProcessAndGoroutineIDStr() (string, error) {
	mac, err := getMacID()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s_%s_%s", formatMac(mac), getProcessID(), getGoroutineID()), nil
}
func getProcessID() string {
	pid := os.Getpid()
	return strconv.Itoa(pid)
}
func getGoroutineID() string {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	idField := strings.Fields(strings.TrimPrefix(string(buf[:n]), "goroutine "))[0]
	return idField
}
func getMacID() (string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp != 0 &&
			iface.Flags&net.FlagLoopback == 0 &&
			len(iface.HardwareAddr) > 0 {
			// 去掉冒号，变成纯十六进制字符串，如 "aabbccddeeff"
			mac := iface.HardwareAddr.String()
			return formatMac(mac), nil
		}
	}
	return "", fmt.Errorf("未找到有效 MAC 地址")
}
func formatMac(mac string) string {
	// 把 "aa:bb:cc:dd:ee:ff" 变成 "aabbccddeeff"
	out := make([]byte, 0, 12)
	for _, b := range []byte(mac) {
		if b != ':' {
			out = append(out, b)
		}
	}
	return string(out)
}

// func main() {
// 	fmt.Println(GetMacAndProcessAndGoroutineIDStr())
// }
