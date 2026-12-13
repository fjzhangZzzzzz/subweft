export const effectiveTags = (source) =>
  source.tags?.length ? source.tags : ["未分类"];
export const sameTag = (a, b) => a.toLowerCase() === b.toLowerCase();
export const tagsMatch = (source, selected = []) =>
  selected.some((wanted) =>
    effectiveTags(source).some((actual) => sameTag(actual, wanted)),
  );
export const members = (c, g) =>
  c.sources.filter((s) => s.enabled && tagsMatch(s, g.tags || []));
export function changeTag(c, source, target) {
  const replace = (tags = []) => {
    const result = [];
    for (const tag of tags || []) {
      const name = sameTag(tag, source) ? target : tag;
      if (name && !result.some((x) => sameTag(x, name))) result.push(name);
    }
    return result;
  };
  const update = (item) => ({ ...item, tags: replace(item.tags) });
  return {
    ...c,
    tagNames: replace(c.tagNames),
    sources: c.sources.map(update),
    groups: c.groups.map(update),
  };
}
export function impacts(before, after) {
  const lines = [];
  for (const group of after.groups) {
    const old = members(
      before,
      before.groups.find((g) => g.id === group.id),
    );
    const next = members(after, group);
    const added = next.filter((s) => !old.some((x) => x.id === s.id));
    if (old.length === next.length && !added.length) continue;
    let line =
      group.name + "：" + old.length + " → " + next.length + " 个启用订阅";
    if (added.length)
      line += "，新增" + added.map((s) => s.name || "新订阅").join("、");
    if (!next.length && !group.builtins?.length) line += "，无法发布";
    lines.push(line);
  }
  return lines;
}

export function deletionImpact(c, id) {
  const source = c.sources.find((s) => s.id === id);
  const sources = c.sources.filter((s) => s.id !== id);
  const empty = (source.tags || []).filter(
    (t) => !sources.some((other) => tagsMatch(other, [t])),
  );
  const lines = impacts(c, { ...c, sources });
  if (!source.enabled) {
    for (const group of c.groups) {
      if (tagsMatch(source, group.tags || []))
        lines.push(
          `${group.name}：剩余 ${members(c, group).length} 个启用订阅`,
        );
    }
  }
  if (empty.length)
    lines.unshift("以下标签将没有订阅，仍会保留：" + empty.join("、"));
  return lines;
}
