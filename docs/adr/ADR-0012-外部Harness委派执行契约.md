# ADR-0012 · 外部 Harness 委派执行：身份、结果与对账的契约归属

| 项 | 内容 |
|---|---|
| **状态** | 已采纳（Accepted）——随 #575 讨论与 PR #576 落地 |
| **日期** | 2026-12-06 |
| **背景** | 下游 Argus（yi-nology/argus-service#149）要把代码审查执行委派给 Codex / Claude Code / OpenCode 等外部 Coding Harness，机制诉求汇总于 #575。核验结论：租约、围栏、幂等、未知态、事件游标、配额预留**均已存在**；真正缺的是「外部执行」与这些机制的**接缝判据**——执行身份四元组、生命周期与完整性的分离、不可恢复 Harness 的显式声明、未知态对账入口。 |
| **决策** | 六条：① 执行身份四元组，`AttemptID` 与围栏**同源铸造**；② 能力判定沿用 `delegate`（委托能力）与 `backend`（执行规格）两层，**不立第三套词表**；③ 结果拆成生命周期 / 完整性 / 可知性三轴，七值只是投影；④ 未知态只走 `sideeffect` + `reconcile`，对账前禁重试；⑤ 外部事件只走 `eventbus.DurablePublisher`，禁止旁路；⑥ 预算复用 `scheduling` 预留—结算，未回报 Usage 显式标记、不补零。 |
| **后果** | `delegate` 保持 Experimental 做**加法**：新增执行身份、结果三轴、续跑策略与 `Executor` 接口；三值回执语义不变。新增共享契约套件包 `delegate/delegatetest`（须同步登记 architecture-policy / api-lifecycle / README 包表 / HOST-SURFACE）。`DELIVERY-SEMANTICS` 增两行能力面；`INVARIANTS` 沿用七类、不新增类别，只给 `task-ownership` / `sideeffect-once` 两行追加委派场景指针（2026-12-06 后续 PR 已落地）。代价：宿主必须为每次 Attempt 持有可对账的幂等键，不能再拿「超时即失败」糊过去。 |
| **依据** | `delegate/delegate.go`（能力子集 / 三值回执）、`delegate/execution.go`（本 ADR 的加法面）、`backend/contract.go`（Isolation/Egress/Budget 三轴与 `ErrSilent`）、`taskboard`（`Fence` 与 `Lease.Token` 同源）、`handoff`（`Epoch` + `TakeAt`）、`sideeffect`（`OutcomeUncertain` / `FencedSink`）、`reconcile`（孤儿回收 + Outbox）、`eventbus`（`DurablePublisher` / 水位线 / 订阅游标）、`scheduling`（`QuotaStore.Reserve/Release`）、`cost`（实际用量词表）、`deadline`（会话墙钟三态）、`commitgate`（终态独占）、`finalize`（Cause→终态路由）。 |

> **一句话结论**：外部 Harness 的执行不进内核，但「交出去的是哪一次、回来的是不是完整、未知时向谁对账」三问必须由内核给判据——**身份与围栏同源、生命周期与完整性分轴、未知态只走对账**，三件都不新造机制。

---

## 缺口在哪儿（先证明不是重复建设）

| 诉求 | 已有机制 | 本 ADR 是否新增 |
|---|---|---|
| 能力不够就拒绝 | `delegate.Offer.Accept`（子集判定）+ `Route`（最小能力） | 不新增，沿用 |
| 隔离/资源/出站不达标就拒绝 | `backend.Spec.SatisfiedBy`（`ErrNotSatisfied` / `ErrSilent` / `ErrNoBackend`） | 不新增，沿用 |
| 陈旧的执行者提交结果 | `taskboard.Fence` / `Lease.Token`（`ErrLeaseLost`）；`handoff.Epoch` | 不新增，只要求身份与围栏同源 |
| 结果未知 | `sideeffect.OutcomeUncertain`（明文「禁止盲目重试」）；`reconcile` | 不新增，只定义外部结果如何进入该态 |
| 事件游标与断连补读 | `eventbus.DurablePublisher` + 水位线 + 订阅游标（at-least-once） | 不新增，只禁止旁路 |
| 预算预留与结算 | `scheduling.QuotaStore.Reserve/Release`（整单占用、超释放拒、凭租约回收） | 不新增，只补「无 Usage」表达 |
| 取消 vs 完成竞争 | `commitgate` 终态独占；`finalize` Cause→终态路由 | 不新增 |
| 会话总时限不因续跑重置 | `deadline`（Anchor 跨轮 + `Constraint` 三态） | 不新增 |

**四个真实缺口**：

