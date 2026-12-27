# Review that converges

Goal: less owner time per change without a higher revert rate.

## Before opening a PR (every code-writing agent)
- Run the runnable check first (tests, build, screenshot vs. expectation) and keep the output.
- Then one fresh-context subagent reviews the diff (given only the diff + intent). Fix its Important findings first.
- The PR body has three short sections: **Testing** (what ran, links to media), **Risk** (what could break, blast radius;
  call out CI workflows, updaters, signing, release scripts, permissions and secrets explicitly), **How to revert**.

## Findings
- Mark each finding **Important** (a bug this change adds or worsens), **Nit**, or **Pre-existing** (already on main;
  never blocks the author). Drop pure style findings that CI or a formatter would catch.
- Every finding has file:line and a concrete failure scenario. A clean review says "no issues" explicitly.
- Name the **class** of bug so the author fixes every instance, not one line.

## Convergence
- Round 1 reviews the whole change. Later rounds review only the new diff and never re-report a raised finding.
- After 3 rounds on the same PR, stop: the author re-evaluates the approach or asks the owner.
- An approval is valid only for the reviewed head commit; a new push needs a new pass.

## Learn from misses
- Every revert and every owner reopen of a merged change gets a line in memory/review-evals.md (change, bug, which
  check should have caught it). Re-run the reviewer on these diffs when its prompt or model changes.
- A finding the reviewer keeps raising is fixed at the source: a lint, a test, or one line in the repo's agent guide.
