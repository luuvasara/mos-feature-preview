// What the switch shows and may do, from the program's status. Kept apart so that it can be tested.
export const on = (s) => s.applied > 0;

// the sentences about going back, only when the switch goes from on to off
export const guards = (s, wanted) => (on(s) && !wanted ? s.guards?.[0] || [] : []);

export function canApply(s, wanted, confirmed) {
  if (!s) return false;
  // switched on as chosen and nothing blocked: there is nothing to do
  if (wanted === on(s) && wanted === s.chosen > 0 && !s.blocked) return false;
  if (wanted) return !s.unfit && !s.off_file;
  const g = guards(s, wanted);
  return !g.some((x) => x.refused) && (!g.length || confirmed);
}
