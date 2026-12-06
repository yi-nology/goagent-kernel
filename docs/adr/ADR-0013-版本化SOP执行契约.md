# ADR-0013 · 版本化 SOP 执行契约

| 项 | 内容 |
|---|---|
| **状态** | 已采纳（Accepted） |
| **日期** | 2026-12-06（issue #577，K-01） |
| **背景** | 本仓已有 `checkpoint`（RunID + Done + 依赖闭包 + 重开出口）、`statemachine`（环节状态）、`contract`（运行状态词表），但没有一套**版本化 SOP 的执行契约**：运行有身份，步骤与尝试没有；图没有不可变版本身份；五类节点（agent / external-executor / script / human-gate / sub-workflow）无法用同一契约描述；条件分支、并行汇聚、失败传播没有成文语义。结果是「同一输入 + 同一状态 ⇒ 同一下一步」只在单图、单版本、单节点类型内成立。 |
| **决策** | ① 新增契约包 **`sop`**（不实现引擎/存储）：`Definition → Version → Run → StepRun/Attempt` 四层身份；`Version` 只能由 `NewVersion` 构造，步骤按 ID 规范排序并计算内容摘要，运行状态同时绑定 `Definition` / `Version` / `Digest`——换版本（或同名版本内容变了）一律 `ErrVersionMismatch`，在跑实例必须按原版本重判。② **五类节点公共契约**：`Step{ID, Kind, DependsOn, Isolated, Inputs, Outputs, When, FailurePolicy, MaxAttempts, Executor, Sub}`；输入输出只承载**引用**（不承载内容），`When` 是引用（不内嵌 DSL），子流程引用另一份 `VersionRef`；引用即依赖。③ **确定性计划**：`BuildPlan` 把版本与运行状态投影成 `checkpoint.StepDef`，调用 `checkpoint.BuildPlanWithOptions`——依赖闭包、终态闸、Reopen/ForceRun 级联全部复用同一份判据，本包不写第二套；`Waves` 只是执行调度视图。④ **条件语义**：`ApplyConditions` 接收宿主解析出的条件判定；未选中 ⇒ 该步骤确定性跳过（计完成），上游**全部跳过**的步骤自动跳过，混依赖（另一路成功）照常执行；条件步骤缺判定 ⇒ `ErrConditionUnresolved`，无条件步骤被给判定 ⇒ `ErrUnexpectedCondition`。跳过与「已完成」在 `RunState` 里**分开记**（`Done` / `Skipped`）——把已成功的前驱当跳过会让依赖它的步骤被误跳过。⑤ **Attempt 归属**：尝试号由宿主存储按围栏口径铸造（`taskboard.Fence` / `handoff.Epoch`），本包只判严格递增与归属；`BeginAttempt` 拒绝已完成步骤（先 `Reopen`）、拒绝回退；`AcceptResult` 拒绝陈旧/重复结果；`CompleteStep` 收口并保留尝试记录，供重跑换代判据。⑥ **失败传播**：`DecideFailure` 纯函数按 `FailurePolicy` 裁决 retry / skip / abort / compensate；retry 额度用尽保守收敛为 abort，不把失败静默当跳过。⑦ **不做的**：DAG 引擎/调度器/存储（控制流力学归 `oekit/workflow`，执行与落库归宿主/runtime）；不改变 `checkpoint.BuildPlan` 零值语义；不新增第二套依赖闭包或状态词表。 |
| **后果** | ① Runtime 的 `workflow` 执行器可以消费同一份契约（版本绑定、五类节点、确定性计划、Attempt 归属），K-01 的「真实消费」有了落点；② `sop` 定级 Experimental（v0.82.0）——接缝形状会随 runtime 消费与 K-02/K-03/K-04 的接线反馈调整；③ 条件与失败语义从各宿主的解释变成同一组纯函数判据，跨宿主可复现；④ 新增包登记进 `api-lifecycle` / README 包表 / `PLANES` / `HOST-SURFACE` / policy `modules`，门禁照常；⑤ 不新增 kernel 存储契约与依赖驱动。 |
| **依据** | issue #577（K-01）；`checkpoint.BuildPlanWithOptions`（#561，Reopen/ForceRun 级联）；`contract` 状态词表；`delegate` 的 Attempt/围栏口径（ADR-0012，复用其纪律而非类型）；`oekit/workflow`（控制流力学）；本包用例：版本校验/规范化/摘要、RunState 尝试归属与重启往返、golden plan、条件跳过、失败裁决、五类节点同计划（`sop/*_test.go`，覆盖率 94.8%）。 |

> **一句话结论**：SOP 的身份、版本、节点、条件与失败传播由 `sop` 包定义成纯契约——计划复用 checkpoint 的同一份依赖闭包，版本绑定与 Attempt 归属可机械判定，执行引擎与存储仍不在内核。

---

## 为什么跳过与已完成必须在状态里分开

`checkpoint.Snapshot.Done` 只记「完成」，不记原因：条件未选中的跳过、失败策略 skip、正常执行成功都进同一个集合。对续跑判据足够（三者都不再执行），但对**条件传播**不够：

- 下游自动跳过的条件是「上游**全部跳过**」；
- 若把 `Done` 里的「正常成功」也当跳过，一个只依赖已完成根节点的分支会被误跳过（根节点是成功，不是跳过）。

故 `sop.RunState` 把 `Skipped` 与 `Done` 分开：`Skipped ⊆ Done`，下游自动跳过只认 `Skipped` 前驱。这条在 `ApplyConditions` 里有一个回归用例（历史跳过参与自动跳过、正常完成不参与），不是纸面约定。

## 为什么计划不新写依赖闭包

`checkpoint` 的 `computeSatisfied` / `topoRun` 是续跑可信边界的唯一判据；`sop.BuildPlan` 只把 `Step` 投成 `checkpoint.StepDef` 再调 `BuildPlanWithOptions`。这样：

- 重开/重跑级联、终态闸、失序异常全部与单机续跑同一份结论；
- 版本身份只影响「能不能拿这份图来判」，不影响「怎么判」；
- golden 用例钉住「同版本 + 同状态 ⇒ 逐字相同的计划」，换书写顺序（步骤/依赖/输入排序）计划不变。

## 不做什么（拒收面）

- **不**在 kernel 实现 DAG 执行引擎或调度器（`oekit/workflow` + 宿主/runtime）；
- **不**定义节点执行体、传输、存储（`Executor` 只是宿主自定标识）；
- **不**内嵌条件 DSL（`When` 是引用，解析归宿主）；
- **不**新增第二套依赖闭包/状态词表（`checkpoint` / `contract` 单源）；
- **不**把失败静默当跳过（retry 用尽收敛 abort）。