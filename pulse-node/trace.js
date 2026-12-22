// Draws beats as a heart monitor would.
const WIDTH = 320, FLOOR = 34, EDGE = 8, SPIKE = 9, MAX_SPIKES = 14;

export function svg(days, due, today) {
  let shown = [];
  for (let i = 0; i < days.length; i++) {
    if ((i === 0 || days[i] !== days[i - 1]) && days[i] <= today) shown.push(days[i]);
  }
  shown = shown.slice(-MAX_SPIKES);
  const start = shown.length ? Math.min(shown[0], today - 14) : today - 14;
  const x = (day) => EDGE + Math.trunc(((day - start) * (WIDTH - 2 * EDGE)) / Math.max(1, today - start));
  const xs = shown.map(x);
  // Spread out spikes that would overlap: leftwards from the right edge, then back.
  let limit = WIDTH - EDGE;
  for (let i = xs.length - 1; i >= 0; i--) {
    xs[i] = Math.min(xs[i], limit);
    limit = xs[i] - SPIKE;
  }
  let least = EDGE;
  for (let i = 0; i < xs.length; i++) {
    xs[i] = Math.max(xs[i], least);
    least = xs[i] + SPIKE;
  }
  let line = `M0 ${FLOOR}`;
  let last = 0;
  for (const at of xs) {
    line += `H${at - 4}l2 3 2-29 2 36 2-10`;
    last = at + 4;
  }
  const flat = due !== null && due < today && xs.length ? Math.max(last, x(due)) : WIDTH;
  const late = flat < WIDTH ? `<path class="late" d="M${flat} ${FLOOR}H${WIDTH}"/>` : "";
  return `<svg class="trace" viewBox="0 0 ${WIDTH} 48" preserveAspectRatio="none" aria-hidden="true"><path class="beats" d="${line}H${flat}"/>${late}</svg>`;
}
