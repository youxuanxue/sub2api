# Gemini Web

This directory owns the Gemini Web protocol adapter, session contract, worker implementation, and content addressed build identity. Account selection, routing, usage attribution, and billing remain in the backend owners documented under `docs/approved/gemini-web-channel.md`.

CI runs protocol/isolation tests on path changes. Multi-arch Worker image publish is `workflow_dispatch` only (`.github/workflows/gemini-web-worker.yml`); host deployment automation is retired and the Worker is not co-located on the current prod app fleet. Optional control-alias sync remains in Stage0 blue/green for hosts that still run a Worker.
