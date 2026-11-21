# Agent instructions

This project's agent instructions live in `CLAUDE.md`. They apply to every coding agent (Codex, Claude Code, or others): read `CLAUDE.md` first and follow it exactly, then `docs/STATUS.md` for the current state and next step.

Notes for agents other than Claude Code:

- Plans in `docs/plans/` mention "superpowers" sub-skills in their header. If those skills aren't available to you, execute the plan directly: tasks in order, each step as written (failing test → run it → implement → run it → commit), ticking the checkboxes as you go.
- Commit messages end with a co-author line naming the model that wrote the change.
- At the end of a session, update `docs/STATUS.md` (and tick shipped items in `docs/ROADMAP.md`) so the next agent can pick up.
