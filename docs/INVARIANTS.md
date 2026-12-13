# 执行不变量与插点矩阵

> **这是什么**：评审（2026-11-27 §3.3 问题二 / §3.4 方向一）要的「执行正确性证明体系」的**声明面单源**。
> 机制正确不代表系统正确——任务链条（创建 → 领取 → 工具执行 → 副作用提交 → 事件发布 →
> Checkpoint 保存 → 终态提交 → 终态事件）每个环节单独正确，不代表组合之后没有竞态。
> 本文档把**七类不变量**（谁在守、守得全不全）与**七个步骤间隙**（哪个插点有场景、哪个是静默空隙）
> 登记成两张可机判的表。
>
> **判据**：`make invariantcheck`（执行体 `cmd/invariantcheck`，判据本体
> `internal/invariantledger`，已接进 `make unit` 与 `make check` ⇒ CI 会跑）。
> 登记的测试指针指向不存在的测试 ⇒ 红并点名；某个间隙既无场景也无书面豁免 ⇒ 红。
>
> **关联**：issue #523（本文件的开出单）、#529（阶段总纲）、`docs/acceptance-paths.yaml`
> （真环境路径的「被执行过」证据，与本文档互补：那边管跑没跑，这边管守没守）。

updated: 2026-12-09

## 一、七类不变量登记表

每行四要素齐全：**陈述**（一句话可判）、**判定机制**（哪个包哪个函数）、**成文处**（契约在哪份文档）、
**必红判据**（登记的测试指针，`invariantcheck` 核其真实存在）、**缺口**（显式声明，没有就写「无」——
留白即红，不许「应该没问题」）。

