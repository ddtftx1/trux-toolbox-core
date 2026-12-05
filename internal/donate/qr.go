// qr.go 用 qrterminal v3.2.1 在半块模式下渲染二维码（SPEC AB-04）。
//
// 输出：垂直半块字符（␠ ▀ ▄ █），深色终端约定，无 ANSI；静区 4 模块；
// 典型 payload（如 wxp://…，53 字节 → version 3）输出恰好 37 列 × 19 行。
package donate

import (
	"bytes"
	"errors"
	"strings"

	"github.com/mdp/qrterminal/v3"
	"rsc.io/qr"
)

const (
	// qrQuietZone 是二维码静区模块数（上下左右各 4，SPEC AB-04）。
	qrQuietZone = 4
	// qrMaxModules 是可渲染的矩阵上限：version 10（57 模块）起不渲染，
	// 回退为由调用方显示 value 原文（SPEC AB-04「超 57 模块」）。
	qrMaxModules = 57
)

// ErrQRTooLarge 表示二维码内容过大（version 10+ / 57 模块起），不应在终端渲染。
//
// 调用方收到该错误后应回退为显示 value 原文供复制（SPEC AB-04）。
var ErrQRTooLarge = errors.New(errTooLargeMessage)

// RenderQR 把 value 渲染为二维码文本（垂直半块，无 ANSI，去掉末尾换行）。
//
// 返回内容每行宽度 = 模块边长 + 2*静区（典型 37 列），行数 = 静区/2 + ceil((模块+1)/2)
// + 静区/2（典型 19 行）。内容过长（version 10+，57 模块起）返回 ErrQRTooLarge；
// 编码失败同样包装为 ErrQRTooLarge，便于调用方统一回退显示原文。
func RenderQR(value string) (string, error) {
	// 先用 rsc.io/qr 预编码：qrterminal.GenerateWithConfig 会忽略编码错误，
	// 这里提前捕获「内容过长」并做模块数上限判断。
	code, err := qr.Encode(value, qr.L)
	if err != nil {
		return "", errQRCodeError(err)
	}
	if code.Size >= qrMaxModules {
		return "", ErrQRTooLarge
	}
	var buffer bytes.Buffer
	qrterminal.GenerateWithConfig(value, qrterminal.Config{
		Level:      qrterminal.L,
		HalfBlocks: true,
		QuietZone:  qrQuietZone,
		Writer:     &buffer,
	})
	return strings.TrimSuffix(buffer.String(), "\n"), nil
}

// errQRCodeError 包装底层编码错误，保留 errors.Is(ErrQRTooLarge) 语义。
func errQRCodeError(err error) error {
	return &qrEncodeError{cause: err}
}

// qrEncodeError 让编码错误同时匹配 ErrQRTooLarge 与原始错误。
type qrEncodeError struct {
	cause error
}

// Error 实现 error。
func (e *qrEncodeError) Error() string { return errEncodeQRMessage(e.cause) }

// Unwrap 返回底层错误。
func (e *qrEncodeError) Unwrap() error { return e.cause }

// Is 让 errors.Is(err, ErrQRTooLarge) 成立。
func (e *qrEncodeError) Is(target error) bool { return target == ErrQRTooLarge }
