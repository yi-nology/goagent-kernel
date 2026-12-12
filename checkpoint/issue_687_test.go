package checkpoint

import (
	"testing"

	"github.com/oekit/pkg/errors"
)

// #687：快照跨版本兼容要有判据位——零值兼容、迁移链按序走、缺一步显式报错。
//
// 判据四组：
// ① 零值 = 初版语义：旧快照（无版本字段）逐字兼容，不需一次性数据迁移；
// ② 已注册链按序走：每一步的产出喂给下一步，版本号推进到 target；
// ③ 链上缺一步 ⇒ 显式错误（附 from/to），绝不猜着迁；
// ④ 目标版本低于当前版本 ⇒ 错误（不降级）；注册了不推进版本的步 ⇒ 错误
//
// （死循环防护）。

// TestSnapshotZeroVersionIsInitial 零值 = 初版语义，其余字段逐字不变。
func TestSnapshotZeroVersionIsInitial(t *testing.T) {
	in := Snapshot{
		RunID:  "run-zero",
		Seq:    7,
		Status: "running",
		Done:   []string{"step-a"},
		Fields: map[string]string{"goal": "x"},
	}
	out, err := Migrate(in, SchemaVersionInitial)
	if err != nil {
		t.Fatalf("零值快照迁到初版不应失败: %v", err)
	}
	if out.SchemaVersion != SchemaVersionInitial {
		t.Fatalf("零值应归一为初版号 %d, got %d", SchemaVersionInitial, out.SchemaVersion)
	}
	if out.RunID != in.RunID || out.Seq != in.Seq || out.Status != in.Status {
		t.Fatalf("迁移不得改事实字段: %+v", out)
	}
	if len(out.Done) != 1 || out.Done[0] != "step-a" {
		t.Fatalf("Done 不得被迁移改写: %v", out.Done)
	}
	if out.Fields["goal"] != "x" {
		t.Fatalf("Fields 不得被迁移改写: %v", out.Fields)
	}
}

// TestMigrateChainAppliesRegisteredSteps 迁移链按序走，版本推进到 target。
func TestMigrateChainAppliesRegisteredSteps(t *testing.T) {
	RegisterMigration(101, 102, func(s Snapshot) (Snapshot, error) {
		s.Status = "v2"
		return s, nil
	})
	RegisterMigration(102, 103, func(s Snapshot) (Snapshot, error) {
		s.Status = s.Status + "+v3"
		return s, nil
	})
	in := Snapshot{RunID: "run-chain", Seq: 1, Status: "v1", SchemaVersion: 101}
	out, err := Migrate(in, 103)
	if err != nil {
		t.Fatalf("已注册的两步迁移链应走通: %v", err)
	}
	if out.Status != "v2+v3" {
		t.Fatalf("两步迁移应按序生效, got Status=%q", out.Status)
	}
	if out.SchemaVersion != 103 {
		t.Fatalf("迁后版本应为 103, got %d", out.SchemaVersion)
	}
	if out.RunID != in.RunID || out.Seq != in.Seq {
		t.Fatalf("迁移不得改事实字段: %+v", out)
	}
}

// TestMigrateMissingStepIsExplicit 链上缺一步 ⇒ 显式错误，不猜着迁。
func TestMigrateMissingStepIsExplicit(t *testing.T) {
	in := Snapshot{RunID: "run-gap", Seq: 1, SchemaVersion: 201}
	_, err := Migrate(in, 203)
	if !errors.Is(err, ErrUnknownSchemaVersion) {
		t.Fatalf("缺一步迁移应报 ErrUnknownSchemaVersion, got %v", err)
	}
}

// TestMigrateRefusesDowngrade 目标版本低于当前版本 ⇒ 错误（不降级）。
func TestMigrateRefusesDowngrade(t *testing.T) {
	in := Snapshot{RunID: "run-new", Seq: 1, SchemaVersion: 300}
	_, err := Migrate(in, 299)
	if !errors.Is(err, ErrUnknownSchemaVersion) {
		t.Fatalf("降级迁移应被拒为 ErrUnknownSchemaVersion, got %v", err)
	}
}

// TestMigrateRejectsNonAdvancingStep 注册的步不推进版本 ⇒ 错误（死循环防护）。
func TestMigrateRejectsNonAdvancingStep(t *testing.T) {
	RegisterMigration(401, 401, func(s Snapshot) (Snapshot, error) { return s, nil })
	in := Snapshot{RunID: "run-loop", Seq: 1, SchemaVersion: 401}
	_, err := Migrate(in, 402)
	if !errors.Is(err, ErrUnknownSchemaVersion) {
		t.Fatalf("不推进版本的迁移步应被拒（死循环防护）, got %v", err)
	}
}
