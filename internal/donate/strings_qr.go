// strings_qr.go 提供二维码错误文案构造（避免 qr.go 直接拼中文）。
package donate

import "fmt"

// errEncodeQRMessage 渲染编码错误文案。
func errEncodeQRMessage(err error) string {
	return fmt.Sprintf(errEncodeQRFormat, err)
}
