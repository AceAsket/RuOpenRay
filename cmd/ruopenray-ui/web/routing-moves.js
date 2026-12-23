export function createRoutingMoves({
  state, routeRules, routeGroupId, routeRuleKey, legacyNamedPresetGroupAt, routePresetSequenceAt, isRuOpenRayManagedRoute, orderRoutingRules, setRoutingDraft, render
}) {
  function routeOrderBlocks(rules = routeRules()) {
    const blocks = [];
    for (let index = 0; index < rules.length;) {
      const groupId = routeGroupId(rules[index], state.routeNames);
      const name = state.routeNames?.[routeRuleKey(rules[index])];
      const namedNeighbours = name && !rules[index].ruleTag && rules[index + 1] && !rules[index + 1].ruleTag && state.routeNames?.[routeRuleKey(rules[index + 1])] === name;
      const legacy = legacyNamedPresetGroupAt(rules, index);
      const sequence = groupId || namedNeighbours || legacy ? null : routePresetSequenceAt(rules, index);
      let length = legacy ? legacy.end - index : sequence?.rules?.length || 1;
      if (groupId) {
        while (index + length < rules.length && routeGroupId(rules[index + length], state.routeNames) === groupId) length++;
      } else if (!sequence && !rules[index].ruleTag) {
        const name = state.routeNames?.[routeRuleKey(rules[index])];
        while (name && index + length < rules.length && !rules[index + length].ruleTag &&
          !isRuOpenRayManagedRoute(rules[index + length]) && state.routeNames?.[routeRuleKey(rules[index + length])] === name) length++;
      }
      const blockRules = rules.slice(index, index + length);
      blocks.push({
        start: index,
        end: index + length,
        managed: blockRules.length > 0 && blockRules.every((rule) => isRuOpenRayManagedRoute(rule))
      });
      index += length;
    }
    return blocks;
  }

  function moveRoutingRule(index, direction) {
    const block = routeOrderBlocks().find((item) => item.start <= index && index < item.end);
    if (!block) return;
    moveRoutingRuleRange(block.start, block.end, direction);
  }

  function reorderRoutingRule(fromIndex, toIndex) {
    reorderRoutingRuleRange(fromIndex, fromIndex + 1, toIndex);
  }

  function moveRoutingRuleRange(fromStart, fromEnd, direction) {
    const blocks = routeOrderBlocks();
    const blockIndex = blocks.findIndex((block) => block.start <= fromStart && fromEnd <= block.end);
    if (blockIndex < 0) return;
    const block = blocks[blockIndex];
    fromStart = block.start;
    fromEnd = block.end;
    if (direction < 0) {
      const previous = [...blocks.slice(0, blockIndex)].reverse().find((item) => !item.managed);
      if (previous) reorderRoutingRuleRange(fromStart, fromEnd, previous.start);
      return;
    }
    const next = blocks.slice(blockIndex + 1).find((item) => !item.managed);
    if (next) reorderRoutingRuleRange(fromStart, fromEnd, next.end);
  }

  function moveRoutingRuleInsideGroup(index, groupStart, groupEnd, direction) {
    index = Number(index);
    groupStart = Number(groupStart);
    groupEnd = Number(groupEnd);
    direction = Number(direction);
    if (![index, groupStart, groupEnd, direction].every(Number.isInteger)) return;
    if (Math.abs(direction) !== 1) return;
    const rules = [...routeRules()];
    const target = index + direction;
    if (groupStart < 0 || groupEnd > rules.length || groupStart >= groupEnd) return;
    if (index < groupStart || index >= groupEnd || target < groupStart || target >= groupEnd) return;
    [rules[index], rules[target]] = [rules[target], rules[index]];
    setRoutingDraft(rules);
    state.message = 'Порядок правил внутри подборки изменен.';
    render();
  }

  function reorderRoutingRuleInsideGroup(fromIndex, groupStart, groupEnd, toIndex) {
    fromIndex = Number(fromIndex);
    groupStart = Number(groupStart);
    groupEnd = Number(groupEnd);
    toIndex = Number(toIndex);
    if (![fromIndex, groupStart, groupEnd, toIndex].every(Number.isInteger)) return;
    const rules = [...routeRules()];
    if (groupStart < 0 || groupEnd > rules.length || groupStart >= groupEnd) return;
    if (fromIndex < groupStart || fromIndex >= groupEnd || toIndex < groupStart || toIndex > groupEnd) return;
    if (toIndex === fromIndex || toIndex === fromIndex + 1) return;
    const [moved] = rules.splice(fromIndex, 1);
    if (fromIndex < toIndex) toIndex -= 1;
    rules.splice(toIndex, 0, moved);
    setRoutingDraft(rules);
    state.message = 'Порядок правил внутри подборки изменен.';
    render();
  }

  function reorderRoutingRuleRange(fromStart, fromEnd, toIndex) {
    const rules = [...routeRules()];
    const length = fromEnd - fromStart;
    if (fromStart < 0 || fromEnd > rules.length || length <= 0 || toIndex < 0 || toIndex > rules.length) return;
    if (toIndex >= fromStart && toIndex <= fromEnd) return;
    const moved = rules.splice(fromStart, length);
    if (fromStart < toIndex) toIndex -= length;
    if (toIndex === fromStart) return;
    rules.splice(toIndex, 0, ...moved);
    const ordered = orderRoutingRules(rules, state.routeDefaultLast !== false, isRuOpenRayManagedRoute);
    if (ordered.every((rule, index) => rule === routeRules()[index])) {
      state.message = '«Остальной трафик» закреплён внизу. Для ручного порядка отключите переключатель.';
      render();
      return;
    }
    setRoutingDraft(rules);
    state.message = length > 1
      ? 'Порядок подборки изменен. Все правила внутри нее остались рядом.'
      : 'Порядок правил изменен. Xray читает правила сверху вниз.';
    render();
  }

  return { routeOrderBlocks, moveRoutingRule, reorderRoutingRule, moveRoutingRuleRange, moveRoutingRuleInsideGroup, reorderRoutingRuleInsideGroup, reorderRoutingRuleRange };
}
