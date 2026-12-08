# 性能基线（2026-11-13，issue #101）

> 「数字要有主」纪律在性能面的落法：基线数字随本文入库，**数据规模与机器口径
> 写在同一张表里**——没有口径的数字不可比，不可比的数字不如没有。
>
> 本文回答三个问题：基线是在什么条件下测的；怎么看复跑结果（哪个数是判据、
> 哪个数是参照）；判据层退化时从哪一眼先看起。

## 机器口径

| 项 | 值 |
|---|---|
| 日期 | 2026-11-13 |
| 机器 | Apple M6（darwin/arm64），GOMAXPROCS=12 |
| 工具链 | go 1.27.4 |
| 构建口径 | `CGO_ENABLED=0`（Makefile GOENV 同款），`GOWORK=off` |
| 跑法 | `go test -run '^$' -bench 'BenchmarkPTCRun(InProcess|Compiled)\|BenchmarkGuardSet\|BenchmarkCheckpoint\|BenchmarkTaskBoard\|BenchmarkSideEffect\|BenchmarkFairPicker\|BenchmarkQuotaStore' -benchmem -count=1 ./ptc/ ./guardset/ ./checkpoint/ ./taskboard/ ./sideeffect/ ./scheduling/`（= `make bench`） |

复跑入口：**`make bench`**。它是独立目标，**不在 `make check` 里**——基线是
记录与量级参照，不是每次 PR 都要真跑的提交前门禁（见 issue #101 验收）。

## 机器可读登记块（issue #483）

本文件是验收路径 `bench-baseline` 的**证据**（结论存档随判据体留在内核仓）。
下面三行是门禁认的唯一证据形态：

```text
acceptance-path-id: bench-baseline
acceptance-path-ran-at: 2026-11-13
acceptance-path-conclusion: pass
```

字段行的值必须与登记面（`docs/acceptance-paths.yaml`）逐字一致 ⇒ 复制别的路径的结论、
或改了结论却没改登记面，门禁当场判红。

## 怎么读：allocs/op 是判据，ns/op 是参照

- **allocs/op 是主判据**：分配次数由代码结构决定，跨机器可比、不随负载抖动。
  同规模下 allocs/op 上涨 = 判据链多了拷贝 / 装箱 / 分配，**先看这一列**。
- **ns/op 是量级参照**：同一台机器上 ±30% 内的波动视为噪声（CPU 频移 /
  后台负载都会进来）；跨机器比较 ns/op 没有意义。真要判「是不是慢了」，
  用 `-count=10` + `benchstat` 对比两份分布，不要拿单次数字下结论。
- B/op 随数据规模线性，只在同规模下可比。

## 基线表

### PTC 主体（进程内 goja：VM 起停 + 程序执行 + 判定环逐调用过闸）

规模：程序内循环调用绑定 calls 次，绑定返回固定 4 字节；`Stages` 挂恒放行判定环
（判定环成本含在基线里——它是主体路径的一部分）。

| 基准 | 规模 | ns/op | B/op | allocs/op |
|---|---|---:|---:|---:|
| `BenchmarkPTCRunInProcess/calls=1` | 1 次绑定调用 | 38,542 | 57,082 | 757 |
| `BenchmarkPTCRunInProcess/calls=10` | 10 次 | 82,414 | 94,243 | 1,329 |
| `BenchmarkPTCRunInProcess/calls=50` | 50 次（缺省 MaxCalls 上限） | 212,675 | 257,495 | 3,851 |
| `BenchmarkPTCRunCompiled/calls=1` | 同上，编译一次（issue #553） | 22,473 | 48,425 | 628 |
| `BenchmarkPTCRunCompiled/calls=10` | 同上，编译一次 | 42,153 | 85,591 | 1,200 |
| `BenchmarkPTCRunCompiled/calls=50` | 同上，编译一次 | 112,611 | 248,813 | 3,722 |

量级结论：VM 构造占大头（calls=1 与 calls=10 差值远小于线性），每次绑定调用的
边际成本 ~3µs。子进程路径的往返延迟另有基线（`ptc/subprocess_bench_test.go`）。

> **编译句柄记档（issue #553，2026-11-28 随录）**：`RunCompiled`（`ptc.Compile`
> 一次、执行 N 次）三形态稳定省 **129 allocs / ~8.6KB**——即每次执行的
> parse/compile 成本（剖析里占 ~15–21% 分配）。同程序重跑的宿主走句柄入口；
> `Run`（每次现编译）保持不变，源码路径 allocs 与基线**逐格持平**（757/1,329/3,851，
> 零回退）。VM 隔离语义不变：每次执行仍建全新 VM（池化会开原型污染跨 run
> 泄漏面，刻意不做）。Compiled 行的 ns 取 -count=3 中位（本机 ns 抖动 ±30%+，
> allocs/B 为准绳）；InProcess 三行保留首录值（allocs 无变化不强制刷新）。

