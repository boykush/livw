# AGENTS.md

## Who writes what

This repository holds two things, and each is written its own way.

- **livw itself** (`cmd/`, `internal/`, `examples/`, `docs/`, `plugins/`, the README and the rest): the owner and AI both implement it. What the owner hands to AI goes through an issue labelled `implementer/agent`: the agent opens the pull request, and the owner reviews it. CODEOWNERS names the owner on these paths for that review, so a pull request from AI asks for it.
- **This repository's rules** (`.github/workflows/`, `.github/livw/`, `.github/CODEOWNERS`, and this file): only the owner changes them, in pull requests of their own. CODEOWNERS leaves them without an owner, so GitHub asks no one to review the author's own change.

An agent implementing an issue changes livw, not the rules. Where an issue needs both, do the livw part and say in the pull request what the rules need; the owner makes that change.
