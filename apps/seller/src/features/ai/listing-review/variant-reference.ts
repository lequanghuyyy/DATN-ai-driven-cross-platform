import type { Listing } from './listing-review.types';

// Compare accounts only within this suggestion. A long list of bare SKUs
// should not displace variants that identify both the colour and the size.
function bestSource(items: Listing[]) {
  const scores = new Map<string, { complete: Set<string>; fields: number; count: number }>();
  for (const item of items) {
    const score = scores.get(item.sourceId) ?? { complete: new Set<string>(), fields: 0, count: 0 };
    const color = item.color?.trim().toLocaleLowerCase('vi');
    const size = item.size?.trim().toLocaleLowerCase('vi');
    if (color && size) score.complete.add(JSON.stringify([color, size]));
    score.fields += Number(!!color) + Number(!!size);
    score.count++;
    scores.set(item.sourceId, score);
  }
  return [...scores].sort(([, a], [, b]) =>
    b.complete.size - a.complete.size || b.fields - a.fields || b.count - a.count,
  )[0]?.[0];
}

// Product-level suggestions are alternatives, never evidence for a size.
// Already grouped lines keep their membership, including sizes found only
// on another account. Only the source used for metadata changes.
export function variantReference(lines: Listing[][], alternatives: Listing[] = []) {
  const items = [...lines.flat(), ...alternatives];
  const sourceId = bestSource(items);
  if (alternatives.length && lines.every(line => line.length === 1)) {
    const anchors = items.filter(item => item.sourceId === sourceId)
      .sort((a, b) => [a.color, a.size, a.sku].join(' ').localeCompare(
        [b.color, b.size, b.sku].join(' '), 'vi', { numeric: true },
      ));
    return { anchors, targets: items.filter(item => item.sourceId !== sourceId) };
  }
  const anchors = lines.map(line => line.find(item => item.sourceId === sourceId) ?? line[0]!)
    .sort((a, b) => Number(b.sourceId === sourceId) - Number(a.sourceId === sourceId));
  return { anchors, targets: items.filter(item => !anchors.includes(item)) };
}
