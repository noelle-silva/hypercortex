package cli

import (
	"fmt"
	"io"
)

// 终端输出辅助：输出流写入失败不改变命令的业务结果，统一在此显式忽略，
// 避免各调用点散落裸 fmt.Fprint 造成错误检查口径不一。

// writeText 把文本写入输出流。
func writeText(w io.Writer, text string) {
	_, _ = io.WriteString(w, text)
}

// writeFormat 按格式把文本写入输出流。
func writeFormat(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

// writeLine 按行写入输出流。
func writeLine(w io.Writer, args ...any) {
	_, _ = fmt.Fprintln(w, args...)
}
