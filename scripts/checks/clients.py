"""Check installed clients against a loopback model stub in a disposable home."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading

bodies = []


class Stub(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_POST(self):
        data = self.rfile.read(int(self.headers.get("Content-Length", "0")))
        bodies.append(data)
        self.send_response(400)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b'{"error":{"message":"probe captured","type":"invalid_request_error"}}')


def test(client, exe, tmp):
    env = {k: os.environ[k] for k in ("PATH", "SystemRoot", "LANG") if k in os.environ}
    for k, rel in dict(HOME="home", USERPROFILE="home", CODEX_HOME="home/.codex",
                       WH_HOME="wh", XDG_CONFIG_HOME="home/.config", XDG_STATE_HOME="state",
                       XDG_CACHE_HOME="cache", XDG_DATA_HOME="data", TMPDIR="tmp").items():
        (tmp / rel).mkdir(parents=True, exist_ok=True)
        env[k] = str(tmp / rel)
    env.update(OPENCODE_DISABLE_AUTOUPDATE="true", OPENCODE_DISABLE_MODELS_FETCH="true")
    cwd = tmp / "workspace"
    subprocess.run([exe, "init", cwd], env=env, check=True, capture_output=True)
    subprocess.run([exe, "adapter", "install", client, "--apply"], env=env, check=True, capture_output=True)
    url = f"http://127.0.0.1:{server.server_port}/v1"
    if client == "codex":
        cfg = Path(env["CODEX_HOME"]) / "config.toml"
        cfg.write_text(f'''model = "gpt-5"
model_provider = "probe"
[model_providers.probe]
name = "Probe"
base_url = "{url}"
wire_api = "responses"
[projects.{json.dumps(str(cwd))}]
trust_level = "trusted"
''')
        args = ["codex", "exec", "--dangerously-bypass-hook-trust", "--skip-git-repo-check", "--ephemeral", "--sandbox", "read-only", "ping"]
    else:
        cfg = Path(env["XDG_CONFIG_HOME"]) / "opencode/opencode.json"
        cfg.write_text(json.dumps({"provider": {"probe": {"npm": "@ai-sdk/openai-compatible",
            "name": "Probe", "options": {"baseURL": url, "apiKey": "test"},
            "models": {"test": {"name": "Test"}}}}}))
        version = subprocess.check_output(["opencode", "--version"], cwd=cwd, env=env, text=True).strip()
        legacy = version.startswith("1.")
        listing = ["agent", "list"] if legacy else ["debug", "agents"]
        flags = [] if legacy else ["--standalone"]
        args = ["opencode", *flags, "--print-logs"]
        loaded = subprocess.run([*args, *listing], cwd=cwd, env=env, capture_output=True, timeout=120)
        check_load(loaded)
        loaded.check_returncode()
        args += ["run", "-m", "probe/test", "ping"]
    probe(args, cwd, env, 1)
    if client == "opencode":
        outside = tmp / "unrelated"
        outside.mkdir()
        probe(args, outside, env, 0)


def check_load(proc):
    if b"failed to load plugin" in (proc.stderr + proc.stdout).lower():
        raise SystemExit(f"plugin load failed (exit {proc.returncode})")


def check_opencode(requests, expected):
    main = []
    for body in requests:
        request = json.loads(body)
        messages = request["messages"]
        users = [m["content"] for m in messages if m["role"] == "user"]
        # The 1.x title generator also receives ping, but has no tools.
        if request.get("tools") and users == ["ping"]:
            main.append(sum(m["content"].count("[WH workspace]") for m in messages
                            if m["role"] == "system"))
        if body.count(b"[WH workspace]") > expected:
            raise SystemExit("unexpected WH marker in OpenCode request")
    if not main or any(count != expected for count in main):
        raise SystemExit(f"expected {expected} WH markers in each main OpenCode prompt, got {main}")


def probe(args, cwd, env, expected):
    bodies.clear()
    # The model stub deliberately rejects requests. Agent discovery must exit zero.
    proc = subprocess.run(args, cwd=cwd, env=env, capture_output=True, timeout=25)
    check_load(proc)
    counts = [b.count(b"[WH workspace]") for b in bodies]
    print(args[0], cwd.name, "marker counts in local requests:", counts, flush=True)
    if args[0] == "opencode":
        check_opencode(bodies, expected)
    elif not counts or max(counts) != expected:
        raise SystemExit(f"expected a local request with a maximum of {expected} markers")


if __name__ == "__main__":
    server = ThreadingHTTPServer(("127.0.0.1", 0), Stub)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    for name in sys.argv[2:] or ["codex", "opencode"]:
        with tempfile.TemporaryDirectory() as folder:
            test(name, Path(sys.argv[1]).resolve(), Path(folder).resolve())
    server.shutdown()
