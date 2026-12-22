// Learning a rhythm and deciding what's overdue. Whole local days only; `days` is ascending.
export function gaps(days) {
  const out = [];
  for (let i = 1; i < days.length; i++) {
    const gap = days[i] - days[i - 1];
    if (gap > 0) out.push(gap);
  }
  return out;
}

export function learned(days) {
  const all = gaps(days);
  if (all.length < 2) return null;
  const recent = all.slice(-8).sort((a, b) => a - b);
  const mid = recent.length >> 1;
  return recent.length % 2 ? recent[mid] : Math.trunc((recent[mid - 1] + recent[mid] + 1) / 2);
}

export function read(days, chosen, today) {
  const every = chosen ?? learned(days);
  if (days.length === 0) return { state: "learning", since: null, every, due: null };
  const since = Math.max(0, today - days[days.length - 1]);
  if (every === null) return { state: "learning", since, every: null, due: null };
  const slack = chosen === null ? Math.trunc(every / 4) : 0;
  const state = since > every + slack ? "overdue" : since >= every - Math.trunc(every / 5) ? "soon" : "steady";
  return { state, since, every, due: today - since + every };
}