| id | 陈述 | 判定机制 | 成文处 | 必红判据 | 缺口 |
|---|---|---|---|---|---|
| state-transition | 状态只按迁移表走；词表外状态被三态化（过程 / 终态 / 读不懂），不猜 | `statemachine.CanTransition` / `contract.ClassifyStatus`（状态词表单源） | `statemachine` 包注释；`docs/error-semantics.md`（#363 收口：checkpoint / controlplane 各自的分类器删除改调统一判定面） | `statemachine.TestLegalTransitions`<br>`statemachine.TestIllegalTransitions`<br>`statemachine.TestCanTransitionFollowsTransitionTables`<br>`statemachine.TestTerminalFollowsTransitionTable`<br>`contract.TestStatusClassifiersDoNotEnumerateKnownStates`<br>`worker/faultmatrix.TestChainStateModelDrivenTransitions` | 无——转移表已**全表机判**（#636，2026-12-09）：正用例逐条遍历两张表、负用例取派生补集（`running→interrupted` 与 `waiting_approval→cancelled` 两条曾漏边的正用例由此自动入判），判定面读表不读抄本由常驻反向验证钉住；跨机制链（租约→接管→审批→副作用提交）由显式状态模型生成迁移序列并机判覆盖率（20/20 边全探、无豁免）；所有权两阶段转移协议的交错已穷举验证（364 条序列 × 4 条不变量，指针在 task-ownership 行） |
| task-ownership | 租约期内唯一持有者；过期 / 接管后旧持有者的提交被存储端条件拒绝——拒绝不是「尽量」；委派执行的 `Attempt` 与围栏代次**同源铸造**，`CheckAttempt` 拒陈旧且零写入 | `worker.LeaseSession`（续期 + 丢失通知）、`taskboard` 租约 / 认领令牌、`ownership` Epoch（跨区域两阶段 + fence）、`delegate.CheckAttempt` | `docs/DISTRIBUTED-EVOLUTION-20261117.md` L1/L3 出口条件；`docs/SEAM-CONTRACT.md`；ADR-0012 | `taskboard/boardtest.TestConformanceOnMemoryBoard`<br>`worker.TestManagedExecutorRenewalPreventsTakeover`<br>`worker.TestManagedExecutorFencedCommitRejectsLateHolder`<br>`ownership.TestPartitionStaleOwnerCannotCommit`<br>`ownership.TestOwnershipTransferInterleavingExhaustive`<br>`delegate/delegatetest.TestFakeSinkContract` | ownership 侧无共享契约套件（boardtest / sidetest / invocationtest 都有「宿主实现接进来跑」的套件，Authority/Fencer 只有内存自测）——宿主的持久化权威实现无套件可接；两阶段协议的**交错**已有穷举验证（364 序列 × 4 不变量，#636）但宿主持久化实现的套件面仍欠 |
| sideeffect-once | 一个动作至多施加一次：幂等键 / 租约 / 栅栏是**一份状态的三个投影**；未知结果不猜、不重复施加；委派执行结果未知（`Certainty=Uncertain`）不进重试，必须先对账 | `sideeffect`（ActionKey + Fence + 结果未知态）、`sidetest` 共享契约套件、`retryplan` 三档路径（无幂等键不许猜着重试）、`delegate.Sink`（未知态禁换代） | `docs/HARNESS-BENCHMARK-20261021.md` §五（**明确不承诺 exactly-once**——上界是至多一次）；ADR-0007 执行意图；ADR-0012 | `sidetest.TestContract`<br>`sideeffect.TestSinkContract`<br>`sideeffect.TestInFlightBlocksSameKey`<br>`sideeffect.TestExpiredIntentRequiresReconcile`<br>`delegate/delegatetest.TestScenarioMatrix` | 真 PG 跨进程原子性判据随 pgstore 迁 goagent-runtime：本仓 sidetest 只跑内存替身，「Acquire 一次原子操作」这条头号硬要求在本仓**无跨进程反例**（宿主接错只在宿主侧显形） |
| checkpoint-monotonic | 快照序号单调：同序号唯一胜者、旧序号 / 旧持有者的写被闸拒绝、恢复不回退 | `checkpoint` 闸（SaveIfNewerFenced / CommitFenced）、Seq CAS | `docs/CHECKPOINT.md` 三条不变量与跨进程闸 | `checkpoint.TestSeqGateStrictlyMonotonic`<br>`checkpoint.TestSaveIfNewerFencedContract`<br>`checkpoint.TestFaultConcurrentSameSeqExactlyOneWinner`<br>`checkpoint.TestE2EResumeAfterCrashDoesNotReplay` | fence.go 自述的残余窗口（新持有者首提前，旧代仍可能命中「等于」分支）**无钉边界的用例**——有意如实登记的窗口，但窗口边界本身没人守；真存储 CAS（PG `WHERE seq < ?`）在对侧仓 |
| terminal-uniqueness | 终态只被提交一次：终态写入与终态事件同事务（Outbox 补做）；强制释放与 Worker 完成落到同一份权威任务表 | `commitgate` 终态独占闸、`finalize` Intent + Outbox、`controlplane` 权威同账（TaskSourceID 同源判定） | `docs/DISTRIBUTED-EVOLUTION-20261117.md` L2 出口条件；ADR-0007 | `commitgate.TestConcurrentTerminalCommitHasExactlyOneWinner`<br>`commitgate.TestLeaseConcurrentAcquireHasExactlyOneWinner`<br>`controlplane.TestForceReleaseVsWorkerCompleteSingleWinner`<br>`reconcile.TestFinalizeAtomicFailureNoSplit`<br>`worker/faultmatrix.TestFaultTakeoverVsLateCommitFencedSingleWinner` | faultmatrix 的**双终态提交交叉格已补**（#632：接管 × 迟到提交并发、恰好一方生效——登记进机制交叉矩阵 `TestFaultMechanismCrossMatrix`）；余下子缺口不变：不在 ROUTE-LEDGER 任何出口条件、DEPLOY-MATRIX 无 commitgate/finalize 能力行、跨进程终态独占依赖宿主 store.Claim 原子性（本仓仅 MemoryStore 自测） |
| event-recoverability | 事件不丢帧：已提交水位线（非裸 max(id)）推进；乱序 / 崩溃后恢复不丢事件、不重放已提交 | `eventbus` 水位线 + tail/outbox、`reconcile` 启动孤儿回收与 Outbox 补做 | `docs/DISTRIBUTED-EVOLUTION-20261117.md` L2 出口条件（#264 / #272） | `eventbus.TestTailerOutOfOrderCommitNotSkipped`<br>`eventbus.TestNaiveAutoIncrementFormLosesFrames`<br>`eventbus.TestOutboxWatermarkAdvancesOnlyWithCommit`<br>`reconcile.TestFinalizeOutboxNoLossNoDuplicate` | ① `PublishInTx` 判据体随 pgstore 迁出——「事件行与业务状态同事务」这条 L2 出口条件本仓**零测试**；② eventbus 6 处 50ms 缺席断言落在 wallclock 门禁的豁免形态里且不在 `ruler_classifications` ⇒ 门禁与登记面**双重看不见**（#443 同形残余） |
| multi-replica-race | 多副本同刻竞争有唯一胜者，且败者路径可观测（被拒有哨兵、有留痕）——场景级证明 | `worker/faultmatrix` 跨部署模式故障矩阵（15 场景）+ **机制交叉矩阵**（#632：接管×迟到提交 / 介入×续期 / 双介入 / 接管×SOP 失效，四对格全登记且机判）、`controlplane` 并发介入 | `docs/DISTRIBUTED-EVOLUTION-20261117.md` §场景表（controlrace / 集群类） | `worker/faultmatrix.TestFaultDeploymentMatrix`<br>`worker/faultmatrix.TestFaultMechanismCrossMatrix`<br>`checkpoint.TestFaultTwoWorkersResumeSameTask`<br>`controlplane.TestForceReleaseVsWorkerCompleteSingleWinner` | 「无双介入 / 介入 vs 续期变体」已清偿（#632，各自有具名 `TestFault*` 并登记进交叉矩阵）；余下子缺口不变：部署矩阵仍是**点名式**（人工挑高危场景，不按间隙×故障类型对账——完备性由下节插点矩阵核）＋单机制场景实现仍是 `run*` 非 `Test*` ⇒ 格级只能指到父级 `TestFaultDeploymentMatrix`（交叉矩阵的用例已是具名 `Test*`） |

