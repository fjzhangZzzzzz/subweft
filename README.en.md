# Subweft

A personal and household **Mihomo configuration editor**. [中文](README.md)

**v0.6.0** adds [nested policy groups, ordered members and node name filters](docs/adr/0014-group-members-and-filters.md). You can use the same subscriptions for a filtered automatic group and a full manual selection. Back up the database and keep the matching external key separately before upgrading. The first startup migrates drafts to document version 4. Refresh the editor after upgrading.

Maintain subscriptions, policy groups, purpose-based rule sets and ordered routing rules through structured forms. Review a redacted Git-style diff, run the pinned native validator, and explicitly publish. Devices download the active immutable release through independent authorizations.

Subscriptions use zero or more custom tags and fall back to the system tag “未分类” when none are set. Groups match any selected tag and support select / url-test plus DIRECT / REJECT. Subscription-only groups can filter node names and reject connections when no candidates match. Local rule sets may mix domains and CIDRs. The compiler emits readable providers by behavior. The server does not fetch upstream subscriptions. Manual nodes and multiple profiles are unsupported. DNS settings have a structured editor. Ports remain read-only after import.

Run `python tools/dev.py` and open <http://127.0.0.1:18884/> for a loopback-only synthetic OIDC environment. See [local setup](docs/running.md), [supported scope](docs/support-matrix.md) and [human acceptance](docs/human-acceptance.md).

Linux amd64/arm64 and Windows amd64 application archives exclude Mihomo. Supply the separately pinned validator and deployment-owned GeoDB. SQLite stores business state. See [upgrade and rollback](docs/status.md) for existing installations and [migration](docs/editor-cutover.md) for a first import.

The [performance baseline](docs/performance-report.md) identifies large-history response sizes and serialized downloads as known bottlenecks. Real Pocket ID, upstream connectivity, client acceptance and production cutover remain separate acceptance steps.

[Releases](https://github.com/fjzhangZzzzzz/subweft/releases) · [Apache-2.0](LICENSE) · [Third-party notices](THIRD_PARTY.md)
