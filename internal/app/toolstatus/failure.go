// Package toolstatus formats tool diagnostics shared by the desktop and phone.
package toolstatus

import (
	"fmt"
	"strings"

	"github.com/dyike/keel/ui/locale"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

// Failure describes a failed result without changing its copyable output.
// Exit codes alone cannot tell us whether a command needed permission.
func Failure(cmd *agentrun.CommandFailure, output string) string {
	text := func(zh, en string) string {
		if locale.Current().Lang == "en" {
			return en
		}
		return zh
	}
	output = strings.TrimSpace(output)
	switch {
	case output == "Command denied by sandbox":
		return text("沙箱拒绝了这条命令", "Command blocked by the sandbox")
	case cmd != nil && cmd.Declined:
		return text("命令未获批准", "Command declined")
	case cmd != nil && cmd.ExitCode != 0:
		return fmt.Sprintf(text("命令退出码 %d", "Command exit code %d"), cmd.ExitCode)
	case output == "":
		return text("工具未返回错误详情", "No error details returned")
	}
	return ""
}
