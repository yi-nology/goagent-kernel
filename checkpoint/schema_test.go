package checkpoint

import (
	"context"
	"strings"
	"testing"

	"github.com/oekit/pkg/errors"
)

// schemaFakeStore 只为 schema 测试存在的最小 Store 实现。
type schemaFakeStore struct {
	snap  Snapshot
	found bool
}

func (s *schemaFakeStore) Save(_ context.Context, snap Snapshot) error {
	s.snap = snap
	s.found = true
	return nil
}

func (s *schemaFakeStore) Load(_ context.Context, _ string) (Snapshot, error) {
	if !s.found {
		return Snapshot{}, ErrNotFound
	}
	return s.snap, nil
}

// TestMigrateZeroVersionNoop #687：零值 = 初版语义，当前版本即零值 ⇒ 不迁移。
func TestMigrateZeroVersionNoop(t *testing.T) {
	snap := Snapshot{RunID: "r1", Seq: 3, Status: "running", Done: []string{"a"}}
	got, err := Migrate(snap)
	if err != nil {
		t.Fatalf("零值快照不应迁移失败: %v", err)
	}
	if got.SchemaVersion != 0 || got.Seq != 3 || got.Status != "running" {
		t.Fatalf("零值快照应原样返回，实得 %+v", got)
	}
}

// TestMigrateChain #687：迁移链按版本号逐步推进。
func TestMigrateChain(t *testing.T) {
	RegisterMigration(100, 101, func(s Snapshot) (Snapshot, error) {
		s.Status = s.Status + "-v101"
		return s, nil
	})
	RegisterMigration(101, 102, func(s Snapshot) (Snapshot, error) {
		s.Status = s.Status + "-v102"
		return s, nil
	})

	got, err := MigrateTo(Snapshot{RunID: "r1", Seq: 1, SchemaVersion: 100}, 102)
	if err != nil {
		t.Fatalf("迁移链应走通: %v", err)
	}
	if got.SchemaVersion != 102 {
		t.Fatalf("迁移后版本应为 102，实得 %d", got.SchemaVersion)
	}
	if got.Status != "-v101-v102" {
		t.Fatalf("两步迁移都应生效，实得 Status=%q", got.Status)
	}
}

// TestMigrateUnregisteredVersion #687：链上缺一步 ⇒ 显式错误（附 from/to）。
func TestMigrateUnregisteredVersion(t *testing.T) {
	_, err := MigrateTo(Snapshot{RunID: "r1", Seq: 1, SchemaVersion: 200}, 201)
	if err == nil {
		t.Fatal("未注册版本的迁移应报错")
	}
	if !errors.Is(err, ErrUnknownSchemaVersion) {
		t.Fatalf("应报 ErrUnknownSchemaVersion，实得 %v", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "200") || !strings.Contains(msg, "201") {
		t.Fatalf("错误文案应附 from/to，实得 %q", msg)
	}
}

// TestMigrateDowngradeRejected #687：快照版本高于目标 ⇒ 显式错误（不降级解读）。
func TestMigrateDowngradeRejected(t *testing.T) {
	_, err := MigrateTo(Snapshot{RunID: "r1", Seq: 1, SchemaVersion: 300}, 299)
	if err == nil {
		t.Fatal("高于目标版本的快照应报错")
	}
	if !errors.Is(err, ErrUnknownSchemaVersion) {
		t.Fatalf("应报 ErrUnknownSchemaVersion，实得 %v", err)
	}
}

// TestMigrateChainBroken #687：链中断（中间版本没注册出边）⇒ 显式错误。
func TestMigrateChainBroken(t *testing.T) {
	RegisterMigration(400, 401, func(s Snapshot) (Snapshot, error) { return s, nil })
	_, err := MigrateTo(Snapshot{RunID: "r1", Seq: 1, SchemaVersion: 400}, 402)
	if err == nil {
		t.Fatal("链中断时应报错")
	}
	if !errors.Is(err, ErrUnknownSchemaVersion) {
		t.Fatalf("应报 ErrUnknownSchemaVersion，实得 %v", err)
	}
}

// TestMigrateErrorPropagated #687：迁移函数报错 ⇒ 原样带出（不吞）。
func TestMigrateErrorPropagated(t *testing.T) {
	boom := errors.New("迁移失败")
	RegisterMigration(500, 501, func(Snapshot) (Snapshot, error) { return Snapshot{}, boom })
	_, err := MigrateTo(Snapshot{RunID: "r1", Seq: 1, SchemaVersion: 500}, 501)
	if err == nil {
		t.Fatal("迁移函数报错时应带出")
	}
	if !errors.Is(err, boom) {
		t.Fatalf("应保留原错误，实得 %v", err)
	}
}

// TestRegisterMigrationPanics #687：注册期编程错误当场响（不静默覆盖）。
func TestRegisterMigrationPanics(t *testing.T) {
	cases := []struct {
		name string
		call func()
	}{
		{"nil 迁移函数", func() { RegisterMigration(600, 601, nil) }},
		{"自环", func() { RegisterMigration(602, 602, func(s Snapshot) (Snapshot, error) { return s, nil }) }},
		{"重复注册同一 from", func() {
			RegisterMigration(603, 604, func(s Snapshot) (Snapshot, error) { return s, nil })
			RegisterMigration(603, 605, func(s Snapshot) (Snapshot, error) { return s, nil })
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatalf("%s 应 panic", tc.name)
				}
			}()
			tc.call()
		})
	}
}

// TestLoadMigrated #687：读回 + 迁移一步到位；无记录 ⇒ ErrNotFound 原样回传。
func TestLoadMigrated(t *testing.T) {
	st := &schemaFakeStore{}
	if _, err := LoadMigrated(context.Background(), st, "r1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("无记录应报 ErrNotFound，实得 %v", err)
	}

	RegisterMigration(700, 701, func(s Snapshot) (Snapshot, error) {
		s.Status = "migrated"
		return s, nil
	})
	st2 := &schemaFakeStore{snap: Snapshot{RunID: "r1", Seq: 2, SchemaVersion: 700}, found: true}
	got, err := LoadMigratedTo(context.Background(), st2, "r1", 701)
	if err != nil {
		t.Fatalf("读回并迁移应成功: %v", err)
	}
	if got.Status != "migrated" || got.SchemaVersion != 701 {
		t.Fatalf("迁移结果不对: %+v", got)
	}
}