## 二、插点矩阵（7 间隙 × 6 故障类型）

链条插点：**G1** 创建→领取、**G2** 领取→执行、**G3** 执行→副作用、**G4** 副作用→事件、
**G5** 事件→checkpoint、**G6** checkpoint→终态、**G7** 终态→终态事件。

格内只许三种内容：**测试指针**（`dir/TestName`，`invariantcheck` 核存在）、`—`（已判无此形态）、
`缺口`（已知没场景，行级仍须有场景或豁免兜底）。行级规则：**至少一条场景指针，或非空书面豁免**
（「—」不算理由）——这就是「零静默空隙」。

| 间隙 | F1 崩溃 | F2 双副本 | F3 响应丢失 | F4 租约过期+旧恢复 | F5 事件丢失 | F6 双终态 | 豁免/备注 |
|---|---|---|---|---|---|---|---|
| G1 创建→领取 | `reconcile.TestBootOrphanReclaimedBeforeAnchor` | `taskboard.TestConcurrentClaimExactlyOneWinner` | `controlplane.TestFaultCreateReceiptLostRetryNoDuplicate` | — | — | — | — |
| G2 领取→执行 | `worker.TestFaultClaimedWorkerDiesBeforeExecuteReclaim` | — | — | `worker.TestManagedExecutorRenewalPreventsTakeover` | — | — | 租约过期+旧恢复由 F4 列覆盖 |
| G3 执行→副作用 | `sideeffect.TestExpiredIntentRequiresReconcile` | `sideeffect.TestInFlightBlocksSameKey` | `sideeffect.TestUnknownOutcomeFailsLoudly` | `worker.TestManagedExecutorLateCheckpointRejectedAfterTakeover` | — | — | 已知偶发红的 `ptc.TestStressSubprocessKillMidRunReaps`（#465）不作判据登记——挂红的测试守不住任何东西（该测试已随 ptc 上抛 tools，kernel#658） |
| G4 副作用→事件 | `eventbus.TestDurablePublishInsertPanicIsolated` | `worker/faultmatrix.TestFaultDeploymentMatrix` | `worker/faultmatrix.TestFaultDeploymentMatrix` | — | `worker/faultmatrix.TestFaultDeploymentMatrix` | — | faultmatrix 场景 `durable-write-then-publish-failure`（F1/F5 同源：写成而发布失败） |
| G5 事件→checkpoint | `checkpoint.TestFaultResumeInterruptedBeforeSnapshot` | `worker/faultmatrix.TestFaultDeploymentMatrix`<br>`eventbus.TestTailerOutOfOrderCommitNotSkipped` | — | `worker.TestFaultLeaseExpiredOldHolderResumeBetweenEventAndCheckpoint` | `eventbus.TestOutboxWatermarkAdvancesOnlyWithCommit` | — | faultmatrix 场景 `event-out-of-order-commit`（乱序提交不丢帧） |
| G6 checkpoint→终态 | `checkpoint.TestFaultResumeInterruptedThenResumes` | `checkpoint.TestFaultTwoWorkersResumeSameTask` | `checkpoint.TestFaultSaveFailsGateRollsBackSameSeqRetryable` | `worker.TestManagedExecutorFencedCommitRejectsLateHolder` | — | `checkpoint.TestFaultConcurrentSameSeqExactlyOneWinner`<br>`commitgate.TestConcurrentTerminalCommitHasExactlyOneWinner` | — |
| G7 终态→终态事件 | `reconcile.TestFinalizeOutboxMarkFailureReplays` | `reconcile.TestFinalizeAtomicFailureNoSplit` | — | — | `reconcile.TestFinalizeOutboxNoLossNoDuplicate` | `controlplane.TestForceReleaseVsWorkerCompleteSingleWinner` | — |

