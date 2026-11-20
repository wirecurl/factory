---
name: fixing-ci
description: Use when a build, pipeline, deployment or test run fails in CI or an environment, or when changing infrastructure, containers or configuration. Reads the logs first, reproduces locally, makes the smallest safe change, and asks before anything destructive or production-facing.
---

# Fixing CI and infrastructure

## Steps

1. **Read the failing log from the start of the failure,** not just the last line. Note the first real error.
2. **Reproduce locally** with the same command, versions and environment variables where you can.
3. **Find the cause**: a change in the code, a dependency, the environment, a flaky test? Check what changed since the last green run.
4. **Smallest change** that fixes the cause. Pin versions rather than loosening them.
5. **Verify** with the same command that failed.

## Changing infrastructure

- Plan or dry-run first (`terraform plan`, `--dry-run`, `kubectl diff`) and show the result.
- Keep changes reversible, and say how to roll back.
- Least privilege; no secrets in files, logs or output.
- Ask before anything that deletes data, touches production, or costs money.

## Gotchas

- Do not "fix" a flaky test by retrying it until it passes. Find out why it flakes, or mark it clearly and say so.
- Do not disable a check to make the pipeline green.
