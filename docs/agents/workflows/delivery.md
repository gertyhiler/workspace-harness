# Delivery evidence

## Compatibility

Compare versioned map fixtures and machine output with the previous supported release. For the initial design check documented examples against the schema draft. Record breaking changes and migration guidance.

## Evidence

Follow the [delivery contract](../../workflows/delivery.md). Name the exact revision, commands, platforms, build hashes and skipped checks. Record operator feedback separately.

## Non-production

Use temporary roots and test remotes. A real workspace pilot requires a reviewed diff and tested rollback under the [pilot protocol](../../workflows/pilots.md).

## Production

There is no hosted WH service. Distribution means publishing CLI artifacts or packages. Require authorized release scope, candidate review and verified downloads. Live integration replacement remains a separate operator decision.
