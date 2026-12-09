# 机制成熟度盘点（MATURITY）

> **这是什么**：评审（2026-11-27 §3.3 问题一 / §3.4 方向三「机制成熟度管理」）要求的
> **Experimental 全量盘点面**——不是所有包都该同时进 Stable；「维持演进」不能变成
> 「永远没人盘」。本文档回答两个问题：**每个 Experimental 包现在处于什么成熟度阶段、
> 依据是什么**；**晋级要拿什么证据**。
>
> **判据**：`make apilifecheck` 第五类判据（执行体 `cmd/apilifecheck/maturity.go`）：
> 盘点行 ↔ 清单 Experimental 集合**双向覆盖**、五分类值域、依据非空；标「晋级候选」
> 的行**三维证据**（breaking 窗口 / 宿主接入 / 故障测试）缺一格即红。
>
> **与相邻登记面的分工**：`api-lifecycle.yaml` 管**稳定性等级**（改了算不算 breaking）；
> 本文档管**演进阶段**（离 Stable 还差什么、还该不该活着）。等级由清单定，阶段在
> 这里盘；晋级动作发生在清单，前提先落在这里。

updated: 2026-12-09

## 一、晋级三维判据（Experimental → Stable）

2026-11-28 起从「一个 minor 无 breaking」一维升为三维（全文见 `docs/api-compat.md`）：

| 维度 | 要求 | 为什么 |
|---|---|---|
| ① 无 breaking 窗口 | 一个 minor 版本内无 breaking，判定语义有配套契约套件或负对照 | 稳定承诺的本体 |
| ② 真实宿主接入证据 | 有宿主（goagent-runtime 或下游）在真实装配里 import 并跑通过 | 「有套件」≠「有宿主在用」——没人接过的 Stable 是纸面 Stable |
| ③ 真实故障测试证据 | 有 fault-injection / faultmatrix / acceptance-path 指针覆盖其关键判据 | 「没红过」≠「红过给你看」——没被故障打过的判据不知道守不守得住 |

机器可判半边：晋级候选行的三格证据非空（`apilifecheck` 判）；三维的**内容真伪**
归 review（门禁判「填了没有」，不判「填得对不对」——与本仓全部登记面同一边界）。

## 二、五分类定义

| 分类 | 含义 | 处置去向 |
|---|---|---|
| **晋级候选** | 三维证据齐，下一版可显式晋级 | 晋级时撤盘点行（行与级别同生命周期） |
| **维持演进** | 机制还在动（近期有 breaking 或判据面未定型），或门禁件/套件按设计不晋级 | 每个 minor 版本边界复盘 |
| **待合并** | 与仓内另一包高度重叠，该合 | 开合并单，合并后撤行 |
| **待降级** | 三问命中「只在特定调用顺序下有意义」，应降 `internal/` 或并入调用方 | 开降级单（破坏性 minor），处置后撤行 |
| **待废弃** | 无消费方、无宿主价值、或已被上游替代 | 开废弃单（Deprecated → 删除路径） |

**调用顺序依赖三问**（待降级的判定口径，评审 §3.3 问题一原文）：

1. 单独 import 能否构成可观察的输入→输出行为？
2. 它的导出面是否只被某个特定调用方按固定顺序驱动？
3. 宿主直接用它是否必然搭配另一个包的前置装配？

三问命中 ≠ 自动降级——命中后逐个给处置（降级 / 并入 / **书面保留**），保留必须
写理由；处置结论落盘点表「依据」格，零悬空。

## 三、盘点表（Experimental 全量，五分类）

每行六列；「breaking 窗口 / 宿主接入 / 故障测试」三格只有晋级候选必填（其余填 `—`），
「依据」全行必填（没有依据的分类无从复核）。

