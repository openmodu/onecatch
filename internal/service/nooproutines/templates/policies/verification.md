# Verification is the bottleneck

- Every task created by an agent states a **definition of done and how to check it** (command, screenshot,
  measurement). If a task arrives without one, the executor writes one first in its notes, then works to it.
- Run the check and show its output; "done" without output is not done.
- A locked or missing desktop is not a reason to skip a UI check when a headless session can run it; when a platform
  check truly needs another host, say which check is missing instead of waiting silently.
- Report unverified parts as unverified. Release, CI, merge and real-device checks are separate facts; one does not prove another.
