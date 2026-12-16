# Engineering conventions

Keep CLI parsing, policy decisions and filesystem operations separate. Model resolution as deterministic transformations over explicit observations. Prefer standard Go packages where they preserve portability. Use native path comparisons and argument arrays, never shell interpolation of map values. Propagate cancellation to providers. Bound output and redact diagnostics at source.

Test public behavior through synthetic directories and repositories. Use explicit clocks and fake remotes for freshness. Maintain compatibility fixtures for versioned formats. Keep instructions brief and link to the canonical contract. New external dependencies require a portability and maintenance rationale.