| pkg | 分类 | breaking 窗口 | 宿主接入 | 故障测试 | 依据 |
|---|---|---|---|---|---|
| trajectory | 维持演进 | — | — | — | 轮次模型明文未冻结、投影字段随上游事件流扩充（11-24 仍在改） |
| ptc | 维持演进 | 两轮 BREAKING 落本包（v0.31/v0.33 缺省即拒绝、内存上限） | — | SIGKILL/OOM 注入、预算耗尽回收（非 TestFault 名但为真注入） | 71 条提交高频仍在动，VM 编排面未定型 |
| egress | 待废弃 | — | — | — | 声明面与兑现判据已下沉上游 `oagentkit/guardx/sandbox` v0.31.0（guardx#233/#234，`EgressSpec`/`EgressStrength`/`EgressVerifier`），本包已转为纯类型/常量别名 Deprecated 兼容门面（受 `facades` 门禁约束），仓内消费方 `gatecheck`/`preset`/`ptc` 已直连上游，零下游生产引用，计划下一 minor 拆除 |
| gatecheck | 维持演进 | — | — | — | 审批×沙箱联合口径随上游两层各自演进，未定型 |
| preset | 维持演进 | — | — | — | 档位×审批×出口三件其一未冻结，组合面随动 |
| hookengine | 维持演进 | — | — | — | 传输形态上游分叉未收敛，匹配语义可能随调 |
| delegate | 维持演进 | — | — | — | ACP 线格式与能力语义仍在动，契约随上游；2026-12-06 加法补执行身份/结果三轴（ADR-0012），三值回执语义不变 |
| delegate/delegatetest | 维持演进 | — | — | — | 套件（ADR-0012 / #575）：15 场景矩阵已全部落地（Executor 7 + Sink 终态接纳），6 条 Sink 变异实现（sink_mutation_test.go）+ 4 类 Executor 坏实现做反向验证；runtime#79 的真实消费验证与故障证据仍待补——未落地前不记为故障测试证据；接入指针统一落点 docs/contract-adoption.yaml（#635，本套件当前零宿主指针） |
| sop | 维持演进 | — | — | — | 版本化 SOP 契约刚立（v0.83.0 / ADR-0013 + ADR-0017 / #577 #579）：身份/版本/节点/条件/失败判据 + 产物摘要失效/审批绑定/重跑授权已成文并有 golden 与负向用例；runtime 真实消费与第二个宿主的反馈未到，接缝形状会随 K-04 接线调整 |
| artifact | 维持演进 | — | — | — | K-04 完整性契约刚落（#580）；存储 SPI 在 runtime，K-01（StepRun/Attempt）/K-03（失效传播）还会调整生产者身份与陈旧判定 |
| artifact/artifacttest | 维持演进 | — | — | — | 套件（K-04 / #580）：摘要不符 / 未知引用 fail-closed；runtime Artifact Store 的真实消费待接；接入指针统一落点 docs/contract-adoption.yaml（#635，本套件当前零宿主指针） |
| runner | 维持演进 | — | — | TestFaultRunnerStaleEpochRejectedAfterTransfer + TestFaultRunnerUnknownHeartbeatAndEffectsForceReconcile + faultmatrix 分区格 runner-transfer-observation-*（#633） | K-05 能力声明/匹配首切片（#581）；执行权转移判据面已齐（六步判据 + 观测生产判定 `JudgeHeartbeatProbes`/`JudgeHeartbeatLease`/`JudgeEffects`，#633）+ faultmatrix 分区退化格；「对账链」（宿主侧的探测/对账采集面）未落地——宿主按判定面出结论词，Runtime 远程消费未接，语义还会随 K-01 身份面调整 |
| runner/runnertest | 维持演进 | — | — | — | 选择器共享套件（K-05）+ 观测生产契约套件（RunObservation，#633：10 场景 + 恒 alive / 恒 none / 误报 expired 三变异）；只判语义不提供实现，随 runner 契约演进 |
| worktree | 维持演进 | — | — | — | 冲突判据刚落，挂载/隔离的宿主侧语义未补全 |
| metrics | 维持演进 | — | — | — | 五类运营量口径刚立（名称/维度随看板增补）；零 Go 消费方但 USAGE 有埋点教学——最接近待废弃者，复盘时重点看 |
| cost | 维持演进 | — | — | — | 刚立包（11-13），事件种类与维度是开放键未收口；有 tenant 生产消费方 |
| tenant | 维持演进 | — | runtime 真实 import | TestFaultNegativeQuotaLimitNeverGrantsHeadroom（坏声明 fail-closed）+ 声明源故障上抛用例 | 存储键/领取条件仍在扩面（11-16 改过键面）；故障路径已有负配额与声明源两类注入 |
| controlplane | 维持演进 | — | runtime 真实 import | TestFaultCreateReceiptLostRetryNoDuplicate + brokenAuditor 故障替身 | 宿主+故障证据俱强（最接近晋级），但 11-22/28 仍在改权威原子接缝与绑定面——接口未定型 |
| archcheck | 维持演进 | — | — | — | 门禁执行体：规则随 policy 增删（55 条提交），判据面天生开放不晋级 |
| internal/ledgerstatus | 维持演进 | — | — | — | 内部件（Go 可见性挡外），随台账门禁演进 |
| internal/acceptancepath | 维持演进 | — | — | — | 内部件，验收路径门禁专用 |
| internal/routeledger | 维持演进 | — | — | — | 内部件，路线对账门禁专用 |
| internal/invariantledger | 维持演进 | — | — | — | 内部件，#523 对账门禁专用（11-28 立包） |
| internal/hostsurface | 维持演进 | — | — | — | 内部件，#524 接入面门禁专用（11-28 立包） |
| internal/racejudge | 维持演进 | — | — | — | 内部件，#666 四份同形并发判据的共享骨架（12-09 立包） |
| backend | 维持演进 | — | runtime 真实 import | TestFaultSilentBudgetCannotWinOnWeakestIsolation（沉默预算不得被最弱档选中）+ 基础设施故障与作业失败分层用例 | 执行后端契约刚立，Docker/K8s 接入形态待真实引擎磨合；故障路径已有选路与失败分层两类注入 |
| handoff | 维持演进 | — | — | TestFaultExpiredTicketLateTakeAndReplyRejected（#631：过期单三形态 + 代次递增） | 四问契约草案刚落，跨进程存储形态未定；TTL 过期边界已有机判面 |
| ownership | 维持演进 | — | — | TestFaultCandidateEpochCommitRejectedBeforeConfirm + TestOwnershipTransferInterleavingExhaustive（#636）+ ownership/ownershiptest 契约套件接 MemoryAuthority（#631） | 单提交新件（11-17）；换代边界与交错已有机判面（#636/#631），落库形态与真实多区域接入未验证 |
| ownership/ownershiptest | 维持演进 | — | 本仓 MemoryAuthority（`ownership.TestAuthorityContractOnMemoryAuthority`） | — | 所有权权威共享契约套件（v0.91.0 / #631）：11 场景 + 接入契约段；下游持久化权威首接入后补三维证据 |
| eval | 维持演进 | — | — | — | 录制/重放判项词表开放未收；零消费方，叠在 trajectory 之上非重叠 |
| coord | 维持演进 | — | runtime 真实 import | TestFaultMalformedRecordIsRejected + TestFaultConcurrentTxnInfraErrorIsNotLoser（+ 坏实现 CAS 判据 ConcurrentTxnRedOnBrokenBackend） | Backend 三原语形状待 Redis/etcd 真实接入反馈；故障路径已有存储损坏 / infra 错误 / 非原子实现三类注入 |
| worker | 维持演进 | 窗口内无接口 breaking（近期 30 条为缺陷修复与测试补齐） | runtime 必接 import（HOST-SURFACE 必须接） | 全仓最厚：faultmatrix 14 类 + TestFaultClaimedWorkerDies + TestFaultLeaseExpired | 三维客观证据全仓最齐，但本包 reason 自述「Registry 接口与 Loop 六段边界还要随宿主反馈调整」= 判据面未定型——边界收敛后**首批转晋级候选** |
| scheduling | 维持演进 | — | — | — | v0.43.0 唯一编译期 breaking 就在此包（QuotaStore 扩三方法），刚 breaking 即晋级不成立 |
| dispatch | 维持演进 | — | — | — | 三档词表与改派环刻度未定型；与上游 agent/dispatch 是分工非重叠 |
| reconcile | 维持演进 | — | — | TestFinalizeOutboxNoLossNoDuplicate + boot 孤儿回收族（INVARIANTS 指针） | 适配器未接线、三阈值未定型；故障/不变量证据真实 |
| deadline | 维持演进 | — | — | — | **书面保留（三问 C2）**：包内两半——墙钟锚点机制宿主直用（finalize 完全不碰）、Route 单源被 finalize 只做投影（#355，route_cross_test 钉一致非双表）；`import_test.go` 已把「至少一个非测试 import」钉成机器判据；USAGE §3.32 已补（2026-12-06） |
| finalize | 维持演进 | — | — | — | 链顶收尾入口，宿主直接调用（4 测试独立可观察），仓内无消费方属预期；接缝形状待首个宿主打磨；与 deadline 是投影关系非重叠 |
| steer | 维持演进 | — | — | — | **书面保留（三问 C3）**：唯一仓内方 deadline 只读 `ErrSteered` 哨兵（不驱动导出面），五件套由宿主驱动；`finalize → deadline → steer` 单向依赖是 policy 明文；USAGE §3.19 已补（非降级理由） |
| raceprobe | 维持演进 | — | — | — | **书面保留（三问 C5）+ 口径已消解**：纯函数判定层留公开路径是为跨仓复用（Go internal 会挡外仓 import）——HOST-SURFACE 已同步改「可选」，两份文档不再打架 |

