"""Contributor checks for trusted contributor fixtures, not the production loader."""
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import unittest
from zipfile import ZipFile, ZipInfo

ROOT = Path(__file__).resolve().parents[2]
DEMO = ROOT / "examples/studio"
MAP = DEMO / ".workspace-harness"
ARCHIVE = ROOT / "dist/spec.zip"


def require(ok, message):
    if not ok:
        raise ValueError(message)


def parse(raw):
    import yaml

    class Loader(yaml.SafeLoader):
        def construct_mapping(self, node, deep=False):
            keys = [k.value for k, _ in node.value]
            require(len(keys) == len(set(keys)) and "<<" not in keys, "duplicate or merge")
            return super().construct_mapping(node, deep)

    for token in yaml.scan(raw):
        require(not isinstance(token, (yaml.tokens.AnchorToken, yaml.tokens.AliasToken,
                                       yaml.tokens.TagToken)), "alias or tag")
    return yaml.load(raw, Loader)


def fixture():
    return [(kind, parse(p.read_text(encoding="utf-8")))
            for kind, pattern in (("workspace", "workspace.yaml"),
                                  ("group", "groups/**/*.yaml"),
                                  ("project", "projects/**/*.yaml"))
            for p in sorted(MAP.glob(pattern))]


def validate(records):
    from jsonschema import Draft202012Validator as Validator
    objects = {"workspace": {}, "group": {}, "project": {}}
    validators = {}
    for kind in objects:
        p = ROOT / "schemas" / (kind + ".schema.json")
        schema = json.loads(p.read_text(encoding="utf-8"))
        Validator.check_schema(schema)
        validators[kind] = Validator(schema)
    ids, paths = set(), set()
    for kind, item in records:
        validators[kind].validate(item)
        key = item["id"]
        require(key not in ids, "duplicate id")
        ids.add(key)
        objects[kind][key] = item
        links = item.get("instructions", []) + [
            k["path"] for k in item.get("knowledge", []) if "path" in k]
        for link in links:
            p = (DEMO / link).resolve()
            require(p.is_relative_to(DEMO) and p.is_file(), "invalid pointer")
    require(len(objects["workspace"]) == 1, "one workspace")
    ws = next(iter(objects["workspace"].values()))
    groups, projects = objects["group"], objects["project"]
    if "default_group" in ws:
        require(ws["default_group"] in groups, "unknown default")
    for key, group in groups.items():
        cur, seen = key, set()
        while cur:
            require(cur in groups and cur not in seen, "parent missing or cyclic")
            seen.add(cur)
            cur = groups[cur].get("parent")
        if "default_project" in group:
            target = projects.get(group["default_project"], {})
            require(key in target.get("groups", []), "invalid default")
    for item in projects.values():
        p = (DEMO / item["path"]).resolve()
        require(p.is_relative_to(DEMO) and p.is_dir() and p not in paths, "checkout")
        paths.add(p)
        require(set(item["groups"]) <= groups.keys(), "unknown group")
        require(set(item.get("dependencies", [])) <= projects.keys(), "unknown edge")
    return projects


def sources():
    for name in ("README.md", "README.ru.md", "LICENSE",
                 "ROADMAP.md", "SECURITY.md", "CONTRIBUTING.md",
                 "CHANGELOG.md", "CODE_OF_CONDUCT.md", "SUPPORT.md"):
        yield ROOT / name
    for area in ("docs", "schemas", "examples/studio", "skills"):
        for p in sorted((ROOT / area).rglob("*")):
            require(not p.is_symlink(), "unexpected symlink")
            if p.is_file() and p.suffix in {".md", ".json", ".yaml"}:
                yield p


def check():
    for p in [*sources(), ROOT / "AGENTS.md", ROOT / ".agents/AGENTS.md"]:
        s = p.read_text(encoding="utf-8")
        require(s.endswith("\n") and not re.search(r"[ \t]+$", s, re.M), str(p))
        if p.suffix == ".json":
            require(s == json.dumps(json.loads(s), indent=2) + "\n", "run make fmt")
        if p.suffix == ".md":
            for link in re.findall(r"\]\(([^)]+)\)", s):
                if not link.startswith("https://"):
                    target = (p.parent / link.split("#")[0]).resolve()
                    require(target.is_relative_to(ROOT) and target.exists(), f"{p}: {link}")
            for snippet in re.findall(r"\x60{3}json\n(.*?)\n\x60{3}", s, re.S):
                json.loads(snippet)
    print("Validated documents, schemas and projects:", ", ".join(validate(fixture())))


def build():
    check()
    ARCHIVE.parent.mkdir(exist_ok=True)
    with ZipFile(ARCHIVE, "w") as archive:
        for p in sources():
            entry = ZipInfo(p.relative_to(ROOT).as_posix())
            entry.create_system = 3
            entry.external_attr = 0o100644 << 16
            archive.writestr(entry, p.read_bytes().replace(b"\r\n", b"\n"))
    print("Built dist/spec.zip")


def main(action):
    if action == "doctor":
        exe = ROOT / ".venv" / ("Scripts/python.exe" if os.name == "nt" else "bin/python")
        if not exe.is_file() or subprocess.call([str(exe), "-c", "import yaml, jsonschema"]):
            raise SystemExit("Missing dependencies. Run make setup.")
        print("Contributor environment ready")
    elif action == "dev":
        for item in validate(fixture()).values():
            print(item["id"], item["path"], item["description"])
    elif action == "fmt":
        for p in (ROOT / "schemas").glob("*.json"):
            raw = json.loads(p.read_text(encoding="utf-8"))
            p.write_text(json.dumps(raw, indent=2) + "\n", encoding="utf-8")
    elif action == "build":
        build()
    elif action == "clean":
        for name in ("spec.zip", "wh", "wh.exe", "linux-tests", "tests.exe", "wh-linux"):
            (ARCHIVE.parent / name).unlink(missing_ok=True)
    elif action in {"check", "test", "verify"}:
        if action != "test":
            check()
        if action != "check":
            suite = unittest.defaultTestLoader.discover(str(Path(__file__).parent))
            if not unittest.TextTestRunner().run(suite).wasSuccessful():
                raise SystemExit(1)
    else:
        raise SystemExit("Unknown action")


if __name__ == "__main__":
    main(sys.argv[1])
