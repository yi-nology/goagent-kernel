// Package sop —— 版本化 SOP 的**执行契约**（不是执行引擎）。
//
// # 它补的是哪一段
//
// checkpoint 有运行身份（RunID）与完成集（Done），但没有「步骤运行 / 尝试」
// 身份、没有编排图的不可变版本、没有节点类型与失败策略的公共词表。于是
// 「同一输入 + 同一状态 ⇒ 同一下一步」只在单图单版本、单节点类型内成立。
//
// 本包只定义契约与判据：
//
//   - **身份四层**：Definition（定义）/ Version（不可变版本）/ Run（一次运行）/
//     StepRun + Attempt（步骤执行与尝试，见 RunState）；
//   - **节点公共契约**：五类节点（agent / external-executor / script /
//     human-gate / sub-workflow）+ 引用式输入输出 + 条件引用 + 失败策略；
//   - **确定性计划**：BuildPlan 把版本与运行状态交给 kernel 既有的依赖闭包
//     判据（checkpoint.BuildPlanWithOptions），本包不另写级联算法；
//   - **条件 / 失败传播**：未选中 = 确定性跳过；失败按策略裁决（retry / skip /
//     abort / compensate）。
//
// 不做：DAG 执行引擎、调度器、持久化。控制流力学归 oekit/workflow，执行与
// 存储归宿主 / runtime；本包只回答「下一步该做什么、这个结果归哪次尝试」。
//
// 生命周期: Experimental（v0.82.0 引入；ADR-0013，issue #577）
package sop
