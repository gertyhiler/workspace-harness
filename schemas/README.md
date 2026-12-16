# Map schemas

Draft 2020-12 JSON Schema for the YAML configuration described in [the map contract](../docs/spec/config.md). Associate workspace.yaml with [workspace](workspace.schema.json), groups/**/*.yaml with [group](group.schema.json) and projects/**/*.yaml with [project](project.schema.json).

Schemas check individual file shape. The stage 0 checker also checks graph links and relative paths in the synthetic example. Native filesystem identity, binding trust and platform-specific validation belong to the future Go loader. Do not run this contributor checker as an untrusted workspace loader.
