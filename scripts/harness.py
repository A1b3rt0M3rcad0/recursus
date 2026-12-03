#!/usr/bin/env python3
"""Project-local development harness. No application code."""
import json
import os
from pathlib import Path
import shutil
import shlex
import subprocess
import sys
import tempfile
from decimal import Decimal

ROOT = Path(__file__).resolve().parents[1]
LOCAL = ROOT / ".harness"
SKILLS = ROOT / ".agents" / "skills"
MANIFEST = json.loads((ROOT / "harness/sources.json").read_text())
NPM = LOCAL / "npm"
VENV = LOCAL / "venv"
RTK = LOCAL / "rtk"
ALLOWED = {"git status --short", "git status --porcelain", "ls", "ls -la"}

def local_path(path):
    if not path.resolve().is_relative_to(ROOT):
        raise RuntimeError(f"Path escapes project: {path}")
    return path

def env():
    home = local_path(LOCAL / "home")
    home.mkdir(parents=True, exist_ok=True)
    for p in (LOCAL / "cache", LOCAL / "cargo", LOCAL / "tmp", LOCAL / "browser"):
        local_path(p).mkdir(parents=True, exist_ok=True)
    e = os.environ.copy()
    e.update(HOME=str(home), USERPROFILE=str(home),
             XDG_CACHE_HOME=str(LOCAL / "cache"), XDG_CONFIG_HOME=str(home / ".config"),
             XDG_DATA_HOME=str(home / ".local/share"), XDG_STATE_HOME=str(home / ".local/state"),
             CARGO_HOME=str(LOCAL / "cargo"), PIP_CACHE_DIR=str(LOCAL / "cache/pip"),
             npm_config_cache=str(LOCAL / "cache/npm"), npm_config_userconfig=str(home / ".npmrc"),
             npm_config_globalconfig=str(home / "npm-global.conf"),
             npm_config_prefix=str(NPM), npm_config_engine_strict="true",
             RTK_DB_PATH=str(LOCAL / "rtk-history.sqlite3"),
             AGENT_BROWSER_HOME=str(LOCAL / "browser"),
             PUPPETEER_CACHE_DIR=str(LOCAL / "cache/puppeteer"),
             TMPDIR=str(LOCAL / "tmp"), GIT_CONFIG_GLOBAL=os.devnull,
             GIT_CONFIG_NOSYSTEM="1", DISABLE_TELEMETRY="1")
    e["PATH"] = os.pathsep.join(map(str, (NPM / "node_modules/.bin", VENV / "bin", RTK / "bin"))) + os.pathsep + e.get("PATH", "")
    return e

def call(args, *, cwd=ROOT, capture=False, data=None, extra_env=None):
    e = env()
    if extra_env:
        e.update(extra_env)
    return subprocess.run([str(a) for a in args], cwd=cwd, env=e, input=data,
                          text=True, check=True, capture_output=capture)

def tool(name):
    paths = {"graphify": VENV / "bin/graphify", "rtk": RTK / "bin/rtk",
             "skills": NPM / "node_modules/.bin/skills",
             "toon": NPM / "node_modules/.bin/toon",
             "agent-browser": NPM / "node_modules/.bin/agent-browser"}
    p = local_path(paths[name])
    if not p.is_file():
        raise RuntimeError(f"{name} missing; run bootstrap")
    return p

def clone(name, spec):
    p = local_path(LOCAL / "sources" / name)
    if not p.exists():
        p.mkdir(parents=True)
        call(["git", "init", "-q", p])
    if not (p / ".git").exists():
        raise RuntimeError(f"Not a managed checkout: {p}")
    try:
        current = call(["git", "rev-parse", "HEAD"], cwd=p, capture=True).stdout.strip()
    except subprocess.CalledProcessError:
        current = ""
    if current != spec["rev"]:
        if current and call(["git", "status", "--porcelain"], cwd=p, capture=True).stdout.strip():
            raise RuntimeError(f"Modified upstream checkout: {p}")
        call(["git", "fetch", "--depth=1", "https://github.com/" + spec["repo"] + ".git", spec["rev"]], cwd=p)
        call(["git", "checkout", "--detach", spec["rev"]], cwd=p)
    assert call(["git", "rev-parse", "HEAD"], cwd=p, capture=True).stdout.strip() == spec["rev"]
    if call(["git", "status", "--porcelain"], cwd=p, capture=True).stdout.strip():
        raise RuntimeError(f"Dirty upstream checkout: {p}")
    return p

def tree_bytes(p):
    return {str(f.relative_to(p)): f.read_bytes() for f in p.rglob("*") if f.is_file()}

