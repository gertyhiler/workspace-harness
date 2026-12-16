"""Measure fresh CLI processes against a warm local 200-project map."""
import json
import os
from pathlib import Path
import statistics
import subprocess
import sys
import tempfile
import time

exe = Path(sys.argv[1]).resolve()
with tempfile.TemporaryDirectory() as tmp:
    env = dict(os.environ, WH_HOME=str(Path(tmp) / 'local'))
    root = Path(tmp) / 'studio'
    subprocess.check_output([exe, 'init', root], env=env)
    folder = root / '.workspace-harness'
    (folder / 'groups/apps.yaml').write_text('id: apps\nname: Applications\n')
    for i in range(200):
        (root / str(i)).mkdir()
        (folder / f'projects/p{i}.yaml').write_text(
            f'id: p{i}\nname: App {i}\nrole: app\ngroups: [apps]\npath: "{i}"\ndescription: App {i}\n')
    for mode in sys.argv[2:] or ['context']:
        times = []
        for _ in range(101):
            start = time.perf_counter()
            output = subprocess.check_output([exe, *mode.split()], cwd=root, env=env,
                input=json.dumps(dict(cwd=str(root))).encode())
            times.append((time.perf_counter() - start) * 1000)
        assert b'workspace' in output
        print(mode, 'bytes', len(output), 'median ms', round(statistics.median(times[1:]), 2),
              'p95 ms', round(sorted(times[1:])[94], 2))
