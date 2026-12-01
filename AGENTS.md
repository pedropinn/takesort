@/home/pinn/.codex/RTK.md

# Commit policy

- Write every commit message in English, including the subject, body, and
  `BREAKING CHANGE` notes. This rule does not change the language of the UI,
  documentation, or responses to the user.
- Use a short Conventional Commit subject in the form `type: English summary`.
- Choose the type according to the main purpose of the change:
  - `feat`: new functionality.
  - `fix`: bug fixes.
  - `perf`: performance improvements.
  - `docs`: documentation changes.
  - `tests`: changes exclusively to tests.
  - `chore`: maintenance and tooling changes.
- Tests included with a feature or fix do not make the commit a `tests` commit.
- After completing an implementation that changes repository files, create a
  Git commit before the final response.
- Stage only files changed by the current implementation. Do not stage or commit
  pre-existing user changes unless the user explicitly requests it.
- Run relevant validation checks before committing when practical. If a check
  cannot run because of the environment, commit and report the limitation.
- Do not create empty commits. Do not commit pure investigation, planning,
  reviews without edits, or work that intentionally changes no repository files.
- Include the commit hash and validation results in the final response.
