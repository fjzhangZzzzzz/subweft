import test from "node:test";
import assert from "node:assert/strict";
import { deletionImpact, changeTag, impacts, members } from "./editor-tags.js";
const config = {
  tagNames: ["A", "B", "空"],
  sources: [
    { id: "1", name: "甲", tags: ["A"], enabled: true },
    { id: "2", name: "乙", tags: ["B"], enabled: true },
  ],
  groups: [
    { id: "g", name: "组", tags: ["A"], builtins: [] },
    { id: "u", name: "默认", tags: ["未分类"], builtins: ["DIRECT"] },
    { id: "m", name: "多", tags: ["A", "B"], builtins: [] },
  ],
};
test("删除标签保留空选择，并显示未分类新增订阅", () => {
  const after = changeTag(config, "A");
  assert.deepEqual(after.tagNames, ["B", "空"]);
  assert.deepEqual(after.groups[0].tags, []);
  assert.deepEqual(after.sources[0].tags, []);
  assert.deepEqual(impacts(config, after), [
    "组：1 → 0 个启用订阅，无法发布",
    "默认：0 → 1 个启用订阅，新增甲",
    "多：2 → 1 个启用订阅",
  ]);
});
test("合并去重，预览新增匹配，不修改原草稿", () => {
  const after = changeTag(config, "A", "B");
  assert.deepEqual(after.groups[2].tags, ["B"]);
  assert.deepEqual(impacts(config, after), ["组：1 → 2 个启用订阅，新增乙"]);
  assert.deepEqual(config.tagNames, ["A", "B", "空"]);
  assert.deepEqual(changeTag(config, "空", "C").tagNames, ["A", "B", "C"]);
});
test("多标签命中只计一次，内置成员保留时不阻止发布", () => {
  const before = {
    ...config,
    sources: [{ ...config.sources[0], tags: ["A", "B"] }],
    groups: [{ ...config.groups[2], builtins: ["REJECT"] }],
  };
  assert.equal(members(before, before.groups[0]).length, 1);
  assert.deepEqual(impacts(before, changeTag(before, "A")), []);
  assert.deepEqual(impacts(before, { ...before, sources: [] }), [
    "多：1 → 0 个启用订阅",
  ]);
});

test("删除唯一订阅保留标签并提示空组", () => {
  assert.deepEqual(deletionImpact(config, "1"), [
    "以下标签将没有订阅，仍会保留：A",
    "组：1 → 0 个启用订阅，无法发布",
    "多：2 → 1 个启用订阅",
  ]);
});
test("删除停用订阅也显示关联组剩余数量，共享标签不报空", () => {
  const before = {
    ...config,
    sources: [
      { ...config.sources[0], enabled: false },
      { ...config.sources[1], tags: ["A", "B"] },
    ],
  };
  assert.deepEqual(deletionImpact(before, "1"), [
    "组：剩余 1 个启用订阅",
    "多：剩余 1 个启用订阅",
  ]);
});
