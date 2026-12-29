# ADR-0014 有序策略组成员和节点名称过滤

已接受。补充 [ADR-0008](0008-config-editor-reset.md)、[ADR-0011](0011-subscription-tags.md) 和 [ADR-0013](0013-independent-subscription-tags.md) 中的组成员、空组与首次导入约定。

## 背景

同一批订阅可以同时服务于范围受限的自动测速组和保留完整候选的手动组。用户希望通过一个稳定入口选择两者。服务端没有订阅内容，无法知道某一时刻的实际候选、延迟或可用性。

## 决策

1. 每组按顺序保存显式成员，值为其他策略组的稳定 ID 或 `DIRECT`、`REJECT`。编译时按当前名称生成 `proxies`。标签仍按任一命中选择启用订阅，按配置中订阅顺序生成 `use`。显式成员排在动态节点之前。纯父组可以没有标签。
2. `select` 通过首项表达无有效历史选择时的默认值。兼容性实测中，部分内核接受 `default-selected` 却忽略其值，因此不依赖该字段。客户端保留有效选择时以客户端为准。手动接管组可以显式把 `REJECT` 放在首位，避免选择失效后直接改用一个未核实的节点。服务不自动增加这个成员。
3. 仅纯订阅组允许 `filter` 和 `exclude-filter`。原生排除表达式也能移除同组的显式成员，混合选择通过上层组组合。只要设置任一过滤字段，编译器就写入 `empty-fallback: REJECT`。未过滤组保留既有行为。拒绝策略不参与静态成员计数，除非用户将其显式加入成员列表。
4. 服务端用与锁定内核相同的 `regexp2` 编译语法，拒绝空段、控制字符或超过 512 个 Unicode 码点的单个字段。表达式原样交给设备。用户应避免高开销的嵌套量词，语法检查无法预测客户端匹配耗时。
5. 共用一份 provider。组的 `url`、`interval`、`tolerance` 保持可配置，订阅的健康检查设置保持不变。客户端可能复用同一探测任务，过滤范围不限制共享 provider 的全部后台探测。独立复制 provider 会增加下载次数和缓存开销，因此本次不采用。
6. 草稿保存和导入检查自引用、组间循环以及通过显式拉取代理形成的循环。渲染前再次检查，静态空组和缺失引用阻止发布。未指定拉取代理时，客户端实际路由依赖运行环境，无法静态穷举。

## 兼容性与后果

文档版本 4 将旧草稿中的 `builtins` 按原顺序映射成 `members`。历史发布的定义在读取和恢复时转换，已发布工件不重新编译。旧页面缺少成员字段时保存失败并提示刷新，避免覆盖新字段。首次导入精确保留显式来源和成员顺序，无法用现有模型表达的输入明确报错。

在回环实验中，默认空组策略 `COMPATIBLE` 会直连。显式拒绝仅在候选为空时生效。非空组全部测速失败时仍可能尝试组内节点。订阅更新后 `url-test` 可能短暂沿用旧选择，实测约 10 秒后收敛。已建立的连接也不会由 Subweft 主动断开。普通探测无法证明业务接口可用。要求即时撤销、检查业务权限或跟踪在线状态超出本次配置编辑范围。

参考 [Mihomo 代理组文档](https://wiki.metacubex.one/config/proxy-groups/)、[url-test](https://wiki.metacubex.one/config/proxy-groups/url-test/)、[组成员筛选](https://github.com/MetaCubeX/mihomo/blob/v1.19.27/adapter/outboundgroup/groupbase.go)、[自动选择缓存](https://github.com/MetaCubeX/mihomo/blob/v1.19.27/adapter/outboundgroup/urltest.go) 和 [provider 调度](https://github.com/MetaCubeX/mihomo/blob/v1.19.27/adapter/provider/healthcheck.go)。
