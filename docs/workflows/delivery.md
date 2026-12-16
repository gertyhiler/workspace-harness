# Change delivery

Start from the approved scope, tracker entry when available and an acceptance case. Work in an isolated checkout. Run setup there. Keep unrelated edits intact. Update normative text, fixtures and checks together. Run verify and build. Compare the exact outgoing revision with its base and report unsatisfied criteria.

When publication is authorized, open a draft PR. Plan up to two review rounds on the exact candidate. Start with independent review of applicable design, tests, security and docs. Address confirmed findings, verify the changed candidate, then review the affected directions again. Escalate unresolved risks to the maintainer. A local pass does not replace CI or review.

Before integration use check-release on the exact candidate and confirm required CI, review and operator gates. Maintainers own merge and release. Verify packaged artifacts separately from live rollout. Never infer a release from a tag or deployment from CI. Track team work in the project issue tracker once provisioned. Do not create a second backlog in agent scratch files.