## 三、三个插点用例的补测记录（2026-11-28 清偿）

首批矩阵缺口三条已全部补为 `TestFault*` 用例（fault-injection 层执行，注入时钟、
零墙钟尺子、defer 收尾），指针已落上表：

1. **G1/F3 创建回执丢失** → `controlplane.TestFaultCreateReceiptLostRetryNoDuplicate`：
   首次 SeedRun 落库（回执丢失）⇒ 重试同 run 报 `ErrAlreadyExists`、换 run 同任务也拒
   ⇒ 板上恰好一行、被拒重试不留半截 run、原任务仍可领。
   （查证记录：taskboard 契约无创建入口——任务拓扑是宿主资产，`coord/board.go` 的
   `Seed` 是套件接缝非生产 API ⇒ 用例落在内核内真实带重复判定的 `controlplane.MemStore.SeedRun`。）
2. **G2/F1 死在领取后、执行前** → `worker.TestFaultClaimedWorkerDiesBeforeExecuteReclaim`：
   A 领取后零续期，注入时钟推过 TTL ⇒ 过期窗口内与被接管后 A 的 Complete/Renew 一律
   `ErrLeaseLost` 且任务原状不动；B 重新可领（代次严格递增）凭自己令牌恰好一次收场。
3. **G5/F4 租约过期 + 旧恢复插在事件与 checkpoint 之间** →
   `worker.TestFaultLeaseExpiredOldHolderResumeBetweenEventAndCheckpoint`：
   A 施加（事件已发布）后卡在快照提交入口 ⇒ 推钟过期 ⇒ B 接管完整收场（快照代次 2 落库）
   ⇒ 放行 A ⇒ A 迟到快照被 `ErrStaleFence` 拒、序号不回退、跨执行器施加恰好 1 次（事件不重放）。

## 四、判据边界（如实登记）

- `invariantcheck` 判得了「**登记的测试存在**」，判不了「它真的在 CI 跑 / 没被 t.Skip」——后者由
  `make unit`（全量 `go test ./...`）与 fault-injection 分层口径兑底；被 Skip 的测试守不住东西，
  由测试质量面（review、#465 这类偶发红单）管。
- 七类不变量与七个间隙的 **id 集合硬编码在判据里**（`internal/invariantledger` 的
  `RequiredInvariants` / `RequiredGaps`）：验收口径本体不能从登记面删行——从清单里删掉一行就变绿
  的门禁守不住任何东西。新增第八类 ⇒ 改判据代码（code review 可见）+ 本文档补行。
- 本文档是**声明面**；「真环境跑过没跑过」的证据在 `docs/acceptance-paths.yaml`，两份登记面各管一事，
  不互判。