1. 没有「执行身份」：现有回执是同步调用，没有 `ExecutionID / AttemptID / SessionID / ExternalSessionID` 的区分；
2. 回执三值**混装了生命周期与完整性**：`completed` 既可能是完整成功，也可能是截断/部分完成；
3. 不可恢复的 Harness 没有**显式声明面**，「重跑」可以冒充「续跑」；
4. 外部提交结果未知时，没有规定**谁对账、用什么键、对账前能不能重试**。

---

## 决策

### 1. 执行身份：四元组 + 同源铸造

四种 ID 各司其职，**禁止压成一个**：

| ID | 语义 | 生命周期 |
|---|---|---|
| `ExecutionID` | 一次委派（业务上的「这件事」） | 跨 Attempt 稳定 |
| `AttemptID` | 一次尝试（重试 / 接管即换代） | 单调递增，**与围栏令牌同一次原子操作铸造** |
| `SessionID` | 宿主侧会话 | 归宿主 |
| `ExternalSessionID` | Harness 侧会话 | 归 Harness，可空 |

**同源铸造是硬判据**：`AttemptID` 直接取自该次认领的 `taskboard.Fence`，`ExecutionRef.Token` 取同一枚 `Lease.Token`（跨进程形态取 `handoff.Epoch`）。调用方不得自增、不得补号。由此陈旧提交的拒收**不需要新判别器**——令牌不匹配即 `ErrLeaseLost`（delegate 层包成 `ErrStaleAttempt`）。

判据：

- 任何结果提交必须带 `(ExecutionID, AttemptID, Token)` 三元组；
- 三元组与存储当前值不一致 ⇒ 拒收，且**不产生任何终态写与副作用**；
- 拒收原因必须可分辨（stale / fenced / cancelled / unsupported / uncertain），不得笼统「失败」。

### 2. 能力：两层词表，不立第三套

- **委托能力**（能不能交给它）：`delegate.Capability` 宿主词表 + `Offer.Accept` 子集判定 + `Route` 最小能力原则。Harness 能力矩阵（StructuredOutput / Streaming / Cancellation / SessionResume / ToolExecution / UsageReporting / ArtifactOutput）是这套词表的**宿主侧投影**，不是新词表。
- **执行规格**（环境够不够）：`backend.Spec{MinIsolation, Egress, Budget}` + `backend.Capable`。隔离等级、出站档位、资源预算全部沿用，不另立「隔离等级 2.0」。
- **拒绝必须显式**：能力缺失 → `delegate.ErrUnsupported`；后端沉默 → `backend.ErrSilent`；无满足者 → `backend.ErrNoBackend`。三者都不得降级为「尽量试试」。
- **降级只能由宿主授权**：`ResumePolicy` / 网络策略等降级必须写入 Host Profile 并留痕（谁授权、降了什么、影响哪些验收项），Kernel 不提供默认降级。

### 3. 结果：三轴分离，七值只是投影

回执 `Status` 保持三值不变（它回答的是「执行方有没有尝试」）。新增三轴：

| 轴 | 取值 | 规则 |
|---|---|---|
| **Lifecycle** | `pending` / `running` / `completed` / `failed` / `timeout` / `cancelled` / `rejected` / `unsupported` | 终局态互斥；`rejected` = 执行方判定不该做（对应 `StatusRefused`），`unsupported` = 能力缺失（未执行），**两者不得合并** |
| **Completeness** | `full` / `partial` | 与 Lifecycle **正交**（2026-12-06 runtime 反馈修订）：`completed / timeout / cancelled / failed` 只要有产出都可以 `partial`；`rejected / unsupported` 是未执行、必须 `full`；`pending / running` 尚未终局不得 `partial`。`partial` **必带**缺失面（哪些字段/文件/检查未完成） |
| **Certainty** | `known` / `uncertain` | 与 Lifecycle **正交**：本地尝试可以已失败，而外部效果仍然未知 |

映射（报告层可投影为七值，但投影不是词表本体）：

| 报告词 | 本体组合 |
|---|---|
| COMPLETED | `completed + full + known` |
| PARTIAL | `completed + partial + known/uncertain`（`missing` 非空） |
| FAILED | `failed + known` |
| TIMEOUT | `timeout + known`（`deadline` 判定；跨续跑轮不重置） |
| CANCELLED | `cancelled + known`（与完成竞争由 `commitgate` 决出唯一终态） |
| UNSUPPORTED | `unsupported + known`（未执行） |
| UNCERTAIN | 任意 Lifecycle + `uncertain`——**只表示可知性，不表示完成度** |

**禁止**：把 `partial` 当 `completed + full`；把 `uncertain` 当 `failed`（那会触发一次可能重复的副作用）；把 `rejected` 当 `failed`（会让委托方去修不存在的缺陷）；把 `unsupported` 当 `rejected`（修法完全不同：补能力声明 vs 改需求）。

