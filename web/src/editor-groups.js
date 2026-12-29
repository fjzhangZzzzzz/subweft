import { members as matchedSources } from "./editor-tags.js";

export const builtins = ["DIRECT", "REJECT"];
export const targetName = (c, id) =>
  c.groups.find((g) => g.id === id)?.name || id;

export const parentGroups = (c, id) =>
  c.groups.filter((g) => g.members.includes(id));

// A group cannot be added to, or replace, one of its dependencies.
// Include explicit routes used to download providers matched by a group.
export function blockedTargets(c, id, replacing = false) {
  if (!id) return new Set();
  const parents = new Map(c.groups.map((g) => [g.id, []]));
  for (const g of c.groups) {
    for (const member of g.members) parents.get(member)?.push(g.id);
    for (const s of matchedSources(c, g)) parents.get(s.proxy)?.push(g.id);
  }
  const blocked = new Set([id]);
  for (const target of blocked)
    for (const parent of parents.get(target) || []) blocked.add(parent);
  if (replacing)
    for (const parent of parentGroups(c, id))
      for (const member of parent.members) blocked.add(member);
  return blocked;
}

export function replaceGroup(c, id, replacement) {
  if (
    !(
      builtins.includes(replacement) ||
      c.groups.some((g) => g.id === replacement)
    ) ||
    blockedTargets(c, id, true).has(replacement)
  )
    throw new Error("请选择有效的替代目标，避免成员重复或循环依赖。");
  const replace = (value) => (value === id ? replacement : value);
  return {
    ...c,
    fallback: replace(c.fallback),
    rules: c.rules.map((r) => ({ ...r, target: replace(r.target) })),
    sources: c.sources.map((s) => ({ ...s, proxy: replace(s.proxy) })),
    groups: c.groups
      .filter((g) => g.id !== id)
      .map((g) => ({ ...g, members: g.members.map(replace) })),
  };
}

export function groupSummary(c, g, old) {
  const details = [];
  if (g.members.length)
    details.push("成员 " + g.members.map((id) => targetName(c, id)).join("、"));
  if (g.tags?.length) details.push("标签 " + g.tags.join("、"));
  if (!details.length) details.push("尚未选择成员或来源");
  if (g.mode === "select" && g.members.length)
    details.push("默认 " + targetName(c, g.members[0]));
  if (g.filter || g.excludeFilter)
    details.push(
      [g.filter && "包含", g.excludeFilter && "排除"]
        .filter(Boolean)
        .join("及") + "过滤",
    );
  if (old && (old.filter !== g.filter || old.excludeFilter !== g.excludeFilter))
    details.push("节点过滤已修改");
  if (old && JSON.stringify(g.members) !== JSON.stringify(old.members))
    details.push("成员或顺序已修改");
  return details.join(" · ");
}