### GuardSet（判定环守卫求值）

规模：8 守卫，Rank 递增，判定函数立即返回。

| 基准 | 规模 | ns/op | B/op | allocs/op |
|---|---|---:|---:|---:|
| `BenchmarkGuardSetEvaluateAllow` | 8 守卫全放行 | 68.8 | 0 | 0 |
| `BenchmarkGuardSetEvaluateDeny` | 8 守卫一票拒绝 | 64.7 | 48 | 1 |
| `BenchmarkGuardSetNew` | 8 守卫构造 | 140.7 | 280 | 2 |

量级结论：热路径（每次工具调用过闸）零分配；拒绝形态多一次 Denials 切片分配。
Evaluate 每守卫 ~8ns，装配几十条守卫仍是亚微秒级。

### Checkpoint（进度快照提交链）

规模：Snapshot.Done 装 100 个步骤 ID（Clone 深拷贝随规模线性）；RunID 固定、
Seq 逐次递增。

| 基准 | 规模 | ns/op | B/op | allocs/op |
|---|---|---:|---:|---:|
| `BenchmarkCheckpointSeqGateAccept` | 闸判定（纯内存） | 29.2 | 0 | 0 |
| `BenchmarkCheckpointCommit` | Committer.Commit（闸 + 最小内存存储） | 238.6 | 1,792 | 1 |

量级结论：Commit 的 1,792 B/op 主体是 Snapshot.Clone 的深拷贝（100 步）——
每完成一个步骤落一次快照的粒度约定下，这是宿主应知的写放大下限；
换真实存储后 IO 成本另算（不进本基线）。

> **写放大构成记档（issue #554）**：这 1.8KB 是**保留引用型 store 的防御拷贝**
> （内存表/延迟序列化持有快照别名时的契约税）。**同步消费型 store**（Save 内
> 序列化即弃）按契约**无需拷贝**——其对应成本是 marshaling 本身，不叠加这份
> 拷贝。分界与三改写面（元素/追加/map）见 `checkpoint.go` Clone 文档，
> 边界用例 `store_contract_test.go`（同步消费免拷贝成立 + 保留引用不拷贝会烂
> 的反证）。Clone 本体是深拷贝最优形（1 alloc），无代码可省——省在选对形态。

### TaskBoard（任务图校验 Check，纯函数）

规模：200 任务。一般形态每任务依赖 0..3 个更早任务（约 1/3 终态、1/3 失败）；
链形态串成一条链（环检测每次走到底，最坏形态之一）。多租户形态 100 租户 ×
100 任务（租户内单链），量的是「按租户分别环检」的 scratch 成本。

| 基准 | 规模 | ns/op | B/op | allocs/op |
|---|---|---:|---:|---:|
| `BenchmarkTaskBoardCheck` | 200 任务 DAG（0..3 依赖） | 33,885 | 19,488 | 17 |
| `BenchmarkTaskBoardCheckChain` | 200 任务单链 | 20,722 | 18,336 | 17 |
| `BenchmarkTaskBoardCheckMultiTenant` | 100 租户 × 100 任务（租户内单链） | 1,617,795 | 1,149,740 | 1,244 |

量级结论：派发前的图校验是 O(V+E) 级，万级任务仍毫秒内；索引驻留 +
CSR 邻接（issue #548）之后判据链自身接近零分配，剩余 ~17 次是身份索引
map 增长与环检测的扁平数组——分配不再是本路径的量级项。

多租户形态的剩余分配是**结构性**的：身份索引 map（10,000 条）与逐租户
CSR 图（`indeg`/`head`/`to`/`cursor`/`queue`，每一个都要按该租户的图开
尺寸）——它们随任务数与租户数线性增长，不是可以无脑复用的 scratch
（复用 `to` 需要跨租户保留最大边集，收益 ~0.4MB 而复杂度和越界风险更高）。

