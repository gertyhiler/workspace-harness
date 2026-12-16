"""Probe native visibility without credentials or project-local config."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

exe = Path(sys.argv[1]).resolve()
with tempfile.TemporaryDirectory() as folder:
    base = Path(folder).resolve()
    env = {"PATH": os.environ["PATH"], "HOME": str(base), "USERPROFILE": str(base),
           "WH_HOME": str(base / "wh"), "XDG_CONFIG_HOME": str(base / ".config"),
           "OPENCODE_DISABLE_AUTOUPDATE": "true", "OPENCODE_DISABLE_MODELS_FETCH": "true"}
    root = base / "example"
    shutil.copytree(Path(__file__).resolve().parents[2] / "examples/studio", root)
    other = base / "other"
    config = root / ".workspace-harness"

    def run(*args, cwd=root):
        p = subprocess.run(args, env=env, cwd=cwd, capture_output=True, text=True, timeout=25)
        if p.returncode:
            raise RuntimeError(p.stderr[-380:])
        return p.stdout

    run(exe, "attach", config, root)
    run(exe, "init", other)
    mcp = base / "server"
    mcp.mkdir()
    (mcp / "server.json").write_text(json.dumps(dict(command=sys.executable, args=["--version"])))
    role = base / "role"
    role.mkdir()
    (role / "inspector.md").write_text("---\ndescription: Synthetic role\nmode: subagent\n---\nReview the fixture.\n")
    entries = []
    sources = {}
    for client, kind, name, source in [
        ("codex", "mcp", "demo", mcp), ("opencode", "role", "inspector", role)
    ]:
        entries.append(dict(client=client, kind=kind, id=name, version="v1", targets=["workspace", "project:web"]))
        sources[f"workspace/{client}/{kind}/{name}@v1"] = dict(
            source=str(source), sha256=json.loads(run(exe, "fingerprint", source, "--json"))["items"][0]["sha256"])
    target = root / "apps/travel"
    excluded = root / "apps/magazine"
    sources.update({k.replace("workspace/", "project-web/"): v for k, v in sources.items()})
    (config / "capabilities.yaml").write_text(json.dumps({"capabilities": entries}))
    preview = subprocess.run([exe, "sync", "--dry-run", "--json"], env=env, cwd=root, capture_output=True)
    assert preview.returncode == 5
    trust = Path(json.loads(preview.stdout)["items"][0]["trust_file"])
    trust.parent.mkdir(exist_ok=True, parents=True)
    trust.write_text(json.dumps(sources))
    first = json.loads(run(exe, "sync", "--json"))["items"][0]
    assert first["changes"] == 2
    assert json.loads(run(exe, "sync", "--json"))["items"][0]["changes"] == 0
    second = json.loads(run(exe, "sync", "--json", cwd=target))["items"][0]
    assert second["changes"] == 2
    for cwd in (root, target, excluded, other):
        m = run(exe, "launch", "codex", "mcp", "list", "--json", cwd=cwd)
        assert any(entry["name"] == "demo" for entry in json.loads(m)) == (cwd in (root, target))
        agents = run(exe, "launch", "opencode", "--standalone", "debug", "agents", cwd=cwd)
        assert ("inspector" in agents) == (cwd in (root, target)), agents[:160]
    run(exe, "sync", "--rollback", second["journal"], cwd=target)
    run(exe, "sync", "--rollback", first["journal"])
    print("Scoped Codex MCP, OpenCode role, no-op sync, rollback: OK")
