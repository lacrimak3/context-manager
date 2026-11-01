#!/usr/bin/env python3
"""Exercise independent CLI processes and optionally compare a reference executable."""
import argparse
import json
import math
import os
from pathlib import Path
import select
import shutil
import subprocess
import tempfile
import urllib.parse
import urllib.request

parser = argparse.ArgumentParser()
parser.add_argument("binary", nargs="?", default="ctm")
parser.add_argument("--reference")
parser.add_argument("--results-dir")
args = parser.parse_args()

def compare(a, b, location="result"):
    if isinstance(a, float) and isinstance(b, (float, int)):
        assert math.isclose(a, b, rel_tol=1e-10, abs_tol=1e-12), (location, a, b)
    elif isinstance(a, dict) and isinstance(b, dict):
        assert a.keys() == b.keys(), (location, a.keys(), b.keys())
        for k in a:
            compare(a[k], b[k], f"{location}.{k}")
    elif isinstance(a, list) and isinstance(b, list):
        assert len(a) == len(b), (location, len(a), len(b))
        for i, (x, y) in enumerate(zip(a, b)):
            compare(x, y, f"{location}[{i}]")
    else:
        assert a == b, (location, a, b)

def exercise(binary, root, memory, name):
    private = root / name
    relocated = root / (name + "-bin") / "ctm"
    relocated.parent.mkdir()
    shutil.copy2(binary, relocated)
    binary = relocated
    env = os.environ.copy()
    env.update(CTM_HOME=str(private), CTM_SCOPE="alpha,shared")
    default_model = Path.home() / ".ctm/system/kiwi/v0.24.0/model"
    if "KIWI_MODEL_PATH" not in env and (default_model / "default.dict").is_file():
        env["KIWI_MODEL_PATH"] = str(default_model)
    native = Path.home() / ".local/lib/libkiwi.so"
    if native.is_file():
        env.setdefault("KIWI_LIBRARY_PATH", str(native))
    def command(arguments, success=True, alternate=None):
        result = subprocess.run([str(binary), *arguments], env=alternate or env, cwd=root, text=True, capture_output=True, timeout=90)
        assert (result.returncode == 0) == success, (arguments, result.returncode, result.stdout, result.stderr)
        return result
    def run(*arguments):
        return json.loads(command([*arguments, "--json"]).stdout)
    def write(path, content):
        file = memory / path
        file.parent.mkdir(parents=True, exist_ok=True)
        file.write_text(content, encoding="utf-8")
    guide = run("guide")
    assert not private.exists()
    for arguments in ([], ["exit"], ["web", "--json"], ["setup", "--scope", "alpha"], ["read", "x", "--home", "x"], ["search", "x", "--limit", "0"]):
        assert command(arguments, False).returncode == 2
    private.mkdir(parents=True)
    write("shared/preferences.md", "---\naliases: [선호]\n---\n# Preferences\n공용 기억을 참고한다.\n")
    write("shared/한국어.md", "# 한글\n")
    write("workspaces/alpha/design.md", "---\ntitle: Search decisions\naliases: [설계, Architecture]\ntags: [go, 한국어]\nowner:\n  name: agent\n---\n# Design\n## 검색 규칙\n기억을 검색하고 이전 결정을 확인한다. node.js C++ read_yaml_frontmatter HTTPServer getUserId\n### 예시\n본문 예시\n## 다른 내용\n나머지\n")
    write("workspaces/alpha/overview.md", "# Overview\n[[설계#검색 규칙|검색 기준]]\n[공용](../../shared/preferences.md)\n[설계 원문][design]\n[한글](../../shared/한국어.md)\n\n[design]: ./design.md\n\n`[[fake-inline]]`\n\n~~~md\n[[fake-fenced]]\n~~~\n")
    write("workspaces/beta/design.md", "---\naliases: [설계]\n---\n# Beta\nexclusiveBeta zebra\n")
    write("system/private.md", "# Private\ninternalsentinel\n")
    server = subprocess.Popen([str(binary), "web", "--home", str(memory), "--port", "0"], env=env, cwd=root, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    try:
        assert select.select([server.stdout], [], [], 90)[0], "server startup timeout"
        url = server.stdout.readline().strip()
        assert url.startswith("http://"), (url, server.poll(), server.stderr.read() if server.poll() is not None else "")
        ready = run("status")
        assert ready["pid"] == server.pid and ready["generation"] == 1
        info = run("info")
        assert info["home"] == str(memory)
        results = {"guide": guide, "setup": run("setup"), "info": info}
        commands = [["list"], ["list", "--scope", "all"], ["list", "--scope", "alpha"], ["read", "Architecture"], ["read", "설계#검색 규칙"], ["read", "overview"], ["resolve", "./design.md#검색 규칙", "--from", "workspaces/alpha/overview.md"], ["links", "overview"], ["backlinks", "설계"], ["check"], ["resolve", "system/private.md", "--scope", "all"], ["tokens", "기억을 read_yaml_frontmatter getUserId HTTPServer C++ C# node.js BM25 src/foo.py token token"]]
        commands += [["search", term, "--content"] for term in ["기억을", "node.js", "C++", "read_yaml_frontmatter", "HTTPServer", "internalsentinel", "exclusiveBeta"]]
        commands += [["search", "exclusiveBeta", "--scope", "all"], ["search", "node.js C++", "--all-terms"]]
        for arguments in commands:
            results[" ".join(arguments)] = run(*arguments)
        assert len(results["links overview"]) == 4
        assert results["check"]["ok"]
        assert results["search internalsentinel --content"] == []
        assert results["search exclusiveBeta --content"] == []
        assert len(results["search exclusiveBeta --scope all"]) == 1
        assert run("status")["generation"] == 1
        duplicate = command(["web", "--port", "0"], False)
        assert "이미 실행 중" in duplicate.stderr
        invalid_scope = dict(env, CTM_SCOPE="../invalid")
        for arguments in (["guide", "--json"], ["info", "--json"], ["setup", "--json"]):
            command(arguments, alternate=invalid_scope)
        def api(operation, **params):
            with urllib.request.urlopen(url + "/api/viewer/" + operation + "?" + urllib.parse.urlencode(params), timeout=30) as response:
                return json.load(response)
        compare(api("read", path="workspaces/alpha/overview.md"), results["read overview"])
        pages = api("help")["commands"]
        assert len(pages) == 13
        for page in pages:
            help_text = command([*page.split()[1:], "-h"]).stdout
            assert api("help", command=page)["content"] == help_text, (page, repr(api("help", command=page)["content"]), repr(help_text))
        write("shared/added.md", "# Added\nrebuildsentinel\n")
        run("refresh")
        assert run("search", "rebuildsentinel")[0]["path"] == "shared/added.md"
        write("workspaces/alpha/invalid.md", "---\ntags: [broken\n---\n# Invalid\n[[missing-document]]\n")
        run("refresh")
        diagnostics = run("check")["diagnostics"]
        assert {d["kind"] for d in diagnostics} >= {"invalid_frontmatter", "missing"}
        return results
    finally:
        server.terminate()
        try:
            server.communicate(timeout=30)
        except subprocess.TimeoutExpired:
            server.kill()
            server.communicate()
        result = command(["search", "기억", "--json"], False)
        assert "ctm web" in result.stdout

with tempfile.TemporaryDirectory(prefix="ctm-behavior-") as temporary:
    root = Path(temporary)
    memory = root / "chosen memory"
    binary = Path(args.binary).resolve()
    expected = None
    if args.reference:
        expected = exercise(Path(args.reference).resolve(), root, memory, "reference")
        if args.results_dir:
            destination = Path(args.results_dir)
            destination.mkdir(parents=True, exist_ok=True)
            (destination / "reference.json").write_text(json.dumps(expected, ensure_ascii=False, indent=2))
        shutil.rmtree(memory)
    actual = exercise(binary, root, memory, "go")
    if args.results_dir:
        destination = Path(args.results_dir)
        destination.mkdir(parents=True, exist_ok=True)
        (destination / "go.json").write_text(json.dumps(actual, ensure_ascii=False, indent=2))
    if expected is not None:
        compare(actual, expected)
        print(f"Reference parity passed: {len(actual)} command results, including HTML, relationships, Korean tokens and BM25 scores.")
    print("CLI/HTTP checks passed: startup, shared process, custom home, scopes, embedded guides/help, search, refresh, diagnostics, disconnection.")