> **数字变迁记档（演进纪律第 2 条，别让基线无声过期）**：
>
> - 首录（2026-11-13）：671 / 409 allocs（DAG / 链）。
> - **回退（未随录）**：#195 租户二元身份（byID→byRef）把胖值 Task 拷进
>   结构体键 map，2026-11-28 复测为 **886 / 624 allocs、B/op 近倍**——
>   两形态同 +215 = 结构性增量；基线未随更新，「过期基线比没有基线更
>   误导」应验。
> - **治理（issue #548）**：索引驻留（`map[taskRef]int32` 瘦值，Task 只住
>   输入切片）+ 环检测邻接表 CSR 化（消掉 ~500 次逐边 append）+ 逐租户
>   重建消掉 ⇒ **17 allocs**（较回退前 671 降 40×，较回退后 886 降 52×）。
>   语义零变化：taskboard 用例集 + boardtest 契约套件常绿，判重归一/首现/
>   环下游/5 截断四组等价性断言钉住（`taskboard_test.go`）。
> - 少了什么：map 胖值桶与邻接表增长分配。多了什么：两遍 CSR 成形的
>   两个扁平数组（`head`/`to`）与环检测的局部序 scratch——净省 869 次
>   分配 / ~110KB。
> - **多租户 scratch 治理（issue #566，2026-12-06 随录）**：`detectCycle`
>   的「全局索引 → 局部序」表此前**每个租户按全部任务重建一次**
>   （`make([]int32, len(tasks))` + 全量填 -1）⇒ 1,000 租户 × 10,000 任务
>   是 ~40MB 的 churn，且是 O(T×N) 的写。改为 `Check` 内分配一次、随租户
>   复用，检测完一个租户只复位它的成员（跨租户总写入量 O(N)）⇒
>   100 租户 × 100 任务形态 **1,343 → 1,244 allocs（−99 = 100→1 次 scratch 分配）、
>   B/op 5.20MB → 1.15MB（−4.05MB，−78%）、ns/op 2.38ms → 1.62ms（约 −32%，
>   两列均取 -count=5 中位）**。单租户两形态零回退（17 allocs 不变）。语义零变化：
>   多租户交错环用例与 helper 归还契约（复位为 -1）各一条钉住
>   （`taskboard_test.go`），变异「删掉复位」实测该用例转红。

### SideEffect（至多一次施加链）

规模：每次迭代全新 Key / Resource（授予路径满血：无重放、无竞争），施加函数
返回固定小 Result，TTL 30s。

| 基准 | 规模 | ns/op | B/op | allocs/op |
|---|---|---:|---:|---:|
| `BenchmarkSideEffectExecute` | 全新 Key 的授予→施加→完成 | 676.8 | 409 | 10 |

量级结论：判据链本身亚微秒——「至多一次」的判定不构成调用延迟的瓶颈；
真实存储的原子判定（条件写 / 行锁）才是宿主要量化的部分。
（allocs 9→10：脱离 ctx 的 `withoutCancelCtx` 保护性包装——关停不连坐
在途施加；判定为**合理增量**不治，2026-11-28 随录。）

### Scheduling（公平选择 + 配额账本；2026-12-09 增录，issue #634）

规模：FairPicker 三档参与者数（权重全 1），每轮 Pick+Record；QuotaStore 为
内存参考实现的并发预留+归还成对（RunParallel，稳态在途 ≤ 工作线程数）。
同机器同工具链（Apple M6 / go 1.27.4），与上表同口径可并读。

| 基准 | 规模 | ns/op | B/op | allocs/op |
|---|---|---:|---:|---:|
| `BenchmarkFairPicker/participants=10` | 10 参与者 | 183.9 | 0 | 0 |
| `BenchmarkFairPicker/participants=100` | 100 参与者 | 1,598 | 0 | 0 |
| `BenchmarkFairPicker/participants=1000` | 1000 参与者 | 19,971 | 0 | 0 |
| `BenchmarkQuotaStoreReserveRelease` | 并发预留+归还成对 | 411.1 | 23 | 2 |

量级结论：Pick 的「最欠者优先」是线性扫描（约 18ns/参与者），参与者上千
（~20μs/次）时应换堆/索引形态——曲线现在是数字不是猜测；零堆分配说明
热路径无装箱。QuotaStore 成对 2 allocs（lease 值 + 令牌串）亚微秒——
参考实现账本成本不构成瓶颈，真实共享存储的原子判定（条件写 / 行锁）
才是宿主要量化的部分。公平性**正确性**上界（偏差 ≤1）由
`scheduling.TestFairPickerShareDeviationBounded` 机判，与基线互为表里：
基线管多快，性质测试管多公平。

## 演进纪律

1. 新增基准 ⇒ 同一提交里在本文补行（规模与机器口径与数字同行登记）；
2. 改了判据链导致 allocs/op 变化 ⇒ 在 PR 里写明为什么（多了什么、省了什么），
   并更新本文数字——基线不许过期，过期基线比没有基线更误导；
3. 机器口径换了（新机器 / 新工具链）⇒ 整表重测重录，不逐格补丁——
   跨口径的数字拼在同一张表里就是自欺。

## 存量基线

2026-10-21 已有三处（issue #101 前的唯一基线）：`ptc/subprocess_bench_test.go`
（子进程管道往返）、`tooldisclose/search_oracle_test.go`（检索打分）、
`skilldisclose/skilldisclose_test.go`（技能检索）。它们的数字记录在各自
头注与当时的设计文档里，本文不重复收录。