<!-- 三问审计已裁决（见 §四 C1–C5，五项全部书面保留）；本注释保留审计前的疑点
     清单作为历史，不再是待办。 -->

## 四、调用顺序依赖三问审计处置记录（2026-11-28）

45 个公开包实审（internal/* 五件按内部件口径免审），**严格三问全中（Q1 难 + Q2 单一 + Q3 必配）= 0 个包**——本仓是宿主面内核库，22 个包仓内生产消费方为 0（消费方在宿主侧），「仓内单一消费方」本身不构成降级理由。Q2/Q3 组合命中的 5 项全部**书面保留**（依据落盘点表「依据」格）：

| 项 | 命中 | 保留理由（摘要） |
|---|---|---|
| C1 cost | 仓内唯一消费方 tenant | 口径面主场景是宿主出账单/配额，降 internal 会堵死宿主直接记账；USAGE §3.20 已补 |
| C2 deadline | Route 半边只被 finalize 投影 | 两半分治：墙钟锚点宿主直用 + Route 单源投影（#355）；机器判据已钉非测试消费方 |
| C3 steer | 唯一仓内方只读哨兵 | 五件套由宿主驱动；依赖方向 policy 明文；USAGE §3.19 已补 |
| C4 handoff | USAGE §3.21 已补 | 契约 + LocalDesk 参考实现独立可跑，宿主跨进程交接直连面 |
| C5 raceprobe | 唯一消费方是自家 cmd | **口径冲突已消解**：HOST-SURFACE 内部件 → 可选（与 api-lifecycle「跨仓复用」对齐，与 archcheck 同物种） |

**反例锚点**（不算调用顺序依赖）：`taskboard/boardtest` / `sidetest` / `invocation/invocationtest`
是宿主要接的契约套件——套件被固定顺序调用恰恰是它的工作方式。

**教学面欠账（2026-12-08 归零）**：`steer` / `cost` / `handoff` / `eval` /
`reconcile` / `finalize` / `metrics` 七包已于 issue #549 补清；`backend` /
`controlplane` / `invocation` / `tenant` / `worker` / `coord` / `deadline`
七包于 2026-12-06 补齐（USAGE §3.26–§3.32）；2026-12-08 复勘新检出的 `sop` /
`worktree` 两包亦已补齐（USAGE §3.36–§3.37）。按现登记口径（README/USAGE
代码块的 kernel import 去重，46 条），goagent-runtime 真用的 19 个 kernel import
在 USAGE 全部有接入节 / import（19/19，与 `docs/HOST-SURFACE.md` 口径对齐）——
**教学面欠账清单归零**；新包新增宿主面时按同一条纪律随包补节。

**待合并观察（不转分类）**：internal/* 五件结构同构（登记面解析 + 纯判据 + cmd），
但归并会耦合五个门禁的演进节奏（改一个门禁的形状连坐四个）——本轮判「维持演进 +
观察在案」；若门禁件继续增殖，启动归并复盘。

## 五、复盘节奏与判据边界

- **复盘节奏**：分类为「维持演进」的包在**每个 minor 版本边界**复盘一次（发版
  prewrite 时顺手过一遍表）；晋级 / 合并 / 降级 / 废弃任一处置发生 ⇒ 同步改表
  （改清单不改表 = apilifecheck 当场红：行与级别同生命周期）。
- **判据边界（如实登记）**：机器判「覆盖 / 值域 / 依据非空 / 晋级三格非空」，判不了
  「依据写得对不对」「三维证据真伪」——那归 review 与证据本身（故障测试指针在
  `docs/INVARIANTS.md` / faultmatrix，宿主接入指针在 `docs/HOST-SURFACE.md` 地面真相节）。

## 六、1.0 收口台账（v1.0 冻结集的前置台账，issue #630）

盘点表（§三）回答「现在处于什么状态」；本台账回答「**1.0 时怎么收口**」——
逐 Experimental 包登记处置决定，复用五分类与三维判据，不新造口径：
处置 = 晋级 ⇒ 三维证据格必须非空（缺证据 = 愿望不是收口）；其余处置 ⇒ 理由必须非空
（明文留也要把「1.0 后升级风险自负」说清楚）。台账与盘点表双向一致由 `make apilifecheck` 机判
（处置值域外红、漏行红、台账说晋级而盘点说维持 = 两份登记面打架红）；打 v1.x tag 的 CI run
经 `make unit` 必然过这道闸——冻结入口门禁不需要独立的版本触发器。

当前收口结论（2026-12-09 首录）：**今天没有一包够格「晋级」**——三维证据与接口定型同时满足的包一个都没有；
最接近的两包（worker / controlplane）卡在接口定型这一格，边界收敛后按台账流程改晋级行并补证据。

| pkg | 1.0 处置 | 三维证据或理由 | 目标版本 | 负责判据 | 状态 |
|---|---|---|---|---|---|
| sop | 明文留 | 版本化 SOP 契约刚落（v0.83 / ADR-0013+0017）；runtime 真实消费与第二宿主反馈未到，接缝形状会随 K-04 接线调整 | 1.0 | apilifecheck | open |
| artifact | 明文留 | K-04 完整性契约刚落（#580）；存储 SPI 在 runtime，K-01/K-03 还会调整生产者身份与陈旧判定 | 1.0 | apilifecheck | open |
| artifact/artifacttest | 明文留 | 套件零宿主指针（contract-adoption 登记面先行）；随 artifact 契约演进 | 1.0 | apilifecheck | open |
| runner | 明文留 | 判据面已齐（六步判据 + 观测生产判定 #633）但 Runtime 远程消费未接；K-01 身份面还会调整语义 | 1.0 | apilifecheck | open |
| runner/runnertest | 明文留 | 选择器 + 观测契约随 runner 契约演进；观测生产侧零下游宿主 | 1.0 | apilifecheck | open |
| trajectory | 明文留 | 轮次模型明文未冻结、投影字段随上游事件流扩充（11-24 仍在改） | 1.0 | apilifecheck | open |
| ptc | 明文留 | 71 条提交高频仍在动，VM 编排面未定型 | 1.0 | apilifecheck | open |
| egress | 待废弃 | 声明面与兑现判据已下沉上游 guardx/sandbox v0.31.0，本包已转纯别名 Deprecated 门面（盘点表同分类）；计划下一 minor 拆除 | v0.92.0 | apilifecheck | open |
| gatecheck | 明文留 | 审批×沙箱联合口径随上游两层各自演进，未定型 | 1.0 | apilifecheck | open |
| preset | 明文留 | 档位×审批×出口三件其一未冻结，组合面随动 | 1.0 | apilifecheck | open |
| hookengine | 明文留 | 传输形态上游分叉未收敛，匹配语义可能随调 | 1.0 | apilifecheck | open |
| delegate | 明文留 | ACP 线格式与能力语义随上游；执行身份/结果三轴刚补（ADR-0012） | 1.0 | apilifecheck | open |
| delegate/delegatetest | 明文留 | 15 场景矩阵已落地但零宿主指针（runtime#79 真实消费待接） | 1.0 | apilifecheck | open |
| worktree | 明文留 | 冲突判据刚落，挂载/隔离的宿主侧语义未补全 | 1.0 | apilifecheck | open |
| metrics | 明文留 | 五类运营量口径刚立、零 Go 消费方（复盘时重点看，可能转待废弃） | 1.0 | apilifecheck | open |
| cost | 明文留 | 刚立包，事件种类与维度是开放键未收口；有 tenant 生产消费方 | 1.0 | apilifecheck | open |
| tenant | 明文留 | 存储键/领取条件仍在扩面（11-16 改过键面） | 1.0 | apilifecheck | open |
| controlplane | 明文留 | 宿主+故障证据俱强（盘点表：最接近晋级）但权威原子接缝与绑定面仍在改——接口未定型 | 1.0 | apilifecheck | open |
| archcheck | 明文留 | 门禁执行体：规则随 policy 增删，判据面天生开放不晋级 | 1.0 | apilifecheck | open |
| internal/ledgerstatus | 明文留 | 内部件（Go 可见性挡外），随台账门禁演进 | 1.0 | apilifecheck | open |
| internal/acceptancepath | 明文留 | 内部件，验收路径门禁专用 | 1.0 | apilifecheck | open |
| internal/routeledger | 明文留 | 内部件，路线对账门禁专用 | 1.0 | apilifecheck | open |
| internal/invariantledger | 明文留 | 内部件，#523 对账门禁专用 | 1.0 | apilifecheck | open |
| internal/hostsurface | 明文留 | 内部件，#524/#635 接入面与接入指针门禁专用 | 1.0 | apilifecheck | open |
| internal/racejudge | 明文留 | 内部件，#666 并发判据共享骨架（Go 可见性挡外） | 1.0 | apilifecheck | open |
| backend | 明文留 | 执行后端契约刚立，Docker/K8s 接入形态待真实引擎磨合 | 1.0 | apilifecheck | open |
| handoff | 明文留 | 四问契约草案刚落，跨进程存储形态未定；TTL 过期边界已机判（#631） | 1.0 | apilifecheck | open |
| ownership | 明文留 | 契约套件与协议穷举已立（#631/#636），共享权威落库形态与真实多区域接入未验证 | 1.0 | apilifecheck | open |
| ownership/ownershiptest | 明文留 | 套件随 ownership 契约演进；下游持久化权威首接入待 | 1.0 | apilifecheck | open |
| eval | 明文留 | 录制/重放判项词表开放未收、零消费方 | 1.0 | apilifecheck | open |
| coord | 明文留 | Backend 三原语形状待 Redis/etcd 真实接入反馈 | 1.0 | apilifecheck | open |
| worker | 明文留 | 三维客观证据全仓最齐，但 Registry/Loop 六段边界未收敛（盘点表：边界收敛后首批转晋级候选——届时本台账改晋级行并补三维证据格） | 1.0 | apilifecheck | open |
| scheduling | 明文留 | v0.43.0 唯一编译期 breaking 在此包，刚 breaking 即晋级不成立；基准与公平性上界已立（#634） | 1.0 | apilifecheck | open |
| dispatch | 明文留 | 三档词表与改派环刻度未定型；与上游 agent/dispatch 是分工非重叠 | 1.0 | apilifecheck | open |
| deadline | 明文留 | 书面保留（三问 C2）：墙钟锚点机制宿主直用、Route 单源被 finalize 只做投影（#355）；判据面开放 | 1.0 | apilifecheck | open |
| reconcile | 明文留 | 适配器未接线、三阈值未定型；故障/不变量证据真实 | 1.0 | apilifecheck | open |
| finalize | 明文留 | 链顶收尾入口宿主直接调用；接缝形状待首个宿主打磨 | 1.0 | apilifecheck | open |
| steer | 明文留 | 书面保留（三问 C3）：五件套由宿主驱动，唯一仓内方 deadline 只读 ErrSteered 哨兵 | 1.0 | apilifecheck | open |
| raceprobe | 明文留 | 书面保留（三问 C5）：纯函数判定层留公开路径为跨仓复用；判定面随 race 门禁口径演进会增删 | 1.0 | apilifecheck | open |