def install_skill(src, checkout):
    target = local_path(SKILLS / src.name)
    if not (src / "SKILL.md").is_file():
        raise RuntimeError(f"Missing upstream skill: {src}")
    if target.exists():
        if target.is_symlink() or tree_bytes(target) != tree_bytes(src):
            raise RuntimeError(f"Skill differs; review before replacing: {target}")
    else:
        shutil.copytree(src, target)
    # Source checkout retains the complete upstream license. Do not vendor into Git.

def bootstrap():
    if not ((3, 11, 5) <= sys.version_info[:3] < (3, 15)):
        raise RuntimeError("Python 3.11.5–3.14 required")
    if int(call(["node", "--version"], capture=True).stdout.lstrip("v").split(".")[0]) < 24:
        raise RuntimeError("Node.js 24+ required")
    # Resolve actual Rust binaries before using isolated HOME; do not install a global toolchain.
    rustup = shutil.which("rustup")
    cargo = shutil.which("cargo")
    rustc = shutil.which("rustc")
    if rustup:
        cargo = subprocess.check_output([rustup, "which", "cargo"], text=True).strip()
        rustc = subprocess.check_output([rustup, "which", "rustc"], text=True).strip()
    if not cargo or not rustc:
        raise RuntimeError("Existing Rust/Cargo >=1.91 required")
    local_path(SKILLS).mkdir(parents=True, exist_ok=True)
    for name, spec in MANIFEST["sources"].items():
        checkout = clone(name, spec)
        for rel in spec["skills"]:
            install_skill(checkout / rel, checkout)
    if not (VENV / "bin/python").exists():
        call([sys.executable, "-m", "venv", local_path(VENV)])
    call([VENV / "bin/python", "-m", "pip", "install", LOCAL / "sources/graphify"])
    local_path(NPM).mkdir(parents=True, exist_ok=True)
    pkg = {"name": "recursos-dev-harness", "private": True, "dependencies": MANIFEST["npm"]}
    package = NPM / "package.json"
    changed = not package.exists() or json.loads(package.read_text()) != pkg
    if changed:
        package.write_text(json.dumps(pkg, indent=2) + "\n")
    call(["npm", "ci" if not changed and (NPM / "package-lock.json").exists() else "install", "--no-audit", "--no-fund"], cwd=NPM)
    call([cargo, "install", "--locked", "--path", LOCAL / "sources/rtk", "--root", RTK, "--bin", "rtk"], extra_env={"RUSTC":rustc})
    call([tool("agent-browser"), "install"])
    doctor()

def doctor():
    errors = []
    for name, spec in MANIFEST["sources"].items():
        try:
            checkout = LOCAL / "sources" / name
            actual = call(["git", "rev-parse", "HEAD"], cwd=checkout, capture=True).stdout.strip()
            if actual != spec["rev"]:
                raise RuntimeError("revision mismatch")
            for rel in spec["skills"]:
                target = local_path(SKILLS / Path(rel).name)
                if not (target / "SKILL.md").is_file() or tree_bytes(target) != tree_bytes(checkout / rel):
                    raise RuntimeError(f"skill missing or modified: {target.name}")
            print("OK source", name)
        except (OSError, RuntimeError, subprocess.CalledProcessError) as exc:
            errors.append(f"{name}: {exc}")
    for name in ("graphify", "skills", "toon", "agent-browser", "rtk"):
        try:
            call([tool(name), "--help"], capture=True)
            print("OK executable", name)
        except (OSError, RuntimeError, subprocess.CalledProcessError) as exc:
            errors.append(f"{name}: {exc}")
    if errors:
        raise RuntimeError("\n".join(errors))

