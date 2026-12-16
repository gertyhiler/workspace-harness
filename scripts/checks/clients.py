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
        args = ["opencode", "--standalone","--print-logs","--log-level","debug", "run", "-m", "probe/test", "ping"]
    bodies.clear()
    try:
        proc = subprocess.run(args, cwd=cwd, env=env, capture_output=True, timeout=25)
        diagnostic = (proc.stderr + proc.stdout).decode(errors="replace")
    except subprocess.TimeoutExpired:
        diagnostic = "timeout"
    counts = [b.count(b"[WH workspace]") for b in bodies]
    print(client, "marker counts in local requests:", counts, flush=True)
    if not counts or max(counts) != 1:
        print("\n".join(l[:1400] for l in diagnostic.splitlines() if "failed to load plugin" in l.lower())[-1200:]); print(diagnostic[-300:])
        raise SystemExit(1)


if __name__ == "__main__":
    server = ThreadingHTTPServer(("127.0.0.1", 0), Stub)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    for name in sys.argv[2:] or ["codex", "opencode"]:
        with tempfile.TemporaryDirectory() as folder:
            test(name, Path(sys.argv[1]).resolve(), Path(folder).resolve())
    server.shutdown()
