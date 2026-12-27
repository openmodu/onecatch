# Experiments carry a kill date

- A new user-visible feature, routine or fleet mechanism that is not a bug fix ships as an experiment: its PR or task
  states a **keep metric** (the number or owner signal that proves it earns its place) and a **kill date** (default +14 days).
- Register it in memory/experiments.md: name, link, metric, kill date, who checks.
- On the kill date, check the metric. Not met: open the removal PR (merging follows autonomy.md). Met: mark it kept with evidence. A removed experiment is a good result.
- For disagreements about look or interaction, build 2-3 real prototypes side by side and cut, instead of iterating one draft.