def exact_json(s):
    def unique(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                raise ValueError("duplicate key")
            result[key] = value
        return result
    def invalid(s):
        raise ValueError(s)
    return json.loads(s, parse_float=Decimal, parse_int=int, parse_constant=invalid, object_pairs_hook=unique)

def same(a, b):
    if type(a) is not type(b):
        return False
    if isinstance(a, dict):
        return a.keys() == b.keys() and all(same(a[k], b[k]) for k in a)
    if isinstance(a, list):
        return len(a) == len(b) and all(same(x, y) for x, y in zip(a,b))
    return a == b

def compact(raw):
    try:
        original = exact_json(raw)
        encoded = call([tool("toon"), "--encode"], capture=True, data=raw).stdout
        decoded = call([tool("toon"), "--decode"], capture=True, data=encoded).stdout
        if same(original, exact_json(decoded)) and len(encoded) < len(raw):
            return encoded
    except (ValueError, RuntimeError, OSError, subprocess.CalledProcessError):
        pass
    return raw

def hook(mode, payload):
    cwd = Path(payload.get("cwd", ROOT)).resolve()
    if not cwd.is_relative_to(ROOT):
        return
    if mode == "session":
        print(json.dumps({"hookSpecificOutput":{"hookEventName":payload.get("hook_event_name","SessionStart"),
            "additionalContext":"RECURSOS: Ponytail ULTRA sempre; Caveman conciso sem perda de fatos. Graphify primeiro em pesquisa de código. TOON somente via wrapper reversível e opt-in; JSON original preservado. RTK somente visão geral autorizada. Leia AGENTS.md. Se doctor falhar, informe e execute bootstrap só quando autorizado."}}))
    elif mode == "rtk":
        command = payload.get("tool_input", {}).get("command", "")
        if command.strip() not in ALLOWED or os.environ.get("RECURSOS_RAW") == "1":
            return
        try:
            result = call([tool("rtk"), "hook", "codex"], cwd=cwd, capture=True, data=json.dumps(payload))
            if not result.stdout.strip():
                return
            response = json.loads(result.stdout)
            output = response.get("hookSpecificOutput", {})
            updated = output.get("updatedInput", {})
            rewritten = shlex.split(updated.get("command", ""))
            # Only wrap a known native RTK rewrite; never pass shell metacharacters.
            if not rewritten or Path(rewritten[0]).name != "rtk" or rewritten[1:] != shlex.split(command):
                return
            updated["command"] = shlex.join([sys.executable, str(ROOT / "scripts/harness.py"), "run", "rtk", *rewritten[1:]])
            print(json.dumps(response))
        except (OSError, RuntimeError, ValueError, TypeError, subprocess.CalledProcessError):
            pass # fail open; original command and native approval stay intact

def selftest():
    assert same(exact_json('{"id":"001","v":1.2}'), exact_json('{"v":1.2,"id":"001"}'))
    assert not same(exact_json('true'), exact_json('1'))
    assert not same(exact_json('9007199254740993'), exact_json('9007199254740992'))
    assert not same(exact_json('{"a":null}'), exact_json('{}'))
    try:
        exact_json('{"a":1,"a":2}')
    except ValueError:
        pass
    else:
        raise AssertionError("duplicate keys accepted")
    assert "go test ./..." not in ALLOWED and "git diff" not in ALLOWED
    print("OK policy self-test")

def smoke():
    doctor()
    selftest()
    raw = json.dumps([{"id":f"{i:04}","amount":"123.45","active":True} for i in range(40)])
    encoded = compact(raw)
    assert encoded != raw, "TOON did not compress valid tabular fixture"
    assert same(exact_json(raw), exact_json(call([tool("toon"), "--decode"], data=encoded, capture=True).stdout))
    print("OK TOON round-trip")
    call([tool("rtk"), "--version"])
    with tempfile.TemporaryDirectory(dir=LOCAL) as tmp:
        fixture = Path(tmp)
        call(["git", "init", "-q", "."], cwd=fixture)
        call([tool("rtk"), "git", "status", "--short"], cwd=fixture)
        (fixture / "demo.py").write_text("def alpha():\n    return 1\n\ndef beta():\n    return alpha()\n")
        call([tool("graphify"), "update", "."], cwd=fixture)
        call([tool("graphify"), "query", "alpha"], cwd=fixture)
    browser = tool("agent-browser")
    try:
        call([browser, "open", "data:text/html,<title>RECURSOS smoke</title><h1>RECURSOS</h1>"])
        assert "RECURSOS" in call([browser, "snapshot"], capture=True).stdout
    finally:
        call([browser, "close"])
    print("OK browser, graph, RTK, TOON and policy smoke")

def main():
    args = sys.argv[1:]
    if args == ["bootstrap"]:
        bootstrap()
    elif args == ["doctor"]:
        doctor()
    elif args == ["smoke"]:
        smoke()
    elif args == ["selftest"]:
        selftest()
    elif len(args) >= 2 and args[0] == "run":
        call([tool(args[1]), *args[2:]], cwd=local_path(Path.cwd()))
    elif len(args) == 2 and args[0] == "toon":
        print(compact(Path(args[1]).read_text()), end="")
    elif len(args) == 2 and args[0] == "hook":
        try:
            hook(args[1], json.load(sys.stdin))
        except (ValueError, OSError, RuntimeError, TypeError):
            return
    else:
        raise RuntimeError("Usage: bootstrap | doctor | smoke | selftest | run TOOL ... | toon FILE")

if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, OSError, subprocess.CalledProcessError) as exc:
        print(exc, file=sys.stderr)
        sys.exit(1)
