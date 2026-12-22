# Review

## Spec

Compare user intent, accepted ADRs, defaults and current stage. Flag any unsupported runtime promise in the design.

## Implementation

Review the exact candidate. Trace both successful and rejected paths. Check native permissions, cache invalidation and behavior under concurrent changes. Apply the [test matrix](../../TESTING.md).

## Documentation

Check normative links and examples, distinguish measured results from targets and flag private data. Use the [delivery workflow](../../workflows/delivery.md) for review rounds and release evidence.

## Agent handoff

Use the pinned `review` skill at `.agents/skills/review/SKILL.md` after SkillsX restore. The implementation author supplies the exact candidate and the verification evidence. An independent reviewer checks the diff against the target and reports findings and residual risks. A changed head needs a new verdict. Return unresolved findings to the owner after two rounds. Run `check-release` before integration. The maintainer owns merge, publication and live activation.
