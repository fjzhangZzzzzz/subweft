# Subweft

**面向个人与家庭的 Mihomo 可视化配置编辑器。**

[English](README.en.md) · [产品设计](docs/design.md) · [支持矩阵](docs/support-matrix.md) · [人工验收](docs/human-acceptance.md)

**v0.6.0** 新增[策略组嵌套、成员排序与节点名称过滤](docs/design.md#策略组)。同一批订阅可以同时用于自动测速和手动接管。升级前请阅读[迁移和回退说明](docs/status.md)。

## 使用方式

订阅 → 策略组 → 规则集 → 分流规则 → 查看差异 → 检查并发布 → 设备更新。

- 唯一配置、唯一部署指定的 OIDC 管理员；无用户角色和多方案管理页面。
- 订阅维护 HTTP(S) 地址、客户端参数和多个用途标签；没有自定义标签时归入“未分类”。服务不抓取、解析或缓存上游节点。
- 策略组支持 select / url-test、子组、订阅标签及 DIRECT / REJECT。纯订阅组可按节点名称过滤，过滤后无候选时拒绝连接。见[配置示例](docs/human-acceptance.md#策略组增强)。
- 自维护规则集按用途组织，混合域名和 IP 网段，自动生成可读的 `用途-domain` / `用途-ipcidr` provider。
- 所有日常编辑通过表单保存草稿；Git 风格脱敏差异、固定 Mihomo 检查及显式发布。历史恢复仅生成草稿。
- 设备独立授权、有效期、暂停、恢复、撤销及链接轮换立即生效。Nginx 只处理 TLS 和反代。

基础配置中的 DNS 可通过表单编辑，端口等字段首次导入后只读。具体限制见[支持矩阵](docs/support-matrix.md)。

## 本机试用

需要 Go、Node.js/npm、Python 和 Git，工具链版本见[本地运行](docs/running.md)。

```sh
python tools/dev.py
```

打开 <http://127.0.0.1:18884/>，使用本机合成 OIDC 身份。程序使用独立开发数据库与密钥，不修改生产。

## 发布与验收边界

提供 Linux amd64、Linux arm64 和 Windows amd64 应用包。Windows 用于开发试用。安装包不携带 Mihomo，校验器按固定摘要单独取得。SQLite 保存业务状态，密钥独立保管。从 v0.5.0 升级时先备份数据库，启动后刷新管理页面。旧工作区迁入单配置编辑器需要独立数据目录，见[首次迁移](docs/editor-cutover.md)。

[性能报告](docs/performance-report.md)记录开发基线：普通家庭规模表现良好，大配置和 20 个历史版本下存在管理响应体过大及并发下载排队问题，尚未优化。真实 Pocket ID、真实订阅、Clash Verge 和生产替代仍需人工验收。

源码提交、CI、应用包发布、实际部署和用户验收分别记录。候选下载见 [GitHub Releases](https://github.com/fjzhangZzzzzz/subweft/releases)。

## 许可

自有源码采用 [Apache-2.0](LICENSE)。依赖及独立 Mihomo 校验器保留各自许可，见[第三方声明](THIRD_PARTY.md)。
