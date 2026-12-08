# 契约套件接入判据与下游接入指针（CONTRACT-ADOPTION）

> **这是什么**：七套件「宿主怎么接、接到什么程度算接、谁接了」的一页总表——
> #607 把「套件自测」扩成「套件自测 + 本仓宿主接入」之后，**下游接入**这半边
> 没有机制面：delegatetest / artifacttest 至今零宿主，「接入完成」的判据散落
> 在 USAGE 各包节。本文是机器可判登记面（`docs/contract-adoption.yaml`）的
> 人读版；两者由同一道门禁对账（`make hostsurfacecheck`，判据
> `internal/hostsurface.JudgeAdoption`，issue #635）。

updated: 2026-12-09

## 一、七套件总表

| 套件 | 入口（**全接**才算接入） | 场景数 | 变异/负对照面 | 接入契约段 |
|---|---|---|---|---|
| `sidetest` | `Run` + `RunSinkContract`（用到 FencedSink 面） | 34+6 | sink 六变异 | 包注释 |
| `taskboard/boardtest` | `Run`（多租户另接 `RunTenant`；规模用 `RunConfig`） | 19+租户族 | mutation_test.go | 包注释 |
| `invocation/invocationtest` | `Run` | 全场景族 | recovery/mutation | 包注释 |
| `delegate/delegatetest` | `Run` + `RunSink`（两入口都接；只跑 Run 本仓无信号） | 15 场景矩阵 | sink_mutation 六变异 | 包注释 |
| `artifact/artifacttest` | `Run` | 逐样本双判 + unknown_ref | fail-closed 负向即判据 | 包注释 |
| `runner/runnertest` | `Run` + `RunObservation`（观测生产侧） | 7+10 | 六变异 + observe 三变异 | 包注释 |
| `ownership/ownershiptest` | `Run` | 11 | 参考实现变异验证 | 包注释 |

**硬失败口径（全体套件一致）**：套件入口一律 `t.Fatalf`，不 `t.Skip`——显式接入
＝声明「我这个实现要满足契约」，跳过场景等于把「我没测过」伪装成「我通过了」。
factory/adapter 每场景构造一份**全新**实现（场景间不得共享状态）。

## 二、怎么接（与 make 无关的纯 go test 形态）

下游在自己的 CI 里加一个测试文件即可——不需要引本仓 Makefile：

```go
// 套件自测与本仓宿主接入的判据都在 kernel 侧跑；
// 下游要做的只是把「自己的实现」喂给套件入口。
func TestBoardContract(t *testing.T) {
    boardtest.Run(t, func(t *testing.T, clock *boardtest.FakeClock) boardtest.ClockedBoard {
        return myBoard(t, clock) // 宿主实现：每场景一份全新实例
    })
}
```

CI 声明口径：**一个 `Test*Contract` 函数接一个套件入口**；接了哪些入口就声明了
接到什么程度——只跑 `Run` 不跑 `RunSink`（delegatetest）或只跑 `Run` 不跑
`RunSinkContract`（sidetest 的栅栏面）的宿主，接入指针的 `entry` 列会如实显示
这半边缺口， MATURITY 的「有宿主」格不得记满。

## 三、接入指针（谁接了）

机器可判登记面在 `docs/contract-adoption.yaml`（判据见文件头注）：

- **本仓指针**（repo: goagent-kernel）：`pkg/Test` 存在性**机判**——登记的测试
  在仓里找不到即红（对齐 invariantcheck 的「指针必须真实存在」）。当前 7 条：
  coord ×2（sidetest.Run / boardtest.Run）、sideeffect ×1（RunSinkContract）、
  coord ×1（RunTenant）、invocation ×1、runner ×1、ownership ×1。
- **跨仓指针**（goagent-runtime 等）：存在性本仓判不了（如实边界，不硬判）——
  `evidence`（PR/commit/复勘说明）与 `as-of` 必填，缺失即红。当前 **0 条**：
  下游首接入时按 yaml 尾部的回填形态补行。
- **零宿主套件可见**：delegatetest / artifacttest 在 adoptions 里没有指针行——
  这正是 #635 登记的缺口本身；MATURITY 相关行的「宿主接入」格不得先于指针记
  「有宿主」（登记面先行，不阻塞于下游进度）。

## 四、判据边界（如实登记）

- 本仓门禁判「**登记的指针存在**」，判不了「它真的在下游 CI 跑 / 没被 skip」——
  下游接入的证据链（evidence + as-of）由人工复勘维护，与 HOST-SURFACE 地面真相
  节的跨仓口径同纪律。
- suites 表的「场景数 / 变异面」是人读字段（机判只要求非空）：语义一致性靠
  「套件包注释 ↔ 本文 ↔ registry yaml」三处 review 对齐，改场景数的 PR 必须
  三处同批。
