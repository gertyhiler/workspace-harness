"""Exercise both operator paths with a disposable SkillsX registry, home and map."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

exe = Path(sys.argv[1]).resolve()
repo = Path(__file__).resolve().parents[2]
with tempfile.TemporaryDirectory() as tmp:
    base = Path(tmp).resolve()
    env = {**os.environ, "HOME": str(base), "WH_HOME": str(base / "state"),
           "XDG_CONFIG_HOME": str(base / "config"), "GIT_CONFIG_NOSYSTEM": "1",
           "GIT_CONFIG_GLOBAL": os.devnull}
    root = base / "studio"
    consumer = base / "consumer"
    shutil.copytree(repo / "skills", consumer / "packages")

    def run(*args, cwd=consumer, code=0):
        p = subprocess.run(args, cwd=cwd, env=env, capture_output=True, text=True, timeout=45)
        assert p.returncode == code, (args, p.stdout[:350], p.stderr[:350])
        return p.stdout

    def wh(*args, cwd=root, code=0):
        return json.loads(run(exe, *args, "--json", cwd=cwd, code=code))["items"]

    run("skillsx", "init")
    run("skillsx", "source", "wh", "--copy-path", "packages")
    for suffix in ("init", "onboard", "audit", "update"):
        skill = "workspace-" + suffix
        run("skillsx", "install", skill, "--source", "wh", "--path", skill)
    run("skillsx", "verify")
    source = consumer / ".agents/skills/workspace-audit"
    gold = repo / "examples/studio/.workspace-harness"
    stage = root / ".workspace-harness"
    wh("init", root, cwd=base)
    assert not wh("discover")
    shutil.copytree(gold, stage, dirs_exist_ok=True)
    project = stage / "projects/magazine.yaml"
    approved = project.read_bytes()
    project.unlink()
    group = stage / "groups/editorial.yaml"
    group.write_bytes(group.read_bytes().split(b"default_project:")[0])
    checkout = root / "apps/magazine"
    checkout.mkdir(parents=True)
    run("git", "init", "-b", "main", cwd=checkout)
    assert any(i.get("proposal") == "unmapped" for i in wh("discover"))
    project.write_bytes(approved)
    shutil.copyfile(gold / "groups/editorial.yaml", group)
    wh("scan")
    assert len(wh("projects")) == 5
    assert wh("resolve", "сайт студии")[0]["id"] == "web"
    assert wh("resolve", "frontend", "--group", "editorial")[0]["id"] == "magazine"
    assert wh("dependencies", "magazine")[0]["id"] == "mail"
    assert any(i.get("current") and i["id"] == "magazine" for i in wh("context", cwd=checkout))
    wh("resolve", "backend", code=4)
    wh("doctor", code=1)
    project.write_bytes(approved + b"\naliases: [newsroom]\n")
    wh("scan")
    assert wh("resolve", "newsroom")[0]["id"] == "magazine"
    project.write_bytes(approved)
    shutil.copyfile(gold / "groups/editorial.yaml", group)
    wh("scan")
    assert all((stage / f.relative_to(gold)).read_bytes() == f.read_bytes()
               for f in gold.rglob("*") if f.is_file())
    (stage / "capabilities.yaml").write_text(
        "capabilities:\n  - {id: workspace-audit, client: codex, kind: skill, version: v1, targets: [workspace]}\n")
    request = wh("sync", "--dry-run", code=5)[0]
    trust = Path(request["trust_file"])
    trust.parent.mkdir(parents=True, exist_ok=True)
    trust.write_text(json.dumps({request["id"]: {
        "source": str(source), "sha256": wh("fingerprint", source)[0]["sha256"]}}))
    plan = wh("sync")[0]
    dest = Path(plan["profile"]) / "codex/skills/workspace-audit/SKILL.md"
    assert dest.read_bytes() == (source / "SKILL.md").read_bytes()
    assert wh("sync", "--dry-run")[0]["changes"] == 0
    assert wh("sync", "--dry-run", cwd=checkout)[0]["changes"] == 0
    wh("sync", "--rollback", plan["journal"])
    assert not dest.exists()
    print("SkillsX x4, inventory, routing, update, gold map, profile and rollback OK")
