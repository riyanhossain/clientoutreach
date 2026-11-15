@AGENTS.md
@docs/engineering/coding-standards.md

## Claude Code specifics

- **If you were asked to act as PM or coordinate agents,** load the `/outreach-pm` skill and follow `docs/agents/pm-playbook.md`. As PM you never implement.
- When a task spec and architecture.md disagree, architecture.md wins. Flag the mismatch to the coordinator.
- External APIs used here (OpenRouter, Overpass, Gmail IMAP/SMTP) change. Check their current documentation before writing client code; don't rely on memory.
