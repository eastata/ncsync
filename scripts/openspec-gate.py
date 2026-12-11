#!/usr/bin/env python3
"""Small cooperative OpenSpec gate: scoped workers, captured checks, honest review."""

import argparse
import contextlib
import fcntl
import fnmatch
import hashlib
import json
import os
import re
import shlex
import signal
import subprocess
import sys
import tempfile
import time
from pathlib import Path
from urllib.parse import urlencode

sys.dont_write_bytecode = True
try:
    from workflow_paths import contains_private_path, normalize_paths
except ModuleNotFoundError:
    from scripts.workflow_paths import contains_private_path, normalize_paths

ROOT = Path(__file__).resolve().parent.parent
TASK_AGENT = ("ops-task", "openai/gpt-6-luna-flex")
WORKER_STEPS = 24
MAX_ATTEMPTS = 6
MAX_LAUNCHES = 61
MAX_PROMPT = 8000
CHECK_TIMEOUT = 900
DOCS_CHECK = "scripts/check-docs.sh"
DOCS_ACCEPTANCE = ("Compare the proposal and implemented changes with `docs/`; "
                   "update affected guides or record why no update is needed; build the site.")
COMMON_CHECKS = {"go vet ./...", "make lint", "make workflow-test"}
DECISIONS = {"plan": "READY_FOR_REVIEW", "review": "APPROVED", "apply": "COMPLETED"}
NEXT = {"plan": "review", "review": "apply", "apply": "archive"}
CONTROL_PATTERNS = (
    ".agents/*", "*/.agents/*", ".opencode/*", "*/.opencode/*",
    "opencode.json*", "*/opencode.json*", "AGENTS.md", "*/AGENTS.md",
    "CLAUDE.md", "*/CLAUDE.md", "scripts/openspec-gate.py",
    "scripts/test_openspec_gate.py", "scripts/workflow_paths.py", "Makefile", "openspec/*",
)


class GateError(Exception):
    pass


def require(condition, message):
    if not condition:
        raise GateError(message)


def nonempty(value):
    return isinstance(value, str) and bool(value.strip())


def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True).encode()).hexdigest()


def command_json(args):
    try:
        return json.loads(subprocess.run(args, cwd=ROOT, capture_output=True, text=True,
                                         check=True, timeout=30).stdout)
    except (OSError, subprocess.SubprocessError, ValueError) as exc:
        raise GateError(f"cannot verify {' '.join(args[:2])}") from exc


def session_info(sid, worker=False):
    require(isinstance(sid, str) and re.fullmatch(r"ses_[A-Za-z0-9]+", sid), "invalid session ID")
    data = command_json(["opencode", "api", "get", f"/api/session/{sid}"]).get("data")
    require(isinstance(data, dict) and data.get("location", {}).get("directory") == str(ROOT),
            "session location does not match")
    model = data.get("model") or {}
    require(nonempty(data.get("agent")) and nonempty(model.get("providerID"))
            and nonempty(model.get("id")), "cannot identify session agent/model")
    if worker:
        require((data["agent"], f'{model["providerID"]}/{model["id"]}') == TASK_AGENT,
                "worker changed agent/model")
    else:
        require(not data.get("parentID") and not data.get("fork"), "supervisor must be a primary session")
    return data


def configured_agents():
    query = urlencode({"location[directory]": str(ROOT)})
    data = command_json(["opencode", "api", "get", f"/api/agent/ops-task?{query}"]).get("data", {})
    model = data.get("model") or {}
    require(data.get("mode") == "subagent" and data.get("steps") == WORKER_STEPS
            and f'{model.get("providerID")}/{model.get("id")}' == TASK_AGENT[1],
            "effective worker configuration differs; verify availability before changing models")


def session_messages(sid):
    result, cursor, seen = [], None, set()
    for _ in range(100):
        query = {"limit": "100", **({"cursor": cursor} if cursor else {"order": "desc"})}
        page = command_json(["opencode", "api", "get",
                             f"/api/session/{sid}/message?{urlencode(query)}"])
        require(isinstance(page.get("data"), list), "invalid session messages")
        result.extend(page["data"])
        cursor = (page.get("cursor") or {}).get("next")
        if not cursor:
            return result
        require(isinstance(cursor, str) and cursor not in seen, "invalid message pagination")
        seen.add(cursor)
    raise GateError("session evidence exceeds pagination limit")


def stopped_child(record):
    require(record.get("session_id"), "unknown child; recover launch identity, never relaunch blindly")
    child = session_info(record["session_id"], worker=True)
    times = child.get("time") or {}
    require(child.get("parentID") == record["parent_id"] and not child.get("fork"),
            "worker parentage differs")
    require(child.get("outcome") in {"succeeded", "failed", "interrupted"}
            and isinstance(times.get("idle"), (int, float))
            and times["idle"] >= record["prepared_at"], "child is not known stopped")
    query = urlencode({"sessionID": record["session_id"], "kind": "shell",
                       "status": "running", "descendants": "true"})
    jobs = command_json(["opencode", "api", "get", f"/api/experimental/job?{query}"])
    require(jobs.get("data") == [], "child still owns running background work")
    return child


def change_dir(name):
    require(isinstance(name, str) and re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", name),
            "invalid change identifier")
    base = ROOT / "openspec/changes"
    path = base / name
    require(path.is_dir() and not path.is_symlink() and path.resolve().parent == base.resolve(),
            "active local change not found")
    return path


def evidence_path(path, relative):
    require(nonempty(relative) and not Path(relative).is_absolute() and ".." not in Path(relative).parts,
            "unsafe evidence name")
    base = path / "reports"
    file = base / relative
    require(base.resolve().is_relative_to(path.resolve()) and not file.is_symlink()
            and file.resolve().is_relative_to(base.resolve()), "unsafe evidence path")
    return file


