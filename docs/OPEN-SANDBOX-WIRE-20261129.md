# OpenSandbox 后端线上契约的真服务实测结论（第三份参考实现）

## 一句话结论

在**真 OpenSandbox 服务端（docker runtime + execd release-1.2.1）**上，goagent-runtime
`containerbackend` 的 OpenSandbox 参考实现三面验收**逐条兑现**：金线执行（argv/envs
下发 → NDJSON 流收全 → 清理）、非零退出走 `error.exit_code` 不丢、禁网装配的
networkPolicy 下发 + 策略读回相符。开发期实测抓出 **spec 与线上实现的两处字节面
差异**（执行流是 NDJSON 不是 `data:` 帧；端点应答可无 scheme 与 headers），
已按官方 SDK 口径对齐——这正是这条路径存在的理由：**线上契约的字节形态没有替身可证**。

## 机器可读登记块（issue #483）

验收路径「被执行过」的登记面是 `docs/acceptance-paths.yaml`；本文件是该路径的
**证据**（结论存档随登记面留在内核仓，理由同 k8s-egress-denied 条）。下面三行是
门禁认的唯一证据形态：

```text
acceptance-path-id: opensandbox-wire-contract
acceptance-path-ran-at: 2026-11-29
acceptance-path-conclusion: pass
```

字段行的值必须与登记面逐字一致。

## 这次测的是什么

OpenSandbox 是 `containerbackend` 的第三份参考实现（沙箱服务形态：lifecycle 控制面 +
execd 执行面 + 逐沙箱出站策略，ADR-0006 同一决策）。假服务用例只能证「自家映射
自洽」，证不了「真服务发的字节长这样」——开发期两处翻车都出在这一层：

1. **执行流帧形态**：Content-Type 是 `text/event-stream`，字节面却是 **NDJSON**
   （裸 JSON 行 + 空行分隔），不是 `data:` 帧（后者只是 spec 形态）；且流尾事件
   不带空行时要收口。已按官方 SDK `streaming.go` 口径两帧都认；
2. **端点应答**：`GET /v1/sandboxes/{id}/endpoints/{port}` 实测返回
   `{"endpoint":"127.0.0.1:<port>/proxy/44772"}`——**无 scheme、headers 整体缺省**
   （spec 的 `{endpoint-host}/sandboxes/{id}/port/{port}` 形态也没写 scheme）。
   按 SDK 同款处理：无 scheme 时按 lifecycle 基址的 scheme 补齐。

另钉住一条部署边界：**argv 形态要 execd release-1.2.x+**——v1.1.0 镜像把
`command` 标 required，argv-only 吃 400 `INVALID_REQUEST_BODY`。参考实现**不回退
shell 形态**（回退等于把命令注入面请回来），部署侧把 `execd_image` 升到
`release-1.2.1` 即可。

## 环境

| 项 | 值 |
|---|---|
| 宿主机 | macOS（darwin/arm64） |
| 服务端 | opensandbox-server（uvx，Docker runtime，`/tmp/osb-config.toml`） |
| execd | `opensandbox/execd:release-1.2.1`（argv 形态的下界） |
| 作业镜像 | `alpine:3.20` |
| 判据体 | goagent-runtime `containerbackend/opensandbox_real_test.go` |
| 日期 | 2026-11-29 |

## 怎么复跑

判据体与可复跑入口都在 **goagent-runtime** 仓：

```bash
# 在 goagent-runtime 仓；前置 = 一台真 OpenSandbox 服务端（见上表）
GAK_OSB_E2E_ENDPOINT=http://127.0.0.1:8080 GAK_OSB_E2E_API_KEY=<key> make osb-e2e
```

缺任一环境变量**明确报错退出**，不静默跳过（缺省 `go test` 下三个用例显式 skip，
不伪造结果）。

## 三面验收标准 → 实测

| # | 验收标准 | 实测 | 判定 |
|---|---|---|---|
| 1 | 金线：创建 → argv/envs 下发 → 收流 → 清理 | `sh -c 'echo hello-$GREETING'` + `GREETING=osb` ⇒ stdout `hello-osb`，Detail 带 sandbox_id | ✅ |
| 2 | 非零退出不丢 | `exit 3` ⇒ `OK=false`，`ExitCode=3`，stderr 收全（非零走 `error.exit_code`） | ✅ |
| 3 | 禁网装配：下发 + 读回 | create 带 `networkPolicy{defaultAction:deny}`，读回形态相符后作业照常执行 | ✅ |

### 实测输出（2026-11-29 实跑，`make osb-e2e`）

```text
=== RUN   TestOpenSandboxRealServerGolden
--- PASS: TestOpenSandboxRealServerGolden (1.95s)
=== RUN   TestOpenSandboxRealServerNonZero
--- PASS: TestOpenSandboxRealServerNonZero (1.31s)
=== RUN   TestOpenSandboxRealServerEgress
--- PASS: TestOpenSandboxRealServerEgress (3.03s)
PASS
ok  	github.com/yi-nology/goagent-runtime/containerbackend	6.413s
OpenSandbox 真服务验收 ✓（线上契约三面对齐）
```

## 结论边界（明确**没有**被证明的部分）

1. 证明的是 **docker runtime** 这一部署形态上的线上契约对齐。Firecracker Fast
   Sandbox（fsb）部署未测；但三面判据与后端无关（lifecycle/execd 是统一契约，
   spec 明言后端差异不得外溢）。
2. 禁网面证明的是**控制面**：策略下发与读回形态相符。**数据面**（流量真的被拦）
   不在本路径证明范围——fsb 不回报 `enforcementMode`（spec 明言），数据面证明归
   出站探测（`WithOpenSandboxEgressProbe`，退出码约定与 K8sEgressProbe 同一）。
3. 隔离档位是**宿主签字项**（容器/虚机档随部署形态），本路径不证明档位声明——
   档位表说谎的成本落在宿主身上（契约注释原话），真机核验是另一条路径的事。
4. argv 形态的下界是 execd `release-1.2.x`；v1.1.x 未测（实测 400 拒绝已记入上文）。
