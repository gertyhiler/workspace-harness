"""Rehearse the published example in an isolated local binding."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

from jsonschema import Draft202012Validator
import yaml


def rehearse(cli, base):
    root = base / "demo"
    config = root / ".workspace-harness"
    env = dict(os.environ, WH_HOME=str(base / "state"), HOME=str(base),
               GIT_CONFIG_NOSYSTEM="1")
    doc = Path(__file__).resolve().parents[2] / "docs/workflows/worktree.md"
    blocks = re.findall(r"```yaml\n(.*?)```", doc.read_text(), re.S)
    files = ["workspace", "groups/services", "projects/catalog", "projects/search"]
    for name, block in zip(files, blocks, strict=True):
        kind = name.split("/")[0].removesuffix("s")
        schema = doc.parents[2] / "schemas" / (kind + ".schema.json")
        Draft202012Validator(json.loads(schema.read_text())).validate(yaml.safe_load(block))
        file = config / (name + ".yaml")
        file.parent.mkdir(parents=True, exist_ok=True)
        file.write_text(block)
    for name in ("demo", "catalog"):
        file = root / "private" / name / "key"
        file.parent.mkdir(parents=True)
        file.write_text("fictional-" + name)
    for name in ("catalog", "search"):
        repo = root / "services" / name
        repo.mkdir(parents=True)
        (repo / ".gitignore").write_text(".agent-local/\n.env.local\n.sandbox/\n")
        for args in (["init", "-b", "main"], ["add", "."], ["commit", "-m", "fixture"]):
            subprocess.run(["git", "-c", "user.name=Test", "-c", "user.email=test@example.org",
                            *args], cwd=repo, env=env, check=True)

    def wh(*args):
        out = subprocess.run([cli, *args, "--json"], cwd=root, env=env, capture_output=True)
        if b"fictional-" in out.stdout + out.stderr:
            raise RuntimeError("input content leaked")
        if out.returncode:
            raise RuntimeError(out.stdout)
        return json.loads(out.stdout)["items"]

    wh("attach", config, root)
    wh("worktree", "trust", "--apply")
    wh("sync", "--dry-run")
    wh("sync")
    assert len(wh("sync")) == 1
    assert not (root / "services/catalog/.env.local").exists()
    assert (root / "services/search/.env.local").read_text() == "fictional-demo"
    wh("worktree", "add", "catalog", "feat/search")
    link = root / ".worktrees/catalog/feat/search/.agent-local/key"
    assert link.is_symlink() and link.read_text() == "fictional-catalog"
    wh("worktree", "remove", "catalog", "feat/search", "--apply")
    assert not link.is_symlink()
    print("Documented checkout example passed")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as tmp:
        rehearse(Path(sys.argv[1]).resolve(), Path(tmp).resolve())
