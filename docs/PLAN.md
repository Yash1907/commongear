# Delivery plan

Approved product: modular equipment lending for organizations, with public evidence for backend
correctness and frontend engineering. Working name CommonGear. No claim of Rutgers affiliation.

1. Discovery: interview equipment managers, compare existing products, validate switching needs.
2. Foundation: repo, repeatable local startup, migrations, API contract and CI.
3. Vertical slice: catalog, booking, availability conflicts, idempotent replay.
4. Operations: approval, checkout, return, pausing inventory, invitations and policy configuration.
5. Reliability: waitlist offers, transactional outbox, recovery and isolation tests.
6. UX: keyboard and screen-reader checks, responsive layouts, task-based usability sessions.
7. Pilot readiness: configured real identity provider, HTTPS hosting, monitoring, backup/restore rehearsal.
8. Pilot: consenting organization, 5–20 items, small borrower group, 2–4 weeks with support.
9. Evidence: measured benchmarks, anonymized pilot outcomes, documented tradeoffs and demo walkthrough.

## AI development practices

Use bounded issues, explicit acceptance criteria, small reviewable changes and durable status records.
Use AI to explore interface alternatives, implement, inspect failures and review diffs. Independently
verify the important properties with database tests and browser journeys. Real deployment, data and
outreach require the appropriate authorization. Do not weaken tests to accommodate generated code.

References:
- https://www.anthropic.com/research/effective-harnesses-for-long-running-agents
- https://blog.github.com/ai-and-ml/github-copilot/how-copilot-helps-build-the-github-platform/
- https://github.com/resources/insights/how-github-licensing-used-ai-agents-champion-accessibility
- https://blog.google/innovation-and-ai/models-and-research/google-labs/stitch-ai-ui-design/

## Product boundaries

Configuration provides name, timezone, approval and duration policy; synthetic organizations
prove the same code works across photography, outdoor equipment and tools. Quantity pools,
consumables, payments and general club management are outside this release. A second real
organization should validate portability before calling the product universally applicable.
