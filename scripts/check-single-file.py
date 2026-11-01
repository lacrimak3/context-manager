#!/usr/bin/env python3
"""Check relocation and embedded documents with normally installed native dependencies."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

source = Path(sys.argv[1] if len(sys.argv) > 1 else "ctm").resolve()
dependencies = subprocess.run(["ldd", str(source)], text=True, capture_output=True, check=True).stdout
assert "not found" not in dependencies, dependencies
with tempfile.TemporaryDirectory(prefix="ctm-single-file-") as temporary:
    root = Path(temporary)
    binary = root / "ctm"
    shutil.copy2(source, binary)
    home = root / "home"
    home.mkdir()
    env = os.environ.copy()
    for name in ("LD_LIBRARY_PATH", "LD_PRELOAD", "KIWI_LIBRARY_PATH", "KIWI_MODEL_PATH", "KIWI_RS_CACHE_DIR", "CTM_SCOPE"):
        env.pop(name, None)
    env.update(HOME=str(home), CTM_HOME=str(home / ".ctm"), XDG_CACHE_HOME=str(home / ".cache"))
    for arguments in (["--help"], ["guide"], ["guide", "links"], ["guide", "setup", "--json"]):
        result = subprocess.run([str(binary), *arguments], cwd=root, env=env, text=True, capture_output=True, check=True)
        assert result.stdout.strip()
        if arguments[:2] == ["guide", "setup"]:
            assert "## CTM 사용법" in json.loads(result.stdout)["content"]
    assert not (home / ".ctm/system").exists()
    assert sorted(path.name for path in root.iterdir()) == ["ctm", "home"]
print("Copied executable uses installed native dependencies and embedded documents from an empty home.")
