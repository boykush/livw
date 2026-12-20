# AGENTS.md

## Who writes what

This repository holds two things, and each has its own author.

- **livw itself** (`cmd/`, `internal/`, `examples/`, `docs/`, `plugins/`, the README and the rest): AI implements it. The owner writes an issue and labels it `implementer/claude`; Claude opens the pull request, and the owner reviews it. CODEOWNERS names the owner on these paths for that review: an owner there means the change is expected to come from AI.
- **This repository's rules** (`.github/workflows/`, `.github/livw/`, `.github/CODEOWNERS`, and this file with `CLAUDE.md`, which points Claude to it): the owner changes them, in pull requests of their own. CODEOWNERS leaves them without an owner, so GitHub asks no one to review the author's own change.

An agent implementing an issue changes livw, not the rules. Where an issue needs both, do the livw part and say in the pull request what the rules need; the owner makes that change.