**报告投影的边界（2026-12-06 修订）**：`TIMEOUT / CANCELLED / FAILED` 不因 `partial` 被改写成 `PARTIAL`——完整性是正交轴，报告层应同时携带「生命周期词 + 完整性/缺失面」。把超时改写成 PARTIAL 会丢掉「为什么结束」；把 partial 说成完整成功则是失真。

> **修订触发（runtime 反馈）**：外部 Harness 被超时终止，但 stdout 已产出部分结构化结果。旧规则只能落 `timeout + full + reason`，报告会丢掉「哪些面没跑完」；强行落 `partial` 会被 `Result.Validate` 拒绝。故把 Completeness 改为与 Lifecycle 正交，硬判据「`partial` 不得判完整成功」保持不变。

### 4. 未知态：只走 `sideeffect` + `reconcile`

- 外部提交结果未知 = `sideeffect.OutcomeUncertain` 的**一个来源**，不是新状态机；
- 幂等键 = `ExecutionID + AttemptID`（跨进程可加 `ExternalSessionID`），**不得随机生成**；
- 对账前禁止换代重试（沿用 `sideeffect` 明文：遇到未知态必须先对账）；违反者返回 `ErrUncertain`，不落终态；
- 对账出口 = `reconcile` 的 Store 接缝（启动孤儿回收 + Outbox 补做），宿主实现存储，Kernel 只给判据；
- 对账结论必须**落一次终态**（经 `commitgate`）；「查到了但没写」等于没对账；
- 对账查不到 ⇒ 保持 `uncertain`，**不猜**成功或失败。

### 5. 事件：durable 唯一入口

- 外部 Harness 的执行事件必须经 `eventbus.DurablePublisher`（落库取游标→广播），**禁止旁路广播**；
- 游标 = 落库序号；断连补读沿用 `WatermarkTailStore` + 订阅游标（at-least-once，重复帧由消费侧幂等吸收）；
- 事件载荷不得携带认证信息与敏感环境变量——脱敏是宿主执行体的责任，Kernel 只定身份面（`ExecutionID/AttemptID/ExternalSessionID` 必须可关联）。

### 6. 预算与承诺边界

- 预留/结算：`scheduling.QuotaStore.Reserve/Release`（存储原子、整单占用、超释放显式拒、凭租约回收），不新建配额机制；
- 实际用量：`cost.Kind`（输入/输出 token、工具调用、墙钟、并发、金额）；
- **外部未回报 Usage**：结果标 `UsageReporting=false`，配额凭租约回收；**不补零、不写假金额**；未回报次数进 `metrics`；
- 交付语义（与 `DELIVERY-SEMANTICS` 对齐）：事件 = **at-least-once**；副作用 / 终态写 / 配额 = **at-most-once**；系统边界内 = **effectively-once**（终态写与终态事件同事务 + Outbox）；外部 Harness 本身 = **不承诺 exactly-once**（拒绝语境）。

### 7. 执行体接缝：`delegate.Executor`

内核只定「交出去一次、取消一次」：`Offer()` / `ResumePolicy()` / `Start()` / `Cancel()`。传输、进程托管、会话握手归适配器；`Start` 是同步收敛语义，异步由调用方放 goroutine，`Cancel` 仍凭同一份 `ExecutionRef` 生效。

两条实现义务：

- `Start` 入口**重新校验** `Offer().Accept(req)`：能力不足返回 `ErrUnsupported` 且零执行（路由层判过不等于执行入口不用判）；
- 结论未知返回 `CertaintyUncertain` 的正常结果，**不是 error**；error 只用于产不出回执的传输/基础设施故障。

---

## 兼容与登记面变更

| 面 | 变更 | 门禁影响 |
|---|---|---|
| `delegate`（Experimental） | 加法：`ExecutionRef`、`Lifecycle`、`Completeness`、`Certainty`、`ResumePolicy`、`Result`、`Executor`、`Sink`（终态接纳面）、`CheckAttempt`、五个哨兵；`Status`/`Receipt` 三值语义**不动** | 包注释更新；`api-lifecycle.yaml` 的 reason 追加；`docs/error-semantics.md` 登记哨兵 |
| `delegate/delegatetest`（新包） | 共享契约套件：两类参考执行体 + `Run`（7 场景）+ `RunSink`（终态接纳）+ 15 场景矩阵 | **四处登记缺一即红**：`architecture-policy.yaml`（module roots）、`api-lifecycle.yaml`（新包 + 包注释标记）、`README.md` 包表（docsync 反向核「仓里有包、README 未写」）、`docs/HOST-SURFACE.md`（可选档行）；另有 `docs/MATURITY.md` 覆盖（apilifecheck 第五条） |
| `backend` / `handoff` / `taskboard` / `sideeffect` / `reconcile` / `eventbus` / `scheduling` / `tenant` / `cost` / `deadline` / `commitgate` / `finalize` | 零 API 变更（只消费） | 不改 lifecycle 清单 |
| `docs/DELIVERY-SEMANTICS.md` | 新增两行：委派执行结果接纳（at-most-once 终态写 + effectively-once Outbox）、外部用量（如实登记不适用档位） | 已落地（2026-12-06 后续 PR）；测试同 PR 存在，否则 `semanticscheck` 红 |
| `docs/INVARIANTS.md` | **不新增类别**（判据要求七类齐全不重）：`task-ownership` 行追加「Attempt 与围栏同源」，`sideeffect-once` 行追加「`Uncertain` 不进重试」 | 已落地（2026-12-06 后续 PR）；指针不存在即红 |

