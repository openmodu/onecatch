package toolstatus

import (
	"testing"

	"github.com/dyike/keel/ui/locale"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestFailureDistinguishesSandboxFromExitStatus(t *testing.T) {
	locale.Apply(locale.Chinese())
	for _, tc := range []struct {
		failure      *agentrun.CommandFailure
		output, want string
	}{
		{&agentrun.CommandFailure{ExitCode: 1}, "FAIL", "命令退出码 1"},
		{&agentrun.CommandFailure{ExitCode: 1}, "Command denied by sandbox\n", "沙箱拒绝了这条命令"},
		{&agentrun.CommandFailure{Declined: true}, "", "命令未获批准"},
		{nil, "", "工具未返回错误详情"},
		{nil, "file does not exist", ""},
	} {
		if got := Failure(tc.failure, tc.output); got != tc.want {
			t.Errorf("Failure(%+v, %q) = %q, want %q", tc.failure, tc.output, got, tc.want)
		}
	}
}

func TestToolErrorCount(t *testing.T) {
	defer locale.Apply(locale.Current())
	locale.Apply(locale.Chinese())
	if got := ErrorCount(1); got != "1 次工具报错" {
		t.Fatal(got)
	}
	locale.Apply(locale.English())
	if ErrorCount(1) != "1 tool error" || ErrorCount(2) != "2 tool errors" {
		t.Fatal("incorrect tool error count")
	}
}
