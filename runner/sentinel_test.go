package runner_test

import (
	"testing"

	"github.com/oekit/pkg/errors"

	"github.com/yi-nology/goagent-kernel/controlplane"
	"github.com/yi-nology/goagent-kernel/delegate"
	"github.com/yi-nology/goagent-kernel/runner"
)

// TestValidationSentinels 确定性校验失败必须可 errors.Is 分流（issue #692）：
// 哨兵族存在的意义就是调用方按类别处置，不再匹配中文文案。
func TestValidationSentinels(t *testing.T) {
	cases := []struct {
		name string
		got  error
		want error
	}{
		{"声明缺 ID", (&runner.Descriptor{ID: "   "}).Validate(), runner.ErrMissingActorID},
		{"声明空能力", (&runner.Descriptor{
			ID:           "r1",
			Capabilities: []delegate.Capability{"  "},
		}).Validate(), runner.ErrEmptyCapability},
		{"声明重复能力", (&runner.Descriptor{
			ID:           "r1",
			Capabilities: []delegate.Capability{"cap-a", "cap-a"},
		}).Validate(), runner.ErrDuplicateCapability},
		{"声明空区域", (&runner.Descriptor{
			ID:      "r1",
			Regions: []string{" "},
		}).Validate(), runner.ErrEmptyRegion},
		{"声明重复区域", (&runner.Descriptor{
			ID:      "r1",
			Regions: []string{"zone-1", "zone-1"},
		}).Validate(), runner.ErrDuplicateRegion},
		{"资源为负", (&runner.Resources{CPU: -1}).Validate(), runner.ErrNegativeResource},
		{"要求空能力", (&runner.Requirements{
			Capabilities: []delegate.Capability{""},
		}).Validate(), runner.ErrEmptyCapability},
		{"要求指令不在词表", (&runner.Requirements{
			Commands: []controlplane.CommandType{"nope"},
		}).Validate(), runner.ErrUnknownCommand},
	}
	for _, tc := range cases {
		if !errors.Is(tc.got, tc.want) {
			t.Errorf("%s：应判为 %v，实得 %v", tc.name, tc.want, tc.got)
		}
	}
}

// TestPlanTransferSentinels 转移输入的确定性失败同样按哨兵分流。
func TestPlanTransferSentinels(t *testing.T) {
	base := func() runner.TransferInput {
		return runner.TransferInput{
			OldRunner: "old-1",
			NewRunner: "new-1",
			OldEpoch:  1,
		}
	}

	in := base()
	in.OldRunner = " "
	if _, err := runner.PlanTransfer(in); !errors.Is(err, runner.ErrMissingActorID) {
		t.Errorf("缺旧执行体 ID：应判为 ErrMissingActorID，实得 %v", err)
	}

	in = base()
	in.OldEpoch = 0
	if _, err := runner.PlanTransfer(in); !errors.Is(err, runner.ErrMissingEpoch) {
		t.Errorf("缺旧代次：应判为 ErrMissingEpoch，实得 %v", err)
	}
}