## 判据与测试（`delegate/delegatetest` 场景矩阵）

共享套件必须能被 runtime **真实 import 执行**（比照 `invocationtest` / `boardtest` 的「宿主实现接进来跑」纪律），不伪造结果、不跳过。

首期（本 ADR 配套 PR）落地的 4 条：

| # | 场景 | 期望 |
|---|---|---|
| 1 | 正常完成 | `completed + full + known`；`Receipt.Validate` 通过；执行体确实被驱动 |
| 2 | 执行方拒绝 | `rejected`；**不**等于 `failed`、**不**等于 `unsupported` |
| 3 | 能力缺失 | `ErrUnsupported`，且**零执行**（`Ran` 观测面为 false） |
| 4 | 续跑声明 | 策略在词表内；`unsupported` 返回 `ErrResumeUnsupported`；声明与 `session_resume` 能力面一致 |

其余 11 条已于 2026-12-06 在 Kernel 侧 `delegate/delegatetest` 落地（`Run` 扩展 + `RunSink` + `TestScenarioMatrix`）；runtime#79 的真实消费验证与故障证据仍待补（**未落地前不得在 MATURITY 记为故障测试证据**）：

| # | 场景 | 期望 |
|---|---|---|
| 5 | 部分完成 | `completed + partial`，`Missing` 非空；报告不得判完整成功 |
| 6 | 超时 | `timeout`；超时前已有部分产出时报 `partial` + 缺失面；跨续跑轮总时限不重置（`deadline`） |
| 7 | 取消 vs 完成竞争 | 恰好一个终态（`commitgate`），另一方 `ErrLeaseLost` / 已封口 |
| 8 | 不可恢复 Harness 被要求续跑 | `ErrResumeUnsupported`；**禁止**新开 Attempt 冒充续跑 |
| 9 | 重复事件 | 订阅游标吸收，状态不二次迁移 |
| 10 | 执行器死亡后接管 | Attempt 换代；旧 Attempt 提交 ⇒ 拒收，无终态写 |
| 11 | 陈旧结果 | Fence 不匹配 ⇒ `ErrLeaseLost` / `ErrStaleAttempt`，资源无副作用 |
| 12 | 未知态 | `uncertain`；对账前重试 ⇒ `ErrUncertain`，不落终态 |
| 13 | 对账命中 | 一次终态写（`commitgate`），事件经 Outbox 补做 |
| 14 | 对账未命中 | 保持 `uncertain`，不猜、不重试 |
| 15 | 外部无 Usage | `UsageReporting=false`；配额凭租约回收；cost 无假金额；metrics 计数 +1 |

## 后果

- 宿主（runtime / Argus）必须为每次 Attempt 持有可对账的幂等键，不能再拿「超时即失败」糊过去；
- 报告层可以继续用七值展示，但**内部判定必须按三轴**——投影可以丢信息，判据不行；
- `delegate` 仍是 Experimental：本轮加法不构成 Stable 承诺；等 runtime 与 Argus 两个消费方验证后，再按 `api-compat.md` 讨论定级；
- 不新增执行包、不新增状态机、不新增队列：新增的只有「接缝判据」与「共享套件」。

## 依据

- 契约面：`delegate/delegate.go`、`delegate/execution.go`、`backend/contract.go`、`handoff/handoff.go`、`taskboard`（`Fence`/`ErrLeaseLost`）；
- 一致性：`sideeffect/sideeffect.go`（`OutcomeUncertain` / `FencedSink`）、`reconcile`（`Reconciler` / `FinalizeGuarantee`）、`commitgate`、`finalize`、`deadline`；
- 观测与账：`eventbus`（`DurablePublisher` / 水位线）、`cost`、`metrics`、`invocation`；
- 预算：`scheduling`（`QuotaStore.Reserve/Release`）、`tenant`；
- 承诺口径：`docs/DELIVERY-SEMANTICS.md`、`docs/HARNESS-BENCHMARK-20261021.md` §五；
- 下游：yi-nology/argus-service#149、goagent-runtime#79、goagent-kernel#575。