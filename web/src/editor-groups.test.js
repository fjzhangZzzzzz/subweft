import test from "node:test";
import assert from "node:assert/strict";
import {
  blockedTargets,
  groupSummary,
  parentGroups,
  replaceGroup,
} from "./editor-groups.js";
import { impacts, changeTag } from "./editor-tags.js";

const config = {
  tagNames: ["集合"],
  groups: [
    { id: "outer", name: "入口", mode: "select", members: ["leaf", "REJECT"] },
    { id: "leaf", name: "分支", members: ["DIRECT"] },
    { id: "top", name: "上层", members: ["outer"] },
    { id: "pool", name: "候选", members: [], tags: ["集合"] },
    { id: "other", name: "独立", members: ["REJECT"] },
  ],
  sources: [
    { id: "s", name: "订阅", tags: ["集合"], proxy: "leaf", enabled: true },
  ],
  rules: [{ target: "leaf" }, { target: "other" }],
  fallback: "leaf",
};

test("成员不能引用自身、上层组或依赖当前组拉取订阅的候选组", () => {
  assert.deepEqual(
    blockedTargets(config, "leaf"),
    new Set(["outer", "top", "leaf", "pool"]),
  );
  for (const source of [{ enabled: false }, { proxy: "" }, { tags: [] }]) {
    const draft = { ...config, sources: [{ ...config.sources[0], ...source }] };
    assert(!blockedTargets(draft, "leaf").has("pool"));
  }
});

test("替换并删除保留父组默认位置，同步更新拉取代理、分流和兜底", () => {
  for (const invalid of ["outer", "top", "leaf", "pool", "REJECT", "missing"])
    assert.throws(() => replaceGroup(config, "leaf", invalid));
  const after = replaceGroup(config, "leaf", "other");
  assert(!after.groups.some((g) => g.id === "leaf"));
  assert.deepEqual(
    parentGroups(after, "other").map((g) => g.id),
    ["outer"],
  );
  assert.deepEqual(after.groups[0].members, ["other", "REJECT"]);
  assert.equal(after.sources[0].proxy, "other");
  assert.equal(after.fallback, "other");
  assert.deepEqual(after.rules, [{ target: "other" }, { target: "other" }]);
  assert.equal(config.groups[0].members[0], "leaf");
});

test("重命名、成员顺序及过滤修改反映在变更摘要中", () => {
  const c = structuredClone(config);
  c.groups[1].name = "新名称";
  assert.match(groupSummary(c, c.groups[0]), /默认 新名称/);
  c.groups[0].members.reverse();
  const detail = groupSummary(c, c.groups[0], config.groups[0]);
  assert.match(detail, /默认 REJECT/);
  assert.match(detail, /顺序已修改/);
  const pool = { ...c.groups[3], filter: "sample", excludeFilter: "skip" };
  assert.match(groupSummary(c, pool), /包含及排除过滤/);
  assert.match(groupSummary(c, c.groups[3], pool), /节点过滤已修改/);
});

test("移除订阅标签时仍有子组可用，不误报空组", () => {
  const c = {
    ...config,
    groups: [{ ...config.groups[3], members: ["other"] }, config.groups[4]],
  };
  assert.deepEqual(impacts(c, changeTag(c, "集合")), [
    "候选：1 → 0 个启用订阅",
  ]);
});