def atomic_json(file, data):
    encoded = json.dumps(data, indent=2, ensure_ascii=True) + "\n"
    require(not contains_private_path(encoded, str(ROOT), str(Path.home())), "private path in evidence")
    file.parent.mkdir(parents=True, exist_ok=True)
    temporary = None
    try:
        with tempfile.NamedTemporaryFile(mode="w", dir=file.parent, delete=False) as stream:
            temporary = Path(stream.name)
            stream.write(encoded)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, file)
        fd = os.open(file.parent, os.O_RDONLY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)
    finally:
        if temporary is not None and temporary.exists():
            temporary.unlink()


@contextlib.contextmanager
def locked(path):
    file = evidence_path(path, "execution.lock")
    file.parent.mkdir(parents=True, exist_ok=True)
    with file.open("a") as stream:
        try:
            fcntl.flock(stream, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError as exc:
            raise GateError("another operation is active") from exc
        yield


def load(file):
    try:
        data = json.loads(file.read_text())
    except (OSError, ValueError) as exc:
        raise GateError(f"missing/invalid evidence: {file.name}; do not reset it") from exc
    require(isinstance(data, dict), "evidence must be an object")
    return data


def source_snapshot():
    """Tracked/nonignored files, deletions, modes and symlink targets; not environment."""
    try:
        names = subprocess.run(["git", "ls-files", "--cached", "--others", "--exclude-standard", "-z"],
                               cwd=ROOT, check=True, capture_output=True, timeout=30).stdout.split(b"\0")
    except (OSError, subprocess.SubprocessError) as exc:
        raise GateError("cannot enumerate source") from exc
    result = {}
    for raw in sorted(set(names) - {b""}):
        name = os.fsdecode(raw)
        if name.startswith("openspec/changes/"):
            continue
        file = ROOT / name
        require(file.parent.resolve().is_relative_to(ROOT.resolve()), "external source entry")
        if not file.exists() and not file.is_symlink():
            continue
        h = hashlib.sha256(str(file.lstat().st_mode).encode())
        if file.is_symlink():
            h.update(os.fsencode(os.readlink(file)))
        else:
            require(file.is_file(), "unsupported source entry")
            with file.open("rb") as stream:
                for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                    h.update(chunk)
        result[name] = h.hexdigest()
    return result


def changed(before, after):
    return sorted(p for p in set(before) | set(after) if before.get(p) != after.get(p))


def scoped_files(files, scope):
    return all(not any(fnmatch.fnmatchcase(p, c) for c in CONTROL_PATTERNS)
               and any(fnmatch.fnmatchcase(p, s) for s in scope) for p in files)


def reconciled_scope(journal, attempt_index, scope):
    """Keep the capture immutable; only explicit, current-plan exceptions count."""
    attempt = journal["attempts"][attempt_index]
    if attempt["scope_ok"]:
        return True
    outside = {p for p in attempt["files_changed"] if not scoped_files([p], scope)}
    return bool(outside) and any(
        r["fingerprint"] == journal["plan_fingerprint"]
        and any(s["attempt_index"] == attempt_index and set(s["external_files"]) == outside
                for s in r.get("scope_resolutions", []))
        for r in journal.get("reconciliations", []))


def task_checklist(text):
    lines = re.findall(r"(?m)^\s*[-*]\s+\[[ xX]\].*$", text)
    matches = re.findall(r"(?m)^\s*[-*]\s+\[([ xX])\]\s+(T\d{2,}):\s+\S.*$", text)
    ids = [m[1] for m in matches]
    require(lines and len(lines) == len(matches) and len(ids) == len(set(ids)) and len(ids) <= 20,
            "need 1..20 tasks with unique TNN IDs")
    return ids, [m[0].lower() == "x" for m in matches]


def allowed_check(command):
    require(nonempty(command) and not any(c in command for c in "\n\r\0"), "invalid check command")
    try:
        args = shlex.split(command)
    except ValueError as exc:
        raise GateError("invalid command quoting") from exc
    require(args[:2] == ["go", "test"] or args == ["go", "vet", "./..."]
            or args == ["golangci-lint", "run", "./..."]
            or (len(args) == 2 and args[0] == "make"
                and args[1] in {"lint", "vet", "test", "workflow-test", "check-toolchain"})
            or args in ([DOCS_CHECK], ["scripts/integration.sh"])
            or args == ["python3", "-m", "unittest", "scripts/test_openspec_gate.py"],
            "unsupported check command")
    return args


def task_contracts(text):
    task_checklist(text)
    starts = list(re.finditer(r"(?m)^\s*[-*]\s+\[[ xX]\]\s+(T\d{2,}):\s+(.+)$", text))
    contracts = {}
    for i, match in enumerate(starts):
        block = text[match.end():starts[i + 1].start() if i + 1 < len(starts) else len(text)]
        fields = {}
        for field in ("Scope", "Acceptance", "Category", "Environment", "Validation"):
            values = re.findall(rf"(?m)^[ \t]+{field}:[ \t]*(\S[^\n]*)$", block)
            require(len(values) == 1, f"{match[1]} needs one {field}")
            fields[field] = values[0]
        scope = re.findall(r"`([^`]+)`", fields["Scope"])
        checks = re.findall(r"`([^`]+)`", fields["Validation"])
        require(scope and checks, "explicit scope/checks required")
        for p in scope:
            require(not p.startswith(("/", "./")) and ".." not in Path(p).parts
                    and "\\" not in p and p not in {"*", "**", "**/*"}, "unsafe task scope")
        environments = {"host-unit": "host", "linux-storage": "linux", "workflow-control": "host",
                        "compose-functional": "compose", "documentation-build": "host-toolchain"}
        require(fields["Category"] in environments
                and fields["Environment"] == environments[fields["Category"]], "check classification differs")
        for command in checks:
            allowed_check(command)
        require((checks == [DOCS_CHECK]) if fields["Category"] == "documentation-build"
                else DOCS_CHECK not in checks, "documentation check classification differs")
        contracts[match[1]] = {"title": match[2], "scope": scope, "checks": checks,
                                "acceptance": fields["Acceptance"], "category": fields["Category"],
                                "environment": fields["Environment"]}
    section = re.search(r"(?ms)^## Final validation\s*\n(.*?)(?=^## |\Z)", text)
    require(section, "Final validation section required")
    final = re.findall(r"(?m)^- `([^`]+)`\s*$", section[1])
    require(COMMON_CHECKS <= set(final), "final checks need vet, pinned lint and workflow tests")
    for command in final:
        allowed_check(command)
    for command in linux_checks(text, contracts):
        require(command in set(final) | {c for v in contracts.values() for c in v["checks"]}
                and shlex.split(command)[:2] == ["go", "test"], "invalid Linux check")
    return contracts, final


def linux_checks(text, contracts):
    checks = {c for v in contracts.values() if v["environment"] == "linux" for c in v["checks"]}
    section = re.search(r"(?ms)^## Linux validation\s*\n(.*?)(?=^## |\Z)", text)
    if section:
        checks.update(re.findall(r"(?m)^- `([^`]+)`\s*$", section[1]))
    return checks


def planning_snapshot(path):
    files = [path / n for n in (".openspec.yaml", "proposal.md", "design.md", "tasks.md")]
    files.extend(sorted((path / "specs").rglob("*.md")))
    result = {}
    for file in files:
        require(file.is_file() and not file.is_symlink()
                and file.resolve().is_relative_to(path.resolve()), "missing/unsafe planning artifact")
        text = file.read_text()
        if file == path / "tasks.md":
            text = re.sub(r"(?m)^(\s*[-*]\s+)\[[xX ]\]", r"\1[ ]", text)
        result[file.relative_to(path).as_posix()] = digest(text)
    # Only declared requirement dependencies affect product approval, not all specs or tooling.
    design = (path / "design.md").read_text()
    dependencies = set(re.findall(r"`(openspec/specs/[^`]+/spec\.md)`", design))
    dependencies.add("openspec/specs/engineering/spec.md")
    for name in sorted(dependencies):
        file = ROOT / name
        require(".." not in Path(name).parts and file.is_file() and not file.is_symlink()
                and file.resolve().is_relative_to(ROOT.resolve()), "unsafe requirement dependency")
        result[name] = digest(file.read_text())
    return result


def fingerprint(path):
    return digest(planning_snapshot(path))


def verify_plan(name):
    path = change_dir(name)
    status = command_json(["openspec", "status", "--change", name, "--json"])
    require(status.get("schemaName") == "spec-driven" and status.get("changeRoot") == str(path)
            and status.get("root", {}).get("path") == str(ROOT)
            and status.get("isPlanningComplete") is True, "incomplete/unsupported OpenSpec plan")
    contracts, final = task_contracts((path / "tasks.md").read_text())
    last = list(contracts.values())[-1]
    require(last["title"] == "Reconcile documentation" and "docs/**" in last["scope"]
            and DOCS_ACCEPTANCE in last["acceptance"] and last["checks"] == [DOCS_CHECK]
            and last["environment"] == "host-toolchain" and DOCS_CHECK in final,
            "last task must reconcile documentation and build the site")
    try:
        subprocess.run(["openspec", "validate", name, "--strict", "--no-interactive"],
                       cwd=ROOT, capture_output=True, check=True, timeout=30)
    except (OSError, subprocess.SubprocessError) as exc:
        raise GateError("strict OpenSpec validation failed") from exc


def phase_report(path, phase):
    data = load(evidence_path(path, f"{phase}.json"))
    require(data.get("decision") == DECISIONS[phase] and data.get("change") == path.name
            and data.get("plan_fingerprint") == fingerprint(path), f"missing/stale {phase} approval")
    return data


def check_review(name):
    verify_plan(name)
    path = change_dir(name)
    phase_report(path, "plan")
    return path


def check_apply(name):
    path = check_review(name)
    phase_report(path, "review")
    return path


def read_execution(path):
    data = load(evidence_path(path, "execution.json"))
    require(data.get("version") == 2 and data.get("change") == path.name
            and isinstance(data.get("tasks"), dict) and isinstance(data.get("attempts"), list)
            and isinstance(data.get("last_snapshot"), dict) and isinstance(data.get("validations"), list)
            and isinstance(data.get("contracts"), dict) and isinstance(data.get("supervisors"), list)
            and type(data.get("paused")) is bool and nonempty(data.get("environment_key")),
            "unsupported/invalid journal; preserve it, do not migrate/reset automatically")
    require(all(isinstance(t, dict) and t.get("state") in
                ("queued", "running", "needs-work", "blocked", "done")
                and type(t.get("no_progress")) is int for t in data["tasks"].values())
            and all(isinstance(a, dict) and nonempty(a.get("task_id"))
                    and nonempty(a.get("parent_id")) and isinstance(a.get("prepared_at"), (int, float))
                    for a in data["attempts"]), "invalid task/attempt evidence; preserve and inspect")
    return data


def pending(journal):
    records = [a for a in journal["attempts"] if "finished_at" not in a]
    require(len(records) <= 1, "multiple pending workers")
    return records[0] if records else None


def sync_checkboxes(path, journal):
    file = path / "tasks.md"
    text = file.read_text()
    text = re.sub(r"(?m)^(\s*[-*]\s+)\[[ xX]\](\s+(T\d{2,}):)",
                  lambda m: m[1] + ("[x]" if journal["tasks"][m[3]]["state"] == "done" else "[ ]") + m[2],
                  text)
    if text != file.read_text():
        file.write_text(text)


def execution_order(journal):
    """Checklist order is the default, not an unchangeable product dependency."""
    order = journal.get("execution_order", list(journal["contracts"]))
    require(isinstance(order, list) and all(isinstance(t, str) for t in order)
            and len(order) == len(set(order)) and set(order) == set(journal["contracts"]),
            "execution_order must list every current task exactly once; reconcile explicitly")
    return order


def prepare_order(journal, task):
    order = execution_order(journal)
    unfinished = [t for t in order[:order.index(task)] if journal["tasks"][t]["state"] != "done"]
    require(not unfinished,
            f"dependencies unfinished: {', '.join(unfinished)} precede {task} in execution_order; "
            "if reopened acceptance needs later repairs, reconcile with an evidence-backed "
            "execution_order listing every task once; do not prematurely accept prerequisites. "
            "Real requirement conflicts need replanning/review, not an ordering override")
    require(all("review" in a for a in journal["attempts"]),
            "review stopped work before more implementation")


def summary(journal):
    order = execution_order(journal)
    return {"paused": journal["paused"], "launches": len(journal["attempts"]),
            "pending": pending(journal), "tasks": journal["tasks"], "execution_order": order,
            "next_task": next((t for t in order if journal["tasks"][t]["state"] != "done"), None)}


def execution_usage(path, journal):
    children = {a["session_id"] for a in journal["attempts"] if a.get("session_id")}
    ids = set(journal["supervisors"]) | children
    for phase in ("plan", "review", "apply", "archive"):
        file = evidence_path(path, f"{phase}.json")
        if file.exists():
            sid = load(file).get("session_id")
            if sid:
                ids.add(sid)
    sessions = []
    for sid in sorted(ids):
        info = session_info(sid, worker=sid in children)
        sessions.append({"session_id": sid, "model": info["model"], "cost": info.get("cost"),
                         "tokens": info.get("tokens")})
    costs = [s["cost"] for s in sessions]
    return {"measured_at": time.time() * 1000, "sessions": sessions,
            "total_cost": sum(costs) if all(type(c) in (int, float) for c in costs) else None,
            "note": "Known-session snapshot, not task-attributed savings; includes reused context, "
                    "may include unrelated primary work, excludes future/unrecorded sessions. "
                    "Missing usage is unknown, never zero. Include human effort separately."}


def check_environment(command, text, contracts):
    return ("linux" if command in linux_checks(text, contracts) else
            "host-toolchain" if command == DOCS_CHECK else
            "compose" if command == "scripts/integration.sh" or any(
                command in v["checks"] and v["environment"] == "compose" for v in contracts.values())
            else "host")


def linux_invocation(args):
    if sys.platform == "linux":
        return args, None
    require(sys.platform == "darwin", "Linux check requires Linux or a local Docker host")
    host = os.environ.get("DOCKER_HOST", "")
    if not host:
        try:
            host = subprocess.run(["docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}"],
                                  cwd=ROOT, check=True, capture_output=True, text=True, timeout=15).stdout.strip()
        except (OSError, subprocess.SubprocessError) as exc:
            raise GateError("local Docker unavailable") from exc
    require(host.startswith("unix://"), "only local Docker is allowed")
    name = f"ncsync-check-{os.getpid()}-{time.time_ns()}"
    return (["docker", "run", "--rm", "--name", name, "--platform", "linux/arm64",
             "-v", f"{ROOT}:/workspace:ro", "-w", "/workspace", "-e", "GOCACHE=/tmp/ncsync-gocache",
             "-e", "GOMODCACHE=/tmp/ncsync-gomodcache", "golang:1.27.4", *args], name)


def run_validation(path, journal, command, environment, environment_key, timeout=CHECK_TIMEOUT):
    args = allowed_check(command)
    before = digest(source_snapshot())
    cached = next((v for v in reversed(journal["validations"]) if
                   (v["command"], v["tree_hash"], v["environment"], v["environment_key"]) ==
                   (command, before, environment, environment_key)), None)
    if cached:
        log = evidence_path(path, cached["log"])
        require(log.exists() and hashlib.sha256(log.read_bytes()).hexdigest() == cached["log_hash"],
                "cached check log changed")
        return cached
    started = time.time() * 1000
    result, detail, container = "NOT_RUN", "", None
    invocation = "<unavailable>"
    with tempfile.TemporaryFile(mode="w+b") as stream:
        try:
            if environment == "linux":
                args, container = linux_invocation(args)
            invocation = " ".join('"$PWD:/workspace:ro"' if arg == f"{ROOT}:/workspace:ro"
                                  else shlex.quote(arg) for arg in args)
            with subprocess.Popen(args, cwd=ROOT, stdout=stream, stderr=subprocess.STDOUT,
                                  start_new_session=True) as process:
                try:
                    code = process.wait(timeout=timeout)
                    result, detail = ("PASS" if code == 0 else "FAIL"), f"exit {code}"
                finally:
                    # Also stop surviving descendants of an exited check.
                    with contextlib.suppress(ProcessLookupError):
                        os.killpg(process.pid, signal.SIGKILL)
                    process.wait()
        except subprocess.TimeoutExpired:
            result, detail = "FAIL", f"timeout after {timeout}s"
        except (OSError, GateError) as exc:
            detail = type(exc).__name__ if isinstance(exc, OSError) else str(exc)
        finally:
            if container:
                with contextlib.suppress(OSError, subprocess.SubprocessError):
                    subprocess.run(["docker", "rm", "-f", container], cwd=ROOT, stdout=stream,
                                   stderr=subprocess.STDOUT, timeout=30, check=False)
        stream.seek(0)
        raw = stream.read(16 * 1024 * 1024 + 1)
    require(len(raw) <= 16 * 1024 * 1024, "check output exceeds retention limit")
    output = normalize_paths(raw.decode("utf-8", errors="replace"), str(ROOT), str(Path.home()))
    command_args = shlex.split(command)
    focused = command_args[:2] == ["go", "test"] and any(
        arg == "-run" or arg.startswith("-run=") for arg in command_args)
    if result == "PASS" and focused and ("[no tests to run]" in output
                                         or "warning: no tests to run" in output):
        result, detail = "FAIL", "focused filter selected no tests in a requested package"
    mutated = digest(source_snapshot()) != before
    if mutated:
        result, detail = "FAIL", "check mutated source; inspect before continuing"
    log_name = f"checks/{len(journal['validations']) + 1:04d}-{time.time_ns()}.log"
    log = evidence_path(path, log_name)
    log.parent.mkdir(parents=True, exist_ok=True)
    invocation = normalize_paths(invocation, str(ROOT), str(Path.home()))
    retained = f"environment={environment}; invocation={invocation}\n{output}".encode()
    with log.open("xb") as stream:
        stream.write(retained)
    value = {"command": command, "environment": environment, "environment_key": environment_key,
             "invocation": invocation, "result": result, "detail": detail, "tree_hash": before,
             "started_at": started, "finished_at": time.time() * 1000, "log": log_name,
             "log_hash": hashlib.sha256(retained).hexdigest(), "source_mutated": mutated}
    journal["validations"].append(value)
    return value


def passing_checks(path, journal, commands, text, contracts):
    current = digest(source_snapshot())
    values = []
    for command in commands:
        environment = check_environment(command, text, contracts)
        candidates = [v for v in journal["validations"] if v["command"] == command
                      and v["tree_hash"] == current and v["environment"] == environment
                      and v["environment_key"] == journal["environment_key"]]
        require(candidates and candidates[-1]["result"] == "PASS", f"missing passing check: {command}")
        value = candidates[-1]
        log = evidence_path(path, value["log"])
        require(hashlib.sha256(log.read_bytes()).hexdigest() == value["log_hash"], "check log changed")
        values.append(value)
    return values


def worker_result(messages):
    assistants = [m for m in messages if m.get("type") == "assistant"]
    if not assistants:
        return {"format": "missing", "text": "", "claim": None}
    text = "".join(p.get("text", "") for p in assistants[0].get("content", [])
                   if p.get("type") == "text")
    try:
        claim = json.loads(text)
    except ValueError:
        claim = None
    valid = (isinstance(claim, dict) and isinstance(claim.get("status"), str)
             and claim["status"] in {"ready", "partial", "blocked"}
             and nonempty(claim.get("summary")) and isinstance(claim.get("remaining"), list)
             and all(nonempty(s) for s in claim["remaining"]))
    normalized = normalize_paths(text, str(ROOT), str(Path.home()))
    compact = None
    if valid:
        compact = {"status": claim["status"],
                   "summary": normalize_paths(claim["summary"], str(ROOT), str(Path.home()))[:2000],
                   "remaining": [normalize_paths(s, str(ROOT), str(Path.home()))[:500]
                                 for s in claim["remaining"][:20]],
                   "reason": "budget" if claim.get("reason") == "budget" else ""}
    return {"format": "valid" if valid else "malformed", "text": normalized[:8000], "claim": compact,
            "response_hash": hashlib.sha256(text.encode()).hexdigest(),
            "note": "Portable excerpt; original response remains in the native session."}


def inspect_worker_turn(messages):
    """Messages are newest first; a native follow-up resets the 24-step allowance."""
    turn = []
    for message in messages:
        if message.get("type") == "user":
            prompt = message.get("text")
            require(nonempty(prompt) and len(prompt) <= MAX_PROMPT + 200
                    and not message.get("files") and not message.get("skills"),
                    "worker prompt is not compact text")
            break
        if message.get("type") == "assistant":
            turn.append(message)
    else:
        raise GateError("worker assignment is missing from native session")
    require(len(turn) <= WORKER_STEPS, "worker exceeded step allowance")
    for message in turn:
        model = message.get("model") or {}
        require(message.get("agent") == TASK_AGENT[0]
                and f'{model.get("providerID")}/{model.get("id")}' == TASK_AGENT[1],
                "worker turn changed model/agent")
    return turn


def recovery_launch(record, child_id, child):
    """Bind a stopped pre-reservation child to its actual native launch and assignment."""
    created = child.get("time", {}).get("created")
    require(type(created) in (int, float) and 0 < created < record["prepared_at"],
            "recovery requires a pre-reservation child")
    launches = []
    for message in session_messages(record["parent_id"]):
        for part in message.get("content", []):
            state = part.get("state") or {}
            metadata = state.get("metadata") or {}
            if (part.get("type") == "tool" and part.get("name") == "subagent"
                    and metadata.get("sessionID") == child_id):
                launches.append((message, part))
    require(len(launches) == 1, "need one native launch for this child")
    message, part = launches[0]
    state = part["state"]
    launch_input = state.get("input") or {}
    prompt = launch_input.get("prompt")
    require(launch_input.get("agent") == TASK_AGENT[0] and not launch_input.get("sessionID")
            and nonempty(prompt) and len(prompt) <= MAX_PROMPT + 200
            and nonempty(message.get("id")) and nonempty(part.get("id")),
            "invalid native launch evidence")
    launch_time = (part.get("time") or {}).get("ran")
    require(type(launch_time) in (int, float) and launch_time <= created,
            "invalid native launch timing")
    try:
        packet, end = json.JSONDecoder().raw_decode(prompt)
        tail = prompt[end:].strip()
        # Some native launches put the budget after the packet's closing brace.
        suffix = json.loads("{" + tail[1:]) if tail.startswith(",") else {}
        require((not tail or suffix == {"budget": record["budget"]})
                and ("budget" not in packet or packet["budget"] == record["budget"]),
                "native launch budget differs")
    except (ValueError, KeyError, TypeError) as exc:
        raise GateError("invalid native launch packet") from exc
    require(isinstance(packet, dict), "invalid native launch packet")
    reserved = record["packet"]
    keys = ("assignment", "change", "task_id", "title", "scope", "checks",
            "acceptance", "category", "environment")
    require(all(packet.get(k) == reserved.get(k) for k in keys)
            and all(nonempty(packet.get(k)) for k in
                    ("objective", "non_goals", "interfaces", "invariants", "progress")),
            "native launch task contract differs")
    messages = session_messages(child_id)
    users = [m for m in messages if m.get("type") == "user"]
    require(len(users) == 1 and users[0].get("text") in
            (prompt, "You are a subagent spawned by another session.\n" + prompt)
            and not users[0].get("files") and not users[0].get("skills"),
            "native child assignment differs or has follow-ups")
    inspect_worker_turn(messages)
    return {"parent_message_id": message["id"], "launch_tool_id": part["id"],
            "child_created_at": created, "launch_ran_at": launch_time,
            "prompt_hash": hashlib.sha256(prompt.encode()).hexdigest(),
            "actual_packet": json.loads(normalize_paths(json.dumps(packet, ensure_ascii=False),
                                                        str(ROOT), str(Path.home())))}


def execution(name, operation, data):
    path = change_dir(name)
    with locked(path):
        return execution_locked(path, operation, data)


def execution_locked(path, operation, data):
    require(isinstance(data, dict), "payload must be an object")
    file = evidence_path(path, "execution.json")
    text = (path / "tasks.md").read_text()
    contracts, final = task_contracts(text)
    sid = os.environ.get("OPENCODE_SESSION_ID")
    if operation in {"status", "usage"}:
        journal = read_execution(path)
        if operation == "usage":
            return execution_usage(path, journal)
        return {**summary(journal), "requirements_current": journal["plan_fingerprint"] == fingerprint(path)}
    require(nonempty(sid), "requires OPENCODE_SESSION_ID")
    journal = read_execution(path) if file.exists() else None
    record = pending(journal) if journal else None
    worker_check = operation == "validate" and record and record.get("session_id") == sid
    if worker_check:
        session_info(sid, worker=True)
    else:
        session_info(sid)
    if operation == "start":
        check_apply(path.name)
        configured_agents()
        require(nonempty(data.get("environment_key")), "describe toolchain/platform/environment identity")
        if journal is None:
            require(not any(task_checklist(text)[1]), "checked tasks without journal; reconcile manually")
            journal = {"version": 2, "change": path.name, "plan_fingerprint": fingerprint(path),
                       "supervisors": [], "paused": False, "environment_key": data["environment_key"],
                       "tasks": {t: {"state": "queued", "reason": "", "no_progress": 0} for t in contracts},
                       "contracts": contracts, "attempts": [], "validations": [],
                       "last_snapshot": source_snapshot()}
        require(journal["plan_fingerprint"] == fingerprint(path), "requirements changed; review affected tasks")
        require(list(journal["tasks"]) == list(contracts), "task identities changed; reconcile explicitly")
        require(not record or journal["environment_key"] == data["environment_key"],
                "stop pending worker before changing environment")
        if not record:
            require(journal["last_snapshot"] == source_snapshot(), "unaccounted source; inspect before resume")
        if sid not in journal["supervisors"]:
            journal["supervisors"].append(sid)
        journal["environment_key"] = data["environment_key"]
    else:
        require(journal is not None, "start execution first")
        require(worker_check or operation in {"report", "reconcile"} or sid in journal["supervisors"],
                "start/resume in this session first")
        if operation == "pause":
            require(nonempty(data.get("reason")), "pause needs reason")
            journal["paused"] = True
            journal["pause_reason"] = data["reason"]
        elif operation == "resume":
            require(data.get("user_requested") is True and nonempty(data.get("evidence")),
                    "only explicit user continuation clears a pause")
            require(not record, "reconcile pending child before resume")
            require(journal["plan_fingerprint"] == fingerprint(path), "requirements changed")
            require(journal["last_snapshot"] == source_snapshot(), "unaccounted source")
            journal["paused"] = False
            journal["resume_evidence"] = data["evidence"]
        elif operation == "reconcile":
            require(not record and nonempty(data.get("evidence")), "stop child and explain reconciliation")
            check_apply(path.name)
            affected = data.get("affected_tasks")
            require(isinstance(affected, list) and affected and set(affected) <= set(contracts),
                    "name affected current task IDs")
            changed_contracts = {t for t in contracts if contracts[t] != journal["contracts"].get(t)}
            require(changed_contracts <= set(affected), "all changed/new task contracts need review")
            # An override survives tooling/source reconciliation, but not a changed plan.
            previous_order = execution_order(journal)
            order = data.get("execution_order", previous_order
                             if journal["plan_fingerprint"] == fingerprint(path) else list(contracts))
            require(isinstance(order, list) and all(isinstance(t, str) for t in order)
                    and len(order) == len(set(order)) and set(order) == set(contracts),
                    "execution_order must list every current task exactly once")
            external = data.get("external_files", [])
            require(isinstance(external, list) and all(nonempty(p) for p in external)
                    and len(external) == len(set(external)), "name unique external source paths")
            resolutions, accounted = [], set()
            for task in affected:
                indices = [i for i, a in enumerate(journal["attempts"]) if a["task_id"] == task]
                if not indices:
                    continue
                index = indices[-1]
                attempt = journal["attempts"][index]
                if attempt["scope_ok"]:
                    continue
                outside = {p for p in attempt["files_changed"]
                           if not scoped_files([p], contracts[task]["scope"])}
                if outside and outside <= set(external):
                    resolutions.append({"attempt_index": index, "external_files": sorted(outside)})
                    accounted.update(outside)
            require(set(external) == accounted,
                    "external paths must account for all out-of-scope files of an affected latest attempt")
            journal.setdefault("reconciliations", []).append({
                "previous_fingerprint": journal["plan_fingerprint"], "fingerprint": fingerprint(path),
                "affected_tasks": affected, "evidence": data["evidence"],
                "tree_before": digest(journal["last_snapshot"]), "tree_after": digest(source_snapshot()),
                "scope_resolutions": resolutions,
                "execution_order_before": previous_order, "execution_order_after": order})
            journal.setdefault("retired_tasks", {}).update({
                t: v for t, v in journal["tasks"].items() if t not in contracts})
            journal["tasks"] = {t: journal["tasks"].get(t, {"state": "queued", "reason": "", "no_progress": 0})
                                for t in contracts}
            for task in affected:
                journal["tasks"][task].update(state="needs-work", reason=data["evidence"])
            journal["contracts"] = contracts
            journal["execution_order"] = order
            journal["plan_fingerprint"] = fingerprint(path)
            journal["last_snapshot"] = source_snapshot()
            if sid not in journal["supervisors"]:
                journal["supervisors"].append(sid)
        elif operation == "prepare":
            require(not journal["paused"], "user paused execution")
            require(not record, "reconcile pending child first")
            check_apply(path.name)
            require(journal["plan_fingerprint"] == fingerprint(path), "changed requirements")
            require(source_snapshot() == journal["last_snapshot"], "unaccounted source changes")
            task = data.get("task_id")
            require(task in contracts, "unknown task")
            state = journal["tasks"][task]
            require(state["state"] in {"queued", "needs-work"}, "task is done/blocked")
            prepare_order(journal, task)
            attempts = [a for a in journal["attempts"] if a["task_id"] == task]
            require(not attempts or "review" in attempts[-1], "review stopped work before more implementation")
            require(len(attempts) < MAX_ATTEMPTS and len(journal["attempts"]) < MAX_LAUNCHES,
                    "effort bound reached; change decomposition, do not add rounds")
            context = data.get("context")
            require(isinstance(context, dict) and all(nonempty(context.get(k)) for k in
                    ("objective", "non_goals", "interfaces", "invariants", "progress")), "incomplete task context")
            budget = data.get("budget", {})
            require(set(budget) == {"startup", "implementation", "verification"}
                    and all(type(budget.get(k)) is int and budget[k] > 0 for k in
                        ("startup", "implementation", "verification"))
                    and sum(budget.values()) < WORKER_STEPS, "size useful work after startup/checks")
            reuse = data.get("session_id")
            if reuse:
                require(attempts and reuse == attempts[-1].get("session_id")
                        and attempts[-1]["parent_id"] == sid, "follow up only the same task's stopped child")
                stopped_child(attempts[-1])
            require(set(context) == {"objective", "non_goals", "interfaces", "invariants", "progress"},
                    "context has unknown fields")
            packet = {"assignment": "openspec primary supervising ops-apply",
                      "change": path.name, "task_id": task, **contracts[task], **context,
                      "check_command": "python3 scripts/openspec-gate.py execution "
                                       + path.name + " --op validate --data '{\"command\":\"CHECK\"}'"}
            prompt = json.dumps(packet, ensure_ascii=False)
            require(len(prompt) <= MAX_PROMPT, "task packet too large; narrow context/decompose")
            record = {"task_id": task, "parent_id": sid, "prepared_at": time.time() * 1000,
                      "tree_before": digest(journal["last_snapshot"]), "budget": budget,
                      "packet": packet, "followup": bool(reuse)}
            if reuse:
                record["session_id"] = reuse
            journal["attempts"].append(record)
            state.update(state="running", reason="")
        elif operation == "attach":
            require(record and not record.get("session_id"), "no unattached reservation")
            child_id = data.get("session_id")
            child = session_info(child_id, worker=True)
            require(child.get("parentID") == record["parent_id"] and not child.get("fork")
                    and child.get("time", {}).get("created", 0) >= record["prepared_at"]
                    and child_id not in {a.get("session_id") for a in journal["attempts"]},
                    "not a fresh child of reservation")
            record["session_id"] = child_id
        elif operation == "recover-early":
            require(record and not record.get("session_id") and not record.get("followup"),
                    "no unattached fresh reservation")
            require(nonempty(data.get("evidence")), "explain sequencing error and inspected source baseline")
            child_id = data.get("session_id")
            child = session_info(child_id, worker=True)
            require(child.get("parentID") == record["parent_id"] and not child.get("fork")
                    and child_id not in {a.get("session_id") for a in journal["attempts"]},
                    "not an unused child of reservation parent")
            require(record["tree_before"] == digest(journal["last_snapshot"]),
                    "reservation baseline differs")
            earlier = journal["attempts"][:-1]
            created = child.get("time", {}).get("created")
            require(type(created) in (int, float) and all(
                        "review" in attempt and type(attempt.get("finished_at")) in (int, float)
                        and attempt["finished_at"] <= created
                        for attempt in earlier), "child predates earlier captured work")
            candidate = {**record, "session_id": child_id}
            stopped_child(candidate)
            launch = recovery_launch(record, child_id, child)
            record["session_id"] = child_id
            record["early_recovery"] = {**launch, "evidence": data["evidence"],
                                        "recovered_by": sid, "recovered_at": time.time() * 1000}
        elif operation == "finish":
            require(record, "no pending worker")
            child = stopped_child(record)
            messages = session_messages(record["session_id"])
            turn = inspect_worker_turn(messages)
            result = worker_result(messages)
            assistants = [m for m in messages if m.get("type") == "assistant"]
            snapshot = source_snapshot()
            record.update(finished_at=child["time"]["idle"], outcome=child["outcome"],
                          result=result, tree_after=digest(snapshot),
                          files_changed=changed(journal["last_snapshot"], snapshot))
            record["telemetry"] = {
                "session_steps": len(assistants),
                "session_tool_calls": sum(p.get("type") == "tool" for m in assistants
                                          for p in m.get("content", [])),
                "turn_steps": len(turn),
                "turn_tool_calls": sum(p.get("type") == "tool" for m in turn for p in m.get("content", [])),
                "note": "Session totals include earlier same-child turns; not incremental usage."}
            record["scope_ok"] = scoped_files(record["files_changed"], contracts[record["task_id"]]["scope"])
            journal["last_snapshot"] = snapshot
            journal["tasks"][record["task_id"]].update(
                state="needs-work" if record["scope_ok"] else "blocked",
                reason="" if record["scope_ok"] else "out-of-scope changes; inspect without discarding")
        elif operation == "review":
            require(not record, "stop and capture child first")
            task = data.get("task_id")
            require(task in contracts, "unknown task")
            attempts = [a for a in journal["attempts"] if a["task_id"] == task]
            require(attempts, "no implementation evidence")
            latest = attempts[-1]
            state = journal["tasks"][task]
            require(reconciled_scope(journal, journal["attempts"].index(latest), contracts[task]["scope"])
                    and source_snapshot() == journal["last_snapshot"],
                    "scope/source mismatch; reconcile source explicitly; for captured scope failures, "
                    "name inspected unrelated paths in reconcile external_files")
            require(data.get("progress") in {"useful", "none"} and nonempty(data.get("evidence"))
                    and type(data.get("accepted")) is bool, "inspect acceptance/assertions and progress")
            accepted = data["accepted"]
            if accepted:
                passing_checks(path, journal, contracts[task]["checks"], text, contracts)
            else:
                require(nonempty(data.get("reason")), "rejection/partial work needs concrete next step")
            # Re-review metadata/acceptance without a new worker does not spend another attempt.
            prior = latest.get("review")
            if prior:
                latest.setdefault("earlier_reviews", []).append(prior)
            if not prior:
                state["no_progress"] = state["no_progress"] + 1 if data["progress"] == "none" else 0
            latest["review"] = {k: data[k] for k in ("progress", "evidence", "accepted")}
            state.update(state="done" if accepted else "needs-work", reason=data.get("reason", ""))
            claim = latest["result"]["claim"] or {}
            exhausted = sum((a.get("result", {}).get("claim") or {}).get("reason") == "budget"
                            for a in attempts) >= 2
            if not accepted and (state["no_progress"] >= 2 or len(attempts) >= MAX_ATTEMPTS or exhausted):
                state.update(state="blocked", reason="effort/no-progress bound: revise decomposition/context")
            if not accepted and claim.get("status") == "blocked":
                state.update(state="blocked", reason=data["reason"])
        elif operation == "validate":
            require(not journal["paused"], "user paused execution")
            require(journal["plan_fingerprint"] == fingerprint(path), "requirements changed")
            command = data.get("command")
            required = set(final) | {c for v in contracts.values() for c in v["checks"]}
            require(command in required, "check not in approved plan")
            if worker_check:
                require(command in contracts[record["task_id"]]["checks"], "worker check outside task")
            else:
                require(not record and journal["last_snapshot"] == source_snapshot(), "pending/unaccounted work")
            value = run_validation(path, journal, command, check_environment(command, text, contracts),
                                   journal["environment_key"], timeout=90 if worker_check else CHECK_TIMEOUT)
            atomic_json(file, journal)
            if value["result"] != "PASS":
                return {**value, "output_excerpt": evidence_path(path, value["log"]).read_text()[-2000:]}
            return value
        elif operation == "report":
            require(not record and not journal["paused"] and all(
                t["state"] == "done" for t in journal["tasks"].values()), "execution incomplete/paused")
            check_apply(path.name)
            require(journal["plan_fingerprint"] == fingerprint(path)
                    and journal["last_snapshot"] == source_snapshot(), "stale execution")
            required = sorted(set(final) | {c for v in contracts.values() for c in v["checks"]})
            values = passing_checks(path, journal, required, text, contracts)
            return {"tree_hash": digest(source_snapshot()), "validations": values,
                    "execution_journal": "reports/execution.json", "execution_hash": digest(journal),
                    "tasks": journal["tasks"]}
        else:
            raise GateError("unknown operation")
    atomic_json(file, journal)
    sync_checkboxes(path, journal)
    if operation in {"prepare", "finish"}:
        return record
    return summary(journal)


def record_phase(name, phase, data):
    path = change_dir(name)
    with locked(path):
        require(phase in DECISIONS and isinstance(data, dict), "invalid phase report")
        sid = os.environ.get("OPENCODE_SESSION_ID")
        session = session_info(sid)
        failed = data.get("decision") in {"BLOCKED", "REJECTED"}
        if not failed:
            {"plan": verify_plan, "review": check_review, "apply": check_apply}[phase](name)
            require(data.get("decision") == DECISIONS[phase] and data.get("unresolved_issues") == [],
                    "invalid successful phase decision")
        else:
            require(nonempty(data.get("reason")), "blocked/rejected report needs reason")
        model = session["model"]
        result = {**data, "change": name, "phase": phase, "session_id": sid, "agent": session["agent"],
                  "model": f'{model["providerID"]}/{model["id"]}', "plan_fingerprint": fingerprint(path),
                  "next_phase": "blocked" if failed else NEXT[phase]}
        if phase == "apply" and not failed:
            result.update(execution_locked(path, "report", {}))
        target = evidence_path(path, f"{phase}.json")
        if target.exists():
            old = load(target)
            atomic_json(evidence_path(path, f"{phase}-{digest(old)}.json"), old)
        atomic_json(target, result)
        return {"phase": phase, "decision": result["decision"]}


def check_archive(name):
    path = check_apply(name)
    apply = phase_report(path, "apply")
    current = execution(name, "report", {})
    require(all(apply.get(k) == v for k, v in current.items()), "stale apply evidence")
    ids, complete = task_checklist((path / "tasks.md").read_text())
    require(all(complete), "unchecked tasks")
    journal = read_execution(path)
    require(ids == list(journal["tasks"]), "task identities differ")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("fingerprint", "tree", "execution", "record",
                                           "check-review", "check-apply", "check-archive"))
    parser.add_argument("change")
    parser.add_argument("--op", choices=("start", "status", "usage", "prepare", "attach", "recover-early", "finish", "review",
                                        "validate", "report", "pause", "resume", "reconcile"))
    parser.add_argument("--data", default="{}", help=(
        "JSON payload; reconcile requires affected_tasks and evidence. To resolve a captured scope "
        "failure, also name every inspected unrelated out-of-scope path in external_files. "
        "To resolve checklist ordering deadlocks, supply execution_order listing every current task "
        "exactly once, consistent with reviewed requirements. Neither mechanism grants acceptance "
        "or resets effort; review and current passing checks remain required."))
    parser.add_argument("--phase", choices=tuple(DECISIONS))
    args = parser.parse_args()
    try:
        path = change_dir(args.change)
        if args.action == "fingerprint":
            result = fingerprint(path)
        elif args.action == "tree":
            result = digest(source_snapshot())
        elif args.action == "execution":
            result = execution(args.change, args.op, json.loads(args.data))
        elif args.action == "record":
            result = record_phase(args.change, args.phase, json.loads(args.data))
        else:
            {"check-review": check_review, "check-apply": check_apply,
             "check-archive": check_archive}[args.action](args.change)
            result = "PASS"
        print(json.dumps(result, indent=2, default=str))
    except (GateError, OSError, ValueError) as exc:
        print(f"BLOCKED: {exc}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
