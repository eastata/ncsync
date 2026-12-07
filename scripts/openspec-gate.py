#!/usr/bin/env python3
"""Fail-closed checks for the cooperative OpenCode OpenSpec workflow."""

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
import stat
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
DECISIONS = {"plan": "READY_FOR_REVIEW", "review": "APPROVED", "apply": "COMPLETED"}
NEXT = {"plan": "review", "review": "apply", "apply": "archive"}
MAX_INITIAL_ROUNDS = 3
MAX_TOTAL_ROUNDS = 40
MAX_TASKS = 20
WORKER_STEPS = 24
MAX_TASK_PROMPT_CHARS = 16000
CHECK_TIMEOUT = 900
COMMON_CHECKS = {"go vet ./...", "make lint", "make workflow-test"}
DOCS_CHECK = "scripts/check-docs.sh"
DOCS_ACCEPTANCE = ("Compare the proposal and implemented changes with `docs/`; "
                   "update affected guides or record why no update is needed; build the site.")
RECOVERABLE = {"MISSING_CONTEXT", "ENVIRONMENT_BLOCKED"}
STOP_REASONS = {"NEEDS_DECOMPOSITION", "REQUIREMENT_CONFLICT", "UNSAFE_SCOPE", "NEEDS_USER_DIRECTION"}
CONTROL_PATTERNS = (
    ".agents/*", "*/.agents/*", ".opencode/*", "*/.opencode/*", "opencode.json", "opencode.jsonc",
    "*/opencode.json", "*/opencode.jsonc", "AGENTS.md", "*/AGENTS.md",
    "CLAUDE.md", "*/CLAUDE.md", "scripts/openspec-gate.py",
    "scripts/test_openspec_gate.py", "Makefile", ".github/workflows/*", "openspec/*",
)


class GateError(Exception):
    pass


def require(condition, message):
    if not condition:
        raise GateError(message)


def nonempty(value):
    return isinstance(value, str) and bool(value.strip())


def session_info(session_id, agent=None, model=None, finished=False):
    require(isinstance(session_id, str) and re.fullmatch(r"ses_[A-Za-z0-9]+", session_id),
            "invalid session ID")
    data = command_json(["opencode", "api", "get", f"/api/session/{session_id}"]).get("data")
    require(isinstance(data, dict), "invalid session response")
    actual = data.get("model") or {}
    require(isinstance(actual, dict) and (agent is None or data.get("agent") == agent)
            and (model is None or f'{actual.get("providerID")}/{actual.get("id")}' == model)
            and isinstance(data.get("location"), dict)
            and data["location"].get("directory") == str(ROOT),
            "session agent, model or location does not match")
    require(not finished or data.get("outcome") == "succeeded", "session did not succeed")
    return data


def supervisor_info(session_id):
    session = session_info(session_id)
    require(not session.get("parentID") and not session.get("fork"),
            "apply supervisor must be a primary session")
    return session


def configured_agents():
    query = urlencode({"location[directory]": str(ROOT)})
    for agent, model, mode, steps in ((*TASK_AGENT, "subagent", WORKER_STEPS),):
        response = command_json(["opencode", "api", "get", f"/api/agent/{agent}?{query}"])
        info = response.get("data") if isinstance(response, dict) else None
        require(isinstance(info, dict) and isinstance(info.get("model"), dict),
                "cannot verify effective agent configuration")
        actual = info["model"]
        require(info.get("mode") == mode and info.get("steps") == steps
                and f'{actual.get("providerID")}/{actual.get("id")}' == model,
                f"{agent} effective mode/model/step configuration differs from the workflow")


def session_messages(session_id):
    """Explicit newest-first ordering; never silently truncate the evidence."""
    result, cursor, seen = [], None, set()
    for _ in range(100):
        query = {"limit": "100"}
        query.update({"cursor": cursor} if cursor else {"order": "desc"})
        page = command_json(["opencode", "api", "get",
                             f"/api/session/{session_id}/message?{urlencode(query)}"])
        require(isinstance(page, dict) and isinstance(page.get("data"), list),
                "invalid session message response")
        result.extend(page["data"])
        cursors = page.get("cursor") or {}
        require(isinstance(cursors, dict), "invalid message cursor")
        cursor = cursors.get("next")
        if not cursor:
            return result
        require(isinstance(cursor, str) and cursor not in seen, "repeated message cursor")
        seen.add(cursor)
    raise GateError("session evidence exceeds pagination limit")


def no_background_work(session_id):
    query = urlencode({"sessionID": session_id, "kind": "shell", "status": "running", "descendants": "true"})
    response = command_json(["opencode", "api", "get", f"/api/experimental/job?{query}"])
    require(isinstance(response, dict) and isinstance(response.get("data"), list),
            "cannot verify worker background jobs")
    require(not response["data"], "worker still owns running shell jobs; await termination before advancing")


def json_message(message):
    if not isinstance(message, dict) or message.get("type") != "assistant":
        return None
    content = message.get("content")
    if not isinstance(content, list):
        return None
    text = "".join(part.get("text", "") for part in content
                   if isinstance(part, dict) and part.get("type") == "text"
                   and isinstance(part.get("text"), str)).strip()
    if text.startswith("```"):
        text = re.sub(r"^```(?:json)?\s*|\s*```$", "", text).strip()
    try:
        value = json.loads(text)
        return value if isinstance(value, dict) else None
    except json.JSONDecodeError:
        return None


def latest_report(messages, key, value, agent, model):
    for message in messages:
        returned = json_message(message)
        if returned is not None and returned.get(key) == value:
            actual = message.get("model") or {}
            require(isinstance(actual, dict) and message.get("agent") == agent
                    and f'{actual.get("providerID")}/{actual.get("id")}' == model,
                    "latest report used the wrong agent or model")
            return returned
    raise GateError("session has no matching JSON report")


def verify_linux_worker_check(messages, validation):
    invocation = validation.get("invocation")
    require(nonempty(invocation) and not any(token in invocation for token in (";", "&&", "||", "\n", "|", "`")),
            "Linux check requires one explicit shell invocation")
    require(not contains_private_path(invocation, str(ROOT), str(Path.home())),
            "Linux check invocation must not contain private paths")
    try:
        actual = shlex.split(invocation)
        expected = shlex.split(validation["command"])
    except ValueError as exc:
        raise GateError("invalid Linux test invocation") from exc
    native = sys.platform == "linux" and actual == expected
    container = (actual[:3] == ["docker", "run", "--rm"]
                 and "--platform" in actual
                 and actual.index("--platform") + 1 < len(actual)
                 and actual[actual.index("--platform") + 1] == "linux/arm64"
                 and "-v" in actual and actual.index("-v") + 1 < len(actual)
                 and actual[actual.index("-v") + 1] in {f"{ROOT}:/workspace:ro", "$PWD:/workspace:ro"}
                 and "-w" in actual and actual.index("-w") + 1 < len(actual)
                 and actual[actual.index("-w") + 1] == "/workspace"
                 and "golang:1.27.4" in actual
                 and actual[-len(expected):] == expected
                 and actual.index("golang:1.27.4") == len(actual) - len(expected) - 1)
    require(native or container, "Linux check must run natively on Linux or in the pinned Linux container")
    verify_worker_shell_evidence(messages, invocation, "Linux")


def verify_worker_shell_evidence(messages, invocation, label):
    found = any(part.get("type") == "tool" and part.get("name") == "shell"
                and isinstance(part.get("state"), dict)
                and part["state"].get("status") == "completed"
                and part["state"].get("input", {}).get("command") == invocation
                and part["state"].get("metadata", {}).get("exit") == 0
                for message in messages if isinstance(message, dict)
                for part in message.get("content", []) if isinstance(part, dict))
    require(found, f"{label} check lacks matching successful worker shell evidence")


def verify_documentation_worker_check(messages, validation):
    require(validation.get("environment") == "host-toolchain"
            and validation.get("invocation") == DOCS_CHECK,
            "documentation check needs its exact host-toolchain invocation")
    verify_worker_shell_evidence(messages, DOCS_CHECK, "documentation")


def task_contracts(tasks):
    ids, _ = task_checklist(tasks)
    require(len(ids) <= MAX_TASKS, f"split changes larger than {MAX_TASKS} tasks")
    starts = list(re.finditer(r"(?m)^\s*[-*]\s+\[[ xX]\]\s+(T\d{2,}):.*$", tasks))
    contracts = {}
    for index, match in enumerate(starts):
        block = tasks[match.end():starts[index + 1].start() if index + 1 < len(starts) else len(tasks)]
        fields = {}
        for key in ("Scope", "Acceptance", "Category", "Environment", "Validation"):
            lines = re.findall(rf"(?m)^[ \t]+{key}:[ \t]*(\S[^\n]*)$", block)
            require(len(lines) == 1, f"{match[1]} needs one indented {key}: line")
            fields[key] = lines[0]
        scope = re.findall(r"`([^`]+)`", fields["Scope"])
        checks = re.findall(r"`([^`]+)`", fields["Validation"])
        require(scope and checks, f"{match[1]} needs explicit scope and validation commands")
        for pattern in scope:
            require(not pattern.startswith(("/", "./")) and ".." not in Path(pattern).parts
                    and "\\" not in pattern and pattern not in {"*", "**", "**/*"},
                    f"{match[1]} has unsafe scope")
        for command in checks:
            allowed_check(command)
        require(fields["Category"] in {"host-unit", "linux-storage", "workflow-control",
                                       "compose-functional", "documentation-build"}
                and fields["Environment"] in {"host", "linux", "compose", "host-toolchain"},
                f"{match[1]} needs a supported test category and environment")
        require((fields["Category"] == "linux-storage") == (fields["Environment"] == "linux")
                and (fields["Category"] == "compose-functional") == (fields["Environment"] == "compose")
                and (fields["Category"] == "documentation-build") == (fields["Environment"] == "host-toolchain"),
                f"{match[1]} test category and environment disagree")
        require((checks == [DOCS_CHECK]) if fields["Category"] == "documentation-build"
                else DOCS_CHECK not in checks,
                f"{match[1]} documentation-build needs the exact supported documentation check")
        contracts[match[1]] = {"scope": scope, "checks": checks, "acceptance": fields["Acceptance"],
                               "category": fields["Category"], "environment": fields["Environment"]}
    final = re.search(r"(?m)^## Final validation\s*$", tasks)
    require(final is not None, "tasks.md needs a Final validation section")
    final_text = re.split(r"(?m)^## ", tasks[final.end():], maxsplit=1)[0]
    checks = re.findall(r"(?m)^- `([^`]+)`\s*$", final_text)
    require(COMMON_CHECKS <= set(checks), "final validation must include vet, pinned lint and workflow tests")
    for command in checks:
        allowed_check(command)
    linux = re.search(r"(?ms)^## Linux validation\s*\n(.*?)(?=^## |\Z)", tasks)
    if linux:
        for command in re.findall(r"(?m)^- `([^`]+)`\s*$", linux.group(1)):
            require(command in set(checks) | {cmd for contract in contracts.values() for cmd in contract["checks"]}
                    and shlex.split(command)[:2] == ["go", "test"],
                    "Linux validation must name an approved Go test")
    return contracts, checks


def linux_checks(tasks, contracts):
    commands = {command for contract in contracts.values() if contract["environment"] == "linux"
                for command in contract["checks"]}
    section = re.search(r"(?ms)^## Linux validation\s*\n(.*?)(?=^## |\Z)", tasks)
    if section:
        commands.update(re.findall(r"(?m)^- `([^`]+)`\s*$", section.group(1)))
    return commands


def require_final_documentation_task(tasks, contracts, final_checks):
    task_id = next(reversed(contracts))
    lines = re.findall(r"(?m)^\s*[-*]\s+\[[ xX]\]\s+T\d{2,}:.*$", tasks)
    require(lines and re.fullmatch(r"\s*[-*]\s+\[[ xX]\]\s+" + re.escape(task_id)
                                   + r": Reconcile documentation\s*", lines[-1]),
            "last implementation task must be titled Reconcile documentation")
    last = contracts[task_id]
    require("docs/**" in last["scope"] and DOCS_ACCEPTANCE in last["acceptance"]
            and last["category"] == "documentation-build"
            and last["environment"] == "host-toolchain" and last["checks"] == [DOCS_CHECK],
            "last documentation task needs the required scope, acceptance and build check")
    require(DOCS_CHECK in final_checks, "final validation must include the documentation site check")


def source_snapshot():
    """Hash tracked and nonignored untracked files, including deletions and modes."""
    try:
        names = subprocess.run(
            ["git", "ls-files", "--cached", "--others", "--exclude-standard", "-z"],
            cwd=ROOT, check=True, capture_output=True, timeout=30,
        ).stdout.split(b"\0")
    except (OSError, subprocess.SubprocessError) as exc:
        raise GateError("cannot enumerate implementation tree") from exc
    snapshot = {}
    for raw in sorted(set(names)):
        if not raw:
            continue
        name = os.fsdecode(raw)
        if name.startswith("openspec/changes/"):
            continue
        file = ROOT / name
        require(not file.is_absolute() or file.is_relative_to(ROOT), "unsafe tree path")
        if not file.exists() and not file.is_symlink():
            continue
        require(file.parent.resolve().is_relative_to(ROOT.resolve()), "external tree entry")
        digest = hashlib.sha256()
        digest.update(str(file.lstat().st_mode).encode())
        if file.is_symlink():
            digest.update(os.fsencode(os.readlink(file)))
        else:
            require(file.is_file(), f"unsupported tree entry: {name}")
            with file.open("rb") as stream:
                for chunk in iter(lambda: stream.read(1024 * 1024), b""):
                    digest.update(chunk)
        snapshot[name] = digest.hexdigest()
    return snapshot


def tree_hash(snapshot=None):
    if snapshot is None:
        snapshot = source_snapshot()
    return hashlib.sha256(json.dumps(snapshot, sort_keys=True).encode()).hexdigest()


def scoped_files(files, patterns):
    return all(not any(fnmatch.fnmatchcase(name, pattern) for pattern in CONTROL_PATTERNS)
               and any(fnmatch.fnmatchcase(name, pattern) for pattern in patterns)
               for name in files)


def workflow_control_file(name):
    return (name == "openspec/specs/workflow/spec.md"
            or name in {"openspec/config.yaml", "openspec/config.yml"}
            or (not name.startswith("openspec/")
                and any(fnmatch.fnmatchcase(name, pattern) for pattern in CONTROL_PATTERNS)))


def control_only_transition(before, after):
    changed = sorted(name for name in set(before) | set(after) if before.get(name) != after.get(name))
    require(all(workflow_control_file(name) or name == "openspec/specs/engineering/spec.md" for name in changed),
            "unaccounted non-workflow source changes prevent reauthorization")
    return changed


def change_dir(name):
    if not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", name):
        raise GateError("invalid change identifier")
    base = ROOT / "openspec" / "changes"
    path = base / name
    if not path.is_dir() or path.is_symlink() or path.resolve().parent != base.resolve():
        raise GateError("active change not found or not a local directory")
    return path


def fingerprint(path):
    files = [path / ".openspec.yaml", path / "proposal.md", path / "design.md", path / "tasks.md"]
    specdir = path / "specs"
    if specdir.exists():
        files.extend(sorted(specdir.rglob("*.md")))
    digest = hashlib.sha256()
    for file in sorted(files):
        if not file.is_file() or file.is_symlink() or not file.resolve().is_relative_to(path.resolve()):
            raise GateError(f"missing or unsafe planning artifact: {file.name}")
        content = file.read_bytes()
        if file.name == "tasks.md" and file.parent == path:
            content = re.sub(rb"(?m)^(\s*[-*]\s+)\[[xX ]\]", rb"\1[ ]", content)
        relative = file.relative_to(path).as_posix().encode()
        digest.update(len(relative).to_bytes(8, "big"))
        digest.update(relative)
        digest.update(len(content).to_bytes(8, "big"))
        digest.update(content)
    for file in sorted((ROOT / "openspec" / "specs").rglob("spec.md")):
        if file.is_symlink() or not file.resolve().is_relative_to((ROOT / "openspec" / "specs").resolve()):
            raise GateError("unsafe permanent specification")
        relative = file.relative_to(ROOT).as_posix().encode()
        content = file.read_bytes()
        digest.update(len(relative).to_bytes(8, "big"))
        digest.update(relative)
        digest.update(len(content).to_bytes(8, "big"))
        digest.update(content)
    # Approval also covers the execution policy, not only product requirements.
    controls = []
    for directory, dirs, names in os.walk(ROOT):
        require(not any((Path(directory) / name).is_symlink() for name in dirs
                        if name in {".agents", ".opencode"}), "unsafe workflow control directory")
        dirs[:] = [name for name in dirs if name not in {
            ".git", ".integration", "__pycache__", "node_modules", "vendor", "data", "state",
        } and (Path(directory) / name) != ROOT / "openspec"]
        for name in names:
            file = Path(directory) / name
            if any(fnmatch.fnmatchcase(file.relative_to(ROOT).as_posix(), pattern)
                   for pattern in CONTROL_PATTERNS):
                controls.append(file)
    controls.extend(file for file in (ROOT / "openspec/config.yaml", ROOT / "openspec/config.yml")
                    if file.exists() or file.is_symlink())
    for file in sorted(controls):
        require(not file.is_symlink() and file.resolve().is_relative_to(ROOT.resolve()),
                "unsafe workflow control")
        digest.update(file.relative_to(ROOT).as_posix().encode() + b"\0")
        digest.update(hashlib.sha256(file.read_bytes()).digest())
    return digest.hexdigest()


def planning_snapshot(path):
    """Diagnostic hashes of change artifacts, with task checkbox progress normalized."""
    files = [path / ".openspec.yaml", path / "proposal.md", path / "design.md", path / "tasks.md"]
    files.extend(sorted((path / "specs").rglob("*.md")))
    result = {}
    for file in sorted(files):
        require(file.is_file() and not file.is_symlink() and file.resolve().is_relative_to(path.resolve()),
                f"missing or unsafe planning artifact: {file.name}")
        content = file.read_bytes()
        if file == path / "tasks.md":
            content = re.sub(rb"(?m)^(\s*[-*]\s+)\[[xX ]\]", rb"\1[ ]", content)
        result[file.relative_to(path).as_posix()] = hashlib.sha256(content).hexdigest()
    return result


def snapshot_changes(before, after):
    return [{"path": name, "change": "added" if name not in before else
             "removed" if name not in after else "modified"}
            for name in sorted(set(before) | set(after)) if before.get(name) != after.get(name)]


def drift(name):
    """Read-only diagnostics, not authorization or proof of semantic equivalence."""
    path = change_dir(name)
    file = safe_runtime_path(path, "plan.json")
    try:
        plan = json.loads(file.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise GateError("missing or invalid plan report") from exc
    require(isinstance(plan, dict), "invalid plan report")
    current = source_snapshot()
    artifacts = plan.get("planning_snapshot")
    require(artifacts is None or (isinstance(artifacts, dict)
            and all(isinstance(k, str) and isinstance(v, str) for k, v in artifacts.items())),
            "invalid diagnostic planning snapshot")
    journal_file = safe_runtime_path(path, "execution.json")
    journal = None
    if journal_file.exists():
        try:
            journal = json.loads(journal_file.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError) as exc:
            raise GateError("missing or invalid execution journal") from exc
        require(isinstance(journal, dict) and journal.get("version") == 1
                and journal.get("change") == name and isinstance(journal.get("last_snapshot"), dict)
                and all(isinstance(k, str) and isinstance(v, str)
                        for k, v in journal["last_snapshot"].items())
                and isinstance(journal.get("task_runs"), list)
                and all(isinstance(run, dict) and isinstance(run.get("rounds"), list)
                        and all(isinstance(record, dict) for record in run["rounds"])
                        for run in journal["task_runs"]), "invalid execution journal")
    pending = (sum("finished_at" not in record for run in journal["task_runs"] for record in run["rounds"])
               if journal is not None else None)
    return {
        "current_fingerprint": fingerprint(path),
        "plan_fingerprint": plan.get("plan_fingerprint"),
        "journal_fingerprint": journal.get("plan_fingerprint") if journal is not None else None,
        "recorded_tree": tree_hash(journal["last_snapshot"]) if journal is not None else None,
        "current_tree": tree_hash(current),
        "source_changes": snapshot_changes(journal["last_snapshot"], current) if journal is not None else None,
        "planning_artifact_changes": snapshot_changes(artifacts, planning_snapshot(path))
        if artifacts is not None else None,
        "pending_rounds": pending,
        "note": ("Diagnostic only: hashes do not establish semantic equivalence. "
                 "A null planning_artifact_changes means the older plan has no artifact snapshot; "
                 "compare historical artifacts and worker prompts manually. "
                 "Source changes exclude ignored files and may not explain every fingerprint change."),
    }


def command_json(args):
    try:
        result = subprocess.run(args, cwd=ROOT, capture_output=True, text=True, check=True, timeout=30)
        return json.loads(result.stdout)
    except (OSError, subprocess.CalledProcessError, subprocess.TimeoutExpired, json.JSONDecodeError) as exc:
        raise GateError(f"cannot verify {' '.join(args[:2])}: {exc}") from exc


def verify_plan(name):
    status = command_json(["openspec", "status", "--change", name, "--json"])
    require(isinstance(status, dict) and status.get("schemaName") == "spec-driven"
            and status.get("changeRoot") == str(change_dir(name))
            and isinstance(status.get("root"), dict) and status["root"].get("path") == str(ROOT),
            "unsupported schema/store/tracking root; this gate supports local spec-driven changes only")
    if status.get("isPlanningComplete") is not True:
        raise GateError("OpenSpec planning artifacts are incomplete")
    try:
        tasks = (change_dir(name) / "tasks.md").read_text(encoding="utf-8")
        contracts, checks = task_contracts(tasks)
        require_final_documentation_task(tasks, contracts, checks)
    except OSError as exc:
        raise GateError(f"cannot read implementation tasks: {exc}") from exc
    try:
        subprocess.run(
            ["openspec", "validate", name, "--strict", "--no-interactive"],
            cwd=ROOT, capture_output=True, text=True, check=True, timeout=30,
        )
    except (OSError, subprocess.CalledProcessError, subprocess.TimeoutExpired) as exc:
        raise GateError(f"OpenSpec strict validation failed: {exc}") from exc


def report(path, name, phase, expected_fingerprint, data=None):
    file = path / "reports" / f"{phase}.json"
    if data is None:
        try:
            if file.is_symlink() or not file.resolve().is_relative_to(path.resolve()):
                raise GateError(f"unsafe {phase} report path")
            data = json.loads(file.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError) as exc:
            raise GateError(f"missing or invalid {phase} report") from exc
    if not isinstance(data, dict):
        raise GateError(f"invalid {phase} report object")
    for key, value in {
        "change": name, "phase": phase,
        "decision": DECISIONS[phase], "next_phase": NEXT[phase],
        "plan_fingerprint": expected_fingerprint,
    }.items():
        if data.get(key) != value:
            if key == "plan_fingerprint":
                raise GateError(f"{phase} report has a stale plan_fingerprint; "
                                f"run python3 scripts/openspec-gate.py drift {name}")
            raise GateError(f"{phase} report has invalid {key}")
    for key in ("inputs", "actions", "outputs"):
        if not isinstance(data.get(key), list) or not data[key] or not all(isinstance(x, str) and x for x in data[key]):
            raise GateError(f"{phase} report needs nonempty {key}")
    if data.get("unresolved_issues") != []:
        raise GateError(f"{phase} report has unresolved issues")
    if phase == "apply":
        if not isinstance(data.get("review_session_id"), str):
            raise GateError("apply report has invalid review_session_id")
        if not isinstance(data.get("task_runs"), list) or not data["task_runs"]:
            raise GateError("apply report needs a nonempty task_runs ledger")
    validations = data.get("validations")
    if not isinstance(validations, list) or not validations or not all(
        isinstance(v, dict) and isinstance(v.get("command"), str) and v["command"]
        and v.get("result") == "PASS" for v in validations
    ):
        raise GateError(f"{phase} report lacks passing validation evidence")
    session_id = data.get("session_id")
    if not isinstance(session_id, str) or not re.fullmatch(r"ses_[A-Za-z0-9]+", session_id):
        raise GateError(f"{phase} report has invalid session ID")
    session = supervisor_info(session_id)
    actual_model = session.get("model") or {}
    require(nonempty(data.get("agent")) and nonempty(data.get("model"))
            and isinstance(actual_model, dict),
            f"{phase} report needs agent and model evidence")
    return data


def task_checklist(tasks):
    lines = re.findall(r"(?m)^\s*[-*]\s+\[[ xX]\].*$", tasks)
    matches = re.findall(
        r"(?m)^\s*[-*]\s+\[([ xX])\]\s+(T\d{2,}):\s+\S.*$",
        tasks,
    )
    if not lines or len(lines) != len(matches):
        raise GateError("every implementation task must have a unique TNN ID")
    ids = []
    completed = []
    for line in re.finditer(r"(?m)^\s*[-*]\s+\[([ xX])\]\s+(T\d{2,}):\s+\S.*$", tasks):
        task_id = line.group(2)
        if task_id in ids:
            raise GateError(f"duplicate task ID: {task_id}")
        ids.append(task_id)
        completed.append(line.group(1).lower() == "x")
    return ids, completed


def verify_task_session(record, task_id, round_number, max_rounds, seen_sessions, required_checks=(),
                        environment="host"):
    session_id = record.get("session_id")
    if not isinstance(session_id, str) or not re.fullmatch(r"ses_[A-Za-z0-9]+", session_id):
        raise GateError(f"{task_id} round {round_number} has invalid worker session ID")
    if session_id in seen_sessions:
        raise GateError(f"worker session is not fresh: {session_id}")
    seen_sessions.add(session_id)

    session = session_info(session_id, *TASK_AGENT)
    no_background_work(session_id)
    require(session.get("parentID") == record.get("supervisor_session_id")
            and nonempty(record.get("supervisor_session_id")) and not session.get("fork"),
            f"{task_id} worker must be a fresh child of its recorded supervisor")
    times = session.get("time") or {}
    require(isinstance(times, dict) and isinstance(times.get("created"), (int, float))
            and isinstance(record.get("prepared_at"), (int, float))
            and times["created"] >= record["prepared_at"],
            f"{task_id} worker predates its reservation")
    if "finished_at" in record:
        require(times.get("idle") == record["finished_at"]
                and record["finished_at"] >= times["created"],
                f"{task_id} recorded completion does not match session evidence")
    messages = session_messages(session_id)
    prompts = [m for m in messages if isinstance(m, dict) and m.get("type") == "user"]
    require(len(prompts) == 1,
            f"{task_id} worker must receive exactly one task prompt")
    require(nonempty(prompts[0].get("text")) and len(prompts[0]["text"]) <= MAX_TASK_PROMPT_CHARS
            and not prompts[0].get("files") and not prompts[0].get("skills"),
            f"{task_id} prompt must be narrow text (at most {MAX_TASK_PROMPT_CHARS} characters), without attachments")
    assistants = [m for m in messages if isinstance(m, dict) and m.get("type") == "assistant"]
    require(len(assistants) <= WORKER_STEPS, f"{task_id} worker exceeded its step limit")
    for message in assistants:
        actual = message.get("model") or {}
        require(isinstance(actual, dict) and message.get("agent") == TASK_AGENT[0]
                and f'{actual.get("providerID")}/{actual.get("id")}' == TASK_AGENT[1],
                f"{task_id} worker changed agent or model")
    if record.get("worker_failure"):
        failure = record["worker_failure"]
        require(failure in {"INTERRUPTED", "INVALID_REPORT"}
                and record.get("report") is None and nonempty(record.get("failure_evidence")),
                "invalid failed-worker record")
        if failure == "INTERRUPTED":
            require(session.get("outcome") in {"failed", "interrupted"},
                    "interrupted worker must have stopped")
        else:
            require(session.get("outcome") == "succeeded", "invalid-report worker must have stopped")
            candidate = next((json_message(m) for m in assistants
                              if (json_message(m) or {}).get("task_id") == task_id), None)
            require(record.get("invalid_report") == candidate, "retain the exact malformed task JSON")
            if candidate is not None:
                probe = {key: value for key, value in record.items() if key != "worker_failure"}
                probe["report"] = candidate
                try:
                    verify_task_session(probe, task_id, round_number, max_rounds, set(), required_checks, environment)
                except GateError:
                    pass
                else:
                    raise GateError("INVALID_REPORT must not discard a valid task report")
        return "INTERRUPTED"
    require(session.get("outcome") == "succeeded", f"{task_id} worker has not finished")
    worker_report = record.get("report")
    if not isinstance(worker_report, dict):
        raise GateError(f"{task_id} round {round_number} is missing its worker report")
    if worker_report.get("task_id") != task_id:
        raise GateError(f"{task_id} round {round_number} has invalid task_id")
    for key, value in (("round", round_number), ("max_rounds", max_rounds)):
        if type(worker_report.get(key)) is not int or worker_report[key] != value:
            raise GateError(f"{task_id} round {round_number} has invalid {key}")
    status = worker_report.get("status")
    if not isinstance(status, str) or status not in {"SUCCESS", "IN_PROGRESS", "BLOCKED"}:
        raise GateError(f"{task_id} round {round_number} has invalid status")
    reason = worker_report.get("reason")
    allowed_reasons = {"SUCCESS": {"COMPLETED"},
                       "IN_PROGRESS": {"BUDGET_EXHAUSTED", "CONTINUABLE"},
                       "BLOCKED": RECOVERABLE | STOP_REASONS}
    require(isinstance(reason, str) and reason in allowed_reasons[status], f"{task_id} has invalid status reason")
    source_hash = worker_report.get("tree_hash")
    require(isinstance(source_hash, str) and re.fullmatch(r"[a-f0-9]{64}", source_hash) is not None,
            f"{task_id} needs a source tree hash")
    for key in ("summary",):
        if not isinstance(worker_report.get(key), str) or not worker_report[key].strip():
            raise GateError(f"{task_id} round {round_number} needs a nonempty {key}")
    for key in ("files_changed", "validations", "remaining_work", "blockers"):
        if not isinstance(worker_report.get(key), list):
            raise GateError(f"{task_id} round {round_number} needs a {key} list")
    for key in ("files_changed", "remaining_work", "blockers"):
        if not all(isinstance(item, str) and item.strip() for item in worker_report[key]):
            raise GateError(f"{task_id} round {round_number} has invalid {key}")
    for validation in worker_report["validations"]:
        if (not isinstance(validation, dict)
                or not isinstance(validation.get("command"), str)
                or not validation["command"]
                or not isinstance(validation.get("result"), str)
                or validation["result"] not in {"PASS", "FAIL", "NOT_RUN"}):
            raise GateError(f"{task_id} round {round_number} has invalid validation evidence")

    if status == "SUCCESS":
        if (not worker_report["validations"]
                or any(item["result"] != "PASS" for item in worker_report["validations"])
                or worker_report["remaining_work"] or worker_report["blockers"]):
            raise GateError(f"{task_id} cannot report SUCCESS with failed checks or remaining work")
        require(set(required_checks) <= {v["command"] for v in worker_report["validations"]
                                         if v["result"] == "PASS"},
                f"{task_id} worker omitted a required check")
        if environment == "linux":
            for command in required_checks:
                matching = next((v for v in worker_report["validations"] if v["command"] == command
                                 and v.get("environment") == "linux" and nonempty(v.get("invocation"))), None)
                require(matching is not None,
                        f"{task_id} Linux validation needs platform and actual invocation evidence")
                verify_linux_worker_check(messages, matching)
        if environment == "host-toolchain":
            for command in required_checks:
                matching = next((v for v in worker_report["validations"]
                                 if v["command"] == command and v["result"] == "PASS"), None)
                require(matching is not None, f"{task_id} documentation check is missing")
                verify_documentation_worker_check(messages, matching)
    elif status == "IN_PROGRESS":
        if not worker_report["remaining_work"] or worker_report["blockers"]:
            raise GateError(f"{task_id} IN_PROGRESS report needs remaining work and no blocker")
    elif not worker_report["blockers"]:
        raise GateError(f"{task_id} BLOCKED report needs at least one blocker")

    if latest_report(messages, "task_id", task_id, *TASK_AGENT) != worker_report:
        raise GateError(f"{task_id} worker report does not match its session message")
    return status


def verify_task_runs(apply, tasks, phase_sessions):
    task_ids, completed = task_checklist(tasks)
    contracts, _ = task_contracts(tasks)
    runs = apply["task_runs"]
    if [run.get("task_id") if isinstance(run, dict) else None for run in runs] != task_ids:
        raise GateError("apply task_runs must match checklist task IDs and order")

    supervisors = apply.get("supervisor_sessions", [])
    require(isinstance(supervisors, list) and apply.get("session_id") in supervisors,
            "apply report must identify every supervisor session")
    for sid in supervisors:
        supervisor_info(sid)
    seen_sessions = set(phase_sessions) | set(supervisors)
    chronological = []
    for task_id, is_complete, run in zip(task_ids, completed, runs):
        if not is_complete:
            raise GateError(f"task {task_id} is not marked complete")
        if not isinstance(run, dict):
            raise GateError(f"task {task_id} has an invalid task_runs entry")
        max_rounds = run.get("max_rounds")
        if (not isinstance(max_rounds, int) or isinstance(max_rounds, bool)
                or not 1 <= max_rounds <= MAX_INITIAL_ROUNDS):
            raise GateError(f"task {task_id} has an invalid max_rounds")
        if not isinstance(run.get("estimate_rationale"), str) or not run["estimate_rationale"].strip():
            raise GateError(f"task {task_id} is missing its round estimate rationale")
        rounds = run.get("rounds")
        if not isinstance(rounds, list) or not rounds:
            raise GateError(f"task {task_id} has no worker rounds")
        extension = run.get("round_extension")
        if len(rounds) <= max_rounds:
            if extension is not None:
                raise GateError(f"task {task_id} has an unused round extension")
            extended_max = max_rounds
        else:
            if (not isinstance(extension, dict)
                    or extension.get("extended_max_rounds") != max_rounds + 1
                    or not isinstance(extension.get("diagnosis"), str)
                    or not extension["diagnosis"].strip()
                    or not isinstance(extension.get("adjustment"), str)
                    or not extension["adjustment"].strip()
                    or len(rounds) != max_rounds + 1):
                raise GateError(f"task {task_id} has an invalid diagnostic round extension")
            extended_max = max_rounds + 1
        require(run.get("required_validations") == contracts[task_id]["checks"],
                f"{task_id} validation contract differs from approved tasks")
        previous_session = None
        statuses = []
        recoveries = 0
        for number, record in enumerate(rounds, start=1):
            if not isinstance(record, dict):
                raise GateError(f"task {task_id} has an invalid round record")
            handoff_from = record.get("handoff_from")
            handoff_summary = record.get("handoff_summary")
            if (handoff_from != previous_session
                    or not isinstance(handoff_summary, str)
                    or not handoff_summary.strip()):
                raise GateError(f"task {task_id} round {number} lacks a fresh-session progress handoff")
            round_limit = max_rounds if number <= max_rounds else extended_max
            status = verify_task_session(record, task_id, number, round_limit, seen_sessions,
                                         run["required_validations"], contracts[task_id]["environment"])
            require(record.get("supervisor_session_id") in supervisors,
                    "worker belongs to an unrecorded supervisor")
            require(isinstance(record.get("launch_index"), int)
                    and isinstance(record.get("finished_at"), (int, float)),
                    "round lacks launch order or completion time")
            if "human_reconciliation" in record:
                reconciliation = record["human_reconciliation"]
                # The chronological bridge below verifies the trees and any
                # approved control-only transitions between these adjacent rounds.
                require(valid_human_reconciliation(record, supervisors)
                        and number < len(rounds)
                        and not record.get("recovery")
                        and len(rounds) <= max_rounds
                        and rounds[number].get("prepared_at", 0) >= reconciliation["recorded_at"]
                        and rounds[number].get("launch_index") == record.get("launch_index") + 1,
                        "human reconciliation must authorize only a linked initial continuation")
            chronological.append(record)
            recovery = record.get("recovery")
            if recovery is not None:
                recoveries += 1
                require(recoveries == 1 and number > 1 and isinstance(recovery, dict)
                        and nonempty(recovery.get("diagnosis")) and nonempty(recovery.get("adjustment"))
                        and nonempty(recovery.get("evidence")), f"{task_id} invalid recovery")
                prior = rounds[number - 2]
                if statuses[-1] == "SUCCESS":
                    if prior.get("acceptance_rejection"):
                        rejection = prior["acceptance_rejection"]
                        require(recovery.get("kind") == "CORRECTION"
                                and isinstance(rejection, dict)
                                and nonempty(rejection.get("evidence"))
                                and nonempty(rejection.get("reason"))
                                and rejection.get("supervisor_session_id") in supervisors
                                and isinstance(rejection.get("recorded_at"), (int, float))
                                and prior["finished_at"] <= rejection["recorded_at"] <= record["prepared_at"]
                                and not prior.get("acceptance_evidence"),
                                "unaccepted success requires an evidenced corrective recovery")
                    else:
                        require(recovery.get("kind") in {"FINAL_VALIDATION", "EARLY_VALIDATION"}
                                and isinstance(recovery.get("failed_check"), dict)
                                and recovery["failed_check"].get("result") == "FAIL"
                                and recovery["failed_check"].get("tree_hash") == record.get("tree_before"),
                                "accepted task can reopen only for an evidenced current-tree validation failure")
                else:
                    require(recovery.get("kind") == "CORRECTION", "invalid corrective recovery")
                    require((prior.get("report") or {}).get("reason") not in STOP_REASONS,
                            "requirements, scope and user-decision blockers cannot be retried")
                if number < len(rounds):
                    require(recovery.get("kind") == "CORRECTION"
                            and status == "SUCCESS" and record.get("acceptance_rejection")
                            and record.get("tree_before") != record.get("tree_after")
                            and number < max_rounds,
                            "only a rejected corrective success with progress can use an initial continuation")
            elif statuses:
                prior = rounds[number - 2]
                rejected = statuses[-1] == "SUCCESS" and prior.get("acceptance_rejection")
                invalid_progress = (not recoveries and prior.get("worker_failure") == "INVALID_REPORT"
                                    and (prior.get("invalid_report") or {}).get("reason") not in STOP_REASONS
                                    and prior.get("tree_before") != prior.get("tree_after"))
                human_reconciled = valid_human_reconciliation(prior, supervisors)
                require(number <= max_rounds and (statuses[-1] == "IN_PROGRESS" or rejected
                                                  or invalid_progress or human_reconciled),
                         f"{task_id} continuation requires documented recovery")
                if human_reconciled:
                    require(not recovery and not recoveries and number <= max_rounds,
                            "human reconciliation cannot restore or extend a recovery budget")
                if rejected:
                    rejection = prior["acceptance_rejection"]
                    require(isinstance(rejection, dict)
                            and nonempty(rejection.get("reason")) and nonempty(rejection.get("evidence"))
                            and rejection.get("supervisor_session_id") in supervisors
                            and isinstance(rejection.get("recorded_at"), (int, float))
                            and prior["finished_at"] <= rejection["recorded_at"] <= record["prepared_at"]
                            and prior["tree_before"] != prior["tree_after"],
                            "rejected success continuation needs evidence and useful source progress")
            if number > max_rounds:
                require(recovery is not None, "extra round requires recovery")
            worker = record.get("report") or {}
            actual_files = record.get("files_changed")
            require(isinstance(actual_files, list) and all(nonempty(name) for name in actual_files)
                    and scoped_files(actual_files, contracts[task_id]["scope"]),
                    f"{task_id} modified files outside its scope")
            if worker:
                require(sorted(worker["files_changed"]) == actual_files
                        and worker["tree_hash"] == record.get("tree_after"),
                        f"{task_id} report does not match recorded source changes")
            if status == "SUCCESS":
                commands = {v["command"] for v in worker["validations"] if v["result"] == "PASS"}
                require(set(contracts[task_id]["checks"]) <= commands,
                        f"{task_id} omitted a required focused check")
                if record.get("acceptance_rejection"):
                    require(number < len(rounds) and not record.get("acceptance_evidence"),
                            "rejected success must have a subsequent recovery")
                else:
                    require(nonempty(record.get("acceptance_evidence")), "missing supervisor acceptance evidence")
            statuses.append(status)
            previous_session = record["session_id"]
        if statuses[-1] != "SUCCESS":
            raise GateError(f"task {task_id} did not finish successfully")
    chronological.sort(key=lambda item: item["launch_index"])
    require(len(chronological) <= MAX_TOTAL_ROUNDS
            and [r["launch_index"] for r in chronological] == list(range(1, len(chronological) + 1)),
            "global worker budget or launch order is invalid")
    transitions = apply.get("approval_transitions", [])
    require(isinstance(transitions, list), "invalid approval transitions")
    def bridged(before, after, count, lower, upper):
        current = before
        for transition in (item for item in transitions if item.get("after_launch") == count):
            require(transition.get("tree_before") == current
                    and lower <= transition["recorded_at"] <= upper,
                    "approval transition does not match worker history")
            current = transition["tree_after"]
        require(current == after, "unaccounted source changes between workers")

    for prior, current in zip(chronological, chronological[1:]):
        require(prior["finished_at"] <= current["prepared_at"],
                "worker rounds overlapped")
        bridged(prior["tree_after"], current["tree_before"], prior["launch_index"],
                prior["finished_at"], current["prepared_at"])
    bridged(chronological[-1]["tree_after"], apply.get("tree_hash"),
            chronological[-1]["launch_index"], chronological[-1]["finished_at"], float("inf"))
    require(all(type(t.get("after_launch")) is int and 0 <= t["after_launch"] <= len(chronological)
                for t in transitions), "invalid approval transition position")
    if transitions and transitions[0]["after_launch"] == 0:
        before_first = [t for t in transitions if t["after_launch"] == 0]
        bridged(before_first[0]["tree_before"], chronological[0]["tree_before"], 0, 0,
                chronological[0]["prepared_at"])


def check_review(name):
    path = change_dir(name)
    require(not safe_runtime_path(path, "restart-in-progress.json").exists(),
            "interrupted restart requires human reconciliation")
    verify_plan(name)
    value = fingerprint(path)
    plan = report(path, name, "plan", value)
    return path, value, plan


def check_apply(name):
    path, value, plan = check_review(name)
    review = report(path, name, "review", value)
    return path, value, {plan["session_id"], review["session_id"]}, review["session_id"]


def safe_runtime_path(path, relative):
    require(nonempty(relative) and not Path(relative).is_absolute() and ".." not in Path(relative).parts,
            "unsafe execution evidence name")
    base = path / "reports"
    file = base / relative
    require(base.resolve().is_relative_to(path.resolve()) and not file.is_symlink()
            and file.resolve().is_relative_to(base.resolve()),
            "unsafe execution evidence path")
    return file


def atomic_json(file, data):
    def check(value):
        if isinstance(value, str):
            require(not contains_private_path(value, str(ROOT), str(Path.home())),
                    "workflow evidence contains a private path")
        elif isinstance(value, dict):
            for key, item in value.items():
                check(key)
                check(item)
        elif isinstance(value, (list, tuple)):
            for item in value:
                check(item)

    check(data)
    file.parent.mkdir(parents=True, exist_ok=True)
    temporary = None
    try:
        with tempfile.NamedTemporaryFile(mode="w", dir=file.parent, delete=False) as stream:
            temporary = Path(stream.name)
            json.dump(data, stream, indent=2)
            stream.write("\n")
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, file)
        directory = os.open(file.parent, os.O_RDONLY)
        try:
            os.fsync(directory)
        finally:
            os.close(directory)
    finally:
        if temporary is not None and temporary.exists():
            temporary.unlink()


def record_phase(name, phase, data):
    """Persist same-session phase evidence without manual copying."""
    path = change_dir(name)
    lockfile = safe_runtime_path(path, "execution.lock")
    lockfile.parent.mkdir(parents=True, exist_ok=True)
    with lockfile.open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError as exc:
            raise GateError("another execution operation is active") from exc
        return record_phase_locked(path, phase, data)


def record_phase_locked(path, phase, data):
    require(phase in DECISIONS and isinstance(data, dict), "invalid phase report")
    require(not safe_runtime_path(path, "restart-in-progress.json").exists(),
            "interrupted restart requires human reconciliation")
    sid = os.environ.get("OPENCODE_SESSION_ID")
    require(nonempty(sid), "recording requires OPENCODE_SESSION_ID")
    session = supervisor_info(sid)
    model = session.get("model") or {}
    require(nonempty(session.get("agent")) and nonempty(model.get("providerID"))
            and nonempty(model.get("id")), "cannot identify current agent/model")
    name = path.name
    decision = data.get("decision")
    failed = (phase == "plan" and decision == "BLOCKED") or (phase == "review" and decision == "REJECTED")
    if phase == "plan" and not failed:
        verify_plan(name)
    elif phase == "review" and not failed:
        check_review(name)
    elif phase == "apply":
        check_apply(name)
    value = fingerprint(path)
    result = dict(data)
    result.update(change=name, phase=phase, agent=session["agent"],
                  model=f'{model["providerID"]}/{model["id"]}', session_id=sid,
                  plan_fingerprint=value)
    if phase == "plan" and not failed:
        result["planning_snapshot"] = planning_snapshot(path)
    if phase == "apply":
        result.update(execution_locked(path, "report", {}))
    if failed:
        require(nonempty(result.get("reason")), "unsuccessful phase requires a reason")
    else:
        report(path, name, phase, value, result)
    target = safe_runtime_path(path, f"{phase}.json")
    if target.exists():
        old = target.read_bytes()
        if phase in {"plan", "review"} and safe_runtime_path(path, "execution.json").exists():
            if json.loads(old) != result:
                journal = read_execution(path, require_current=False)
                require(journal["plan_fingerprint"] != value,
                        "execution already started; retain existing plan/review evidence")
                require(not any("finished_at" not in record for record in all_rounds(journal)),
                        "reauthorization requires no pending workers")
                control_only_transition(journal["last_snapshot"], source_snapshot())
        backup = safe_runtime_path(path, f'{phase}-{hashlib.sha256(old).hexdigest()}.json')
        if not backup.exists():
            atomic_json(backup, json.loads(old))
    atomic_json(target, result)
    return {"phase": phase, "decision": result["decision"], "path": str(target.relative_to(ROOT))}


def read_execution(path, require_current=True, validate_contracts=True):
    file = safe_runtime_path(path, "execution.json")
    try:
        data = json.loads(file.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise GateError("missing or invalid execution journal; never reconstruct/reset it automatically") from exc
    require(isinstance(data, dict) and data.get("version") == 1
            and data.get("change") == path.name
            and isinstance(data.get("task_runs"), list)
            and isinstance(data.get("supervisor_sessions"), list)
            and isinstance(data.get("validations"), list)
            and isinstance(data.get("last_snapshot"), dict),
            "invalid execution journal")
    if require_current:
        require(data.get("plan_fingerprint") == fingerprint(path), "execution journal has a stale approved plan")
    require(data["supervisor_sessions"] and all(isinstance(sid, str) and re.fullmatch(r"ses_[A-Za-z0-9]+", sid)
                                               for sid in data["supervisor_sessions"])
            and len(data["supervisor_sessions"]) == len(set(data["supervisor_sessions"])),
            "invalid persisted supervisor sessions")
    contracts = task_contracts((path / "tasks.md").read_text(encoding="utf-8"))[0] if validate_contracts else None
    if contracts is not None:
        require([run.get("task_id") if isinstance(run, dict) else None for run in data["task_runs"]]
                == list(contracts), "journal task order does not match approved tasks")
    for run in data["task_runs"]:
        require(isinstance(run, dict) and nonempty(run.get("task_id"))
                and type(run.get("complete")) is bool and isinstance(run.get("rounds"), list)
                and isinstance(run.get("required_validations"), list)
                and (contracts is None or run.get("required_validations") == contracts[run["task_id"]]["checks"]),
                "invalid journal task entry")
        if run["rounds"]:
            require(type(run.get("max_rounds")) is int and 1 <= run["max_rounds"] <= MAX_INITIAL_ROUNDS
                    and nonempty(run.get("estimate_rationale")), "invalid persisted round budget")
        for number, record in enumerate(run["rounds"], 1):
            require(isinstance(record, dict) and record.get("round") == number
                    and type(record.get("launch_index")) is int
                    and isinstance(record.get("prepared_at"), (int, float))
                    and record.get("supervisor_session_id") in data["supervisor_sessions"],
                    "invalid journal round entry")
    rounds = all_rounds(data)
    require(len(rounds) <= MAX_TOTAL_ROUNDS
            and [record["launch_index"] for record in rounds] == list(range(1, len(rounds) + 1))
            and sum("finished_at" not in record for record in rounds) <= 1,
            "invalid persisted launch order/budget")
    return data


def all_rounds(journal):
    return sorted((record for run in journal["task_runs"] for record in run["rounds"]),
                  key=lambda record: record["launch_index"])


def task_run(journal, task_id):
    for run in journal["task_runs"]:
        if run["task_id"] == task_id:
            return run
    raise GateError("task is not in this execution")


def prior_approval(path, phase, old_fingerprint, session_id=None):
    for file in sorted((path / "reports").glob(f"{phase}-*.json")):
        require(not file.is_symlink(), "unsafe prior approval evidence")
        try:
            data = json.loads(file.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError) as exc:
            raise GateError("invalid prior approval evidence") from exc
        if (data.get("plan_fingerprint") == old_fingerprint
                and (session_id is None or data.get("session_id") == session_id)):
            report(path, path.name, phase, old_fingerprint, data)
            return str(file.relative_to(path / "reports"))
    raise GateError(f"missing prior {phase} approval evidence")


def reauthorize_execution(path, journal, value, review_sid, sid, contracts, data):
    require(not any("finished_at" not in record for record in all_rounds(journal)),
            "reauthorization requires no pending workers")
    before = journal["last_snapshot"]
    after = source_snapshot()
    changed = control_only_transition(before, after)
    require(changed, "reauthorization requires an accounted workflow-control change")
    require(data.get("unchanged_started_requirements") is True
            and nonempty(data.get("reauthorization_evidence")),
            "reauthorization requires supervisor evidence that started task requirements are unchanged")
    if "openspec/specs/engineering/spec.md" in changed:
        require(data.get("engineering_requirements_reconciled") is True
                and nonempty(data.get("engineering_reconciliation_evidence")),
                "engineering changes require explicit requirements reconciliation evidence")
    accepted = [run["task_id"] for run in journal["task_runs"] if run["complete"]]
    if accepted:
        require(data.get("accepted_tasks_verified") is True
                and nonempty(data.get("accepted_tasks_evidence")),
                "reauthorization requires independent verification of accepted tasks")
    prior_plan = prior_approval(path, "plan", journal["plan_fingerprint"])
    prior_review = prior_approval(path, "review", journal["plan_fingerprint"], journal["review_session_id"])
    seen = set()
    for run in journal["task_runs"]:
        for record in run["rounds"]:
            verify_task_session(record, run["task_id"], record["round"], record["max_rounds"], seen,
                                run["required_validations"], contracts[run["task_id"]]["environment"])
            require(isinstance(record.get("files_changed"), list)
                    and scoped_files(record["files_changed"], contracts[run["task_id"]]["scope"]),
                    "historical worker files do not fit the current approved scope")
            worker = record.get("report")
            if worker:
                require(sorted(worker["files_changed"]) == record["files_changed"]
                        and worker["tree_hash"] == record.get("tree_after"),
                        "historical worker evidence differs from its recorded tree")
        if run["complete"]:
            require(run["rounds"] and (run["rounds"][-1].get("report") or {}).get("status") == "SUCCESS"
                    and nonempty(run["rounds"][-1].get("acceptance_evidence"))
                    and not run["rounds"][-1].get("acceptance_rejection"),
                    "accepted task lacks verified success evidence")
    rounds = all_rounds(journal)
    if rounds:
        prior_tree = rounds[-1]["tree_after"]
        for transition in journal.get("approval_transitions", []):
            if transition.get("after_launch") == len(rounds):
                require(transition.get("tree_before") == prior_tree, "disconnected prior source transition")
                prior_tree = transition.get("tree_after")
        require(prior_tree == tree_hash(before), "journal source identity differs from its worker history")
    transition = {
        "after_launch": len(rounds), "recorded_at": time.time() * 1000,
        "supervisor_session_id": sid, "old_fingerprint": journal["plan_fingerprint"],
        "new_fingerprint": value, "old_review_session_id": journal["review_session_id"],
        "new_review_session_id": review_sid, "old_plan": prior_plan, "old_review": prior_review,
        "reauthorization_evidence": data["reauthorization_evidence"],
        "accepted_tasks": accepted, "accepted_tasks_evidence": data.get("accepted_tasks_evidence"),
        "engineering_reconciliation_evidence": data.get("engineering_reconciliation_evidence"),
        "tree_before": tree_hash(before), "tree_after": tree_hash(after),
        "snapshot_before": before, "snapshot_after": after, "changed_controls": changed,
    }
    journal.setdefault("approval_transitions", []).append(transition)
    journal.update(plan_fingerprint=value, review_session_id=review_sid, last_snapshot=after)


def verify_approval_transitions(path, journal):
    transitions = journal.get("approval_transitions", [])
    require(isinstance(transitions, list), "invalid approval transitions")
    previous = None
    last_position = -1
    for transition in transitions:
        require(isinstance(transition, dict) and type(transition.get("after_launch")) is int
                and transition["after_launch"] >= last_position
                and isinstance(transition.get("recorded_at"), (int, float))
                and transition.get("supervisor_session_id") in journal["supervisor_sessions"]
                and nonempty(transition.get("reauthorization_evidence"))
                and isinstance(transition.get("snapshot_before"), dict)
                and isinstance(transition.get("snapshot_after"), dict),
                "invalid approval transition")
        require(tree_hash(transition["snapshot_before"]) == transition.get("tree_before")
                and tree_hash(transition["snapshot_after"]) == transition.get("tree_after")
                and control_only_transition(transition["snapshot_before"], transition["snapshot_after"])
                == transition.get("changed_controls"), "invalid approval transition source evidence")
        if "openspec/specs/engineering/spec.md" in transition["changed_controls"]:
            require(nonempty(transition.get("engineering_reconciliation_evidence")),
                    "missing engineering requirements reconciliation evidence")
        accepted = transition.get("accepted_tasks", [])
        require(isinstance(accepted, list) and all(isinstance(task, str) for task in accepted)
                and len(accepted) == len(set(accepted)),
                "invalid accepted-task transition evidence")
        if accepted:
            require(nonempty(transition.get("accepted_tasks_evidence")),
                    "missing accepted-task transition evidence")
            for task in accepted:
                run = task_run(journal, task)
                require(any(record["launch_index"] <= transition["after_launch"]
                            and (record.get("report") or {}).get("status") == "SUCCESS"
                            and nonempty(record.get("acceptance_evidence"))
                            and not record.get("acceptance_rejection") for record in run["rounds"]),
                        "accepted-task transition lacks historical acceptance")
        if previous:
            require(previous["new_fingerprint"] == transition.get("old_fingerprint")
                    and previous["new_review_session_id"] == transition.get("old_review_session_id")
                    and previous["recorded_at"] <= transition["recorded_at"],
                    "approval transition history is disconnected")
        for phase in ("plan", "review"):
            file = safe_runtime_path(path, transition.get(f"old_{phase}"))
            try:
                data = json.loads(file.read_text(encoding="utf-8"))
            except (OSError, json.JSONDecodeError) as exc:
                raise GateError("missing prior approval report") from exc
            report(path, path.name, phase, transition["old_fingerprint"], data)
            if phase == "review":
                require(data.get("session_id") == transition["old_review_session_id"],
                        "prior review session differs from transition")
        previous, last_position = transition, transition["after_launch"]
    if previous:
        require(previous["new_fingerprint"] == journal["plan_fingerprint"]
                and previous["new_review_session_id"] == journal["review_session_id"],
                "current approval differs from transition history")


def sync_checkboxes(path, journal):
    file = path / "tasks.md"
    require(not file.is_symlink() and file.resolve().is_relative_to(path.resolve()), "unsafe task path")
    text = file.read_bytes()
    complete = {run["task_id"]: run["complete"] for run in journal["task_runs"]}
    updated = re.sub(
        rb"(?m)^(\s*[-*]\s+)\[[ xX]\](\s+(T\d{2,}):)",
        lambda match: match[1] + (b"[x]" if complete[match[3].decode()] else b"[ ]") + match[2], text,
    )
    if updated != text:
        # Only checkbox bytes change; the normalized approved fingerprint is stable.
        temporary = file.with_name(".tasks.md.execution")
        require(not temporary.exists() and not temporary.is_symlink(), "unsafe task temporary file")
        try:
            with temporary.open("xb") as stream:
                stream.write(updated)
                stream.flush()
                os.fsync(stream.fileno())
            os.chmod(temporary, file.stat().st_mode & 0o777)
            os.replace(temporary, file)
            directory = os.open(file.parent, os.O_RDONLY)
            try:
                os.fsync(directory)
            finally:
                os.close(directory)
        finally:
            if temporary.exists():
                temporary.unlink()


def public_runs(journal):
    # Baseline manifests stay on disk, not in model context or phase reports.
    return [{key: value for key, value in run.items() if key != "complete"}
            for run in journal["task_runs"]]


def public_transitions(journal):
    return [{key: value for key, value in transition.items()
             if key not in {"snapshot_before", "snapshot_after"}}
            for transition in journal.get("approval_transitions", [])]


def execution_summary(journal):
    rounds = all_rounds(journal)
    first_pending = next((run["task_id"] for run in journal["task_runs"] if not run["complete"]), None)
    return {
        "change": journal["change"], "plan_fingerprint": journal["plan_fingerprint"],
        "rounds_used": len(rounds), "max_total_rounds": MAX_TOTAL_ROUNDS,
        "tasks": [{"task_id": run["task_id"], "complete": run["complete"],
                   "rounds_used": len(run["rounds"]), "max_rounds": run.get("max_rounds"),
                   "last_round": run["rounds"][-1] if run["rounds"] else None,
                   "diagnostic_pass": run.get("diagnostic_pass"),
                   "next_action": (task_next_action(run)
                                   if run["complete"] or run["task_id"] == first_pending else "WAIT")}
                  for run in journal["task_runs"]],
        "validations": journal["validations"],
    }


def task_next_action(run):
    if run["complete"]:
        return "COMPLETE"
    if not run["rounds"]:
        return "START"
    prior = run["rounds"][-1]
    if "finished_at" not in prior:
        return "RECONCILE_PENDING"
    previous = prior.get("report") or {}
    status = previous.get("status")
    used_recovery = any(record.get("recovery") for record in run["rounds"])
    reconciled = valid_human_reconciliation(prior)
    if status == "SUCCESS" and not prior.get("acceptance_rejection"):
        return "VERIFY_ACCEPTANCE"
    if (previous.get("reason") in STOP_REASONS
            or (prior.get("invalid_report") or {}).get("reason") in STOP_REASONS):
        if reconciled and not used_recovery and len(run["rounds"]) < run["max_rounds"]:
            return "CONTINUE"
        return "STOP"
    if len(run["rounds"]) < run["max_rounds"]:
        if status == "SUCCESS" and prior.get("acceptance_rejection"):
            if (prior["tree_before"] != prior["tree_after"]
                    and (not prior.get("recovery") or prior["recovery"].get("kind") == "CORRECTION")):
                return "CONTINUE"
        elif not used_recovery and prior.get("worker_failure") == "INVALID_REPORT":
            if prior["tree_before"] != prior["tree_after"]:
                return "CONTINUE"
        elif not used_recovery and status == "IN_PROGRESS":
            before = run["rounds"][-2].get("report") or {} if len(run["rounds"]) >= 2 else None
            if before is None or (previous.get("tree_hash"), previous.get("remaining_work")) != (
                    before.get("tree_hash"), before.get("remaining_work")):
                return "CONTINUE"
    if used_recovery:
        return "STOP"
    return "DIAGNOSE_OR_RECOVER"


def valid_human_reconciliation(record, supervisors=None):
    reconciliation = record.get("human_reconciliation")
    report_data = record.get("report") or {}
    return (
        isinstance(reconciliation, dict)
        and report_data.get("status") == "BLOCKED"
        and report_data.get("reason") == "REQUIREMENT_CONFLICT"
        and reconciliation.get("resolution") == "FALSE_HANDOFF"
        and reconciliation.get("requirements_unchanged") is True
        and reconciliation.get("user_authorized") is True
        and nonempty(reconciliation.get("evidence"))
        and nonempty(reconciliation.get("authorization_evidence"))
        and reconciliation.get("tree_hash") == record.get("tree_after")
        and isinstance(reconciliation.get("recorded_at"), (int, float))
        and reconciliation["recorded_at"] >= record.get("finished_at", float("inf"))
        and (supervisors is None or reconciliation.get("supervisor_session_id") in supervisors)
    )


def execution_usage(path, journal):
    ids = set(journal["supervisor_sessions"])
    ids.update(record["session_id"] for record in all_rounds(journal) if "session_id" in record)
    for phase in ("plan", "review", "archive"):
        file = safe_runtime_path(path, f"{phase}.json")
        if file.exists():
            value = json.loads(file.read_text(encoding="utf-8"))
            require(isinstance(value, dict), "invalid phase report for usage")
            ids.add(value.get("session_id"))
    require(all(isinstance(sid, str) for sid in ids), "invalid usage session reference")
    sessions = []
    for sid in sorted(ids):
        info = session_info(sid)
        sessions.append({"session_id": sid, "agent": info.get("agent"),
                         "model": info.get("model"), "cost": info.get("cost"), "tokens": info.get("tokens")})
    costs = [entry["cost"] for entry in sessions]
    return {
        "measured_at": time.time() * 1000, "sessions": sessions,
        "total_cost": sum(costs) if all(type(cost) in (int, float) for cost in costs) else None,
        "note": "Usage snapshot only; excludes future responses and any phase not yet recorded. "
                "Compare all phases/workers, cached input, reasoning, output and human interventions.",
    }


def prepare_round(journal, data, contracts):
    rounds = all_rounds(journal)
    require(not any("finished_at" not in record for record in rounds),
            "a reserved/running worker must be reconciled before another launch")
    require(len(rounds) < MAX_TOTAL_ROUNDS, "global round budget exhausted; needs replanning")
    task_id = data.get("task_id")
    require(task_id in contracts, "unknown approved task ID")
    run = task_run(journal, task_id)
    prior = run["rounds"][-1] if run["rounds"] else None
    recovery = data.get("recovery")
    if not prior:
        pending = next(item["task_id"] for item in journal["task_runs"] if not item["complete"])
        require(task_id == pending and recovery is None, "tasks must start in dependency order")
        maximum = data.get("max_rounds")
        require(type(maximum) is int and 1 <= maximum <= MAX_INITIAL_ROUNDS,
                f"initial max_rounds must be 1..{MAX_INITIAL_ROUNDS}")
        require(nonempty(data.get("estimate_rationale")), "missing pre-launch estimate rationale")
        run.update(max_rounds=maximum, estimate_rationale=data["estimate_rationale"])
    else:
        previous = prior.get("report") or {}
        status = previous.get("status", "INTERRUPTED")
        if not run["complete"]:
            pending = next(item["task_id"] for item in journal["task_runs"] if not item["complete"])
            require(task_id == pending, "tasks must proceed in dependency order")
        used_recovery = any(record.get("recovery") for record in run["rounds"])
        reconciled = valid_human_reconciliation(prior, journal.get("supervisor_sessions", []))
        if used_recovery:
            require(recovery is None and not run["complete"]
                    and len(run["rounds"]) < run["max_rounds"]
                    and status == "SUCCESS" and prior.get("acceptance_rejection")
                    and prior.get("tree_before") != prior.get("tree_after")
                    and (not prior.get("recovery") or prior["recovery"].get("kind") == "CORRECTION"),
                    "recovery already used; no eligible initial continuation")
        require((previous.get("reason") not in STOP_REASONS
                 and (prior.get("invalid_report") or {}).get("reason") not in STOP_REASONS)
                or reconciled,
                "this blocker requires replanning or user direction")
        if reconciled:
            require(not used_recovery and recovery is None and not run["complete"]
                    and len(run["rounds"]) < run["max_rounds"],
                    "human reconciliation permits only a remaining initial round")
        elif status == "SUCCESS":
            if not run["complete"]:
                rejection = prior.get("acceptance_rejection")
                require(isinstance(rejection, dict)
                        and nonempty(rejection.get("reason"))
                        and nonempty(rejection.get("evidence")),
                        "unaccepted success needs a recorded acceptance rejection")
                if (len(run["rounds"]) >= run["max_rounds"]
                        or prior.get("tree_before") == prior.get("tree_after")):
                    require(isinstance(recovery, dict) and recovery.get("kind") == "CORRECTION",
                            "exhausted or unchanged rejected success requires corrective recovery")
                pending = next(item["task_id"] for item in journal["task_runs"] if not item["complete"])
                require(task_id == pending, "tasks must proceed in dependency order")
            else:
                all_complete = all(item["complete"] for item in journal["task_runs"])
                expected_kind = "FINAL_VALIDATION" if all_complete else "EARLY_VALIDATION"
                require(isinstance(recovery, dict) and recovery.get("kind") == expected_kind,
                        "reopening requires the corresponding validation recovery")
                failed = recovery.get("failed_check")
                require(isinstance(failed, dict) and failed in journal["validations"]
                        and failed.get("result") == "FAIL"
                        and failed.get("tree_hash") == tree_hash(journal["last_snapshot"]),
                        "reopening requires a real current-tree validation failure")
                if not all_complete:
                    require(failed.get("early") is True,
                            "early repair requires an early validation failure")
        elif (prior.get("worker_failure") == "INVALID_REPORT"
              and prior.get("tree_before") != prior.get("tree_after")
              and len(run["rounds"]) < run["max_rounds"] and recovery is None):
            pending = next(item["task_id"] for item in journal["task_runs"] if not item["complete"])
            require(task_id == pending, "tasks must proceed in dependency order")
        elif status != "IN_PROGRESS" or len(run["rounds"]) >= run["max_rounds"]:
            require(isinstance(recovery, dict), "blocked/exhausted work requires one corrective recovery")
        elif len(run["rounds"]) >= 2:
            before = run["rounds"][-2].get("report") or {}
            if (previous.get("tree_hash") == before.get("tree_hash")
                    and previous.get("remaining_work") == before.get("remaining_work")):
                require(isinstance(recovery, dict), "no meaningful progress; diagnose once or stop")
        if recovery is not None:
            require(isinstance(recovery, dict)
                    and all(nonempty(recovery.get(key)) for key in ("diagnosis", "adjustment", "evidence")),
                    "recovery needs diagnosis, adjustment and evidence")
            require(isinstance(run.get("diagnostic_pass"), dict), "reserve the one diagnosis pass before recovery")
            if status != "SUCCESS" or not run["complete"]:
                require(recovery.get("kind") == "CORRECTION", "invalid correction kind")
        if len(run["rounds"]) >= run["max_rounds"]:
            require(len(run["rounds"]) == run["max_rounds"] and recovery is not None,
                    "task round ceiling exhausted")
            run["round_extension"] = {
                **recovery, "extended_max_rounds": run["max_rounds"] + 1,
            }
        run["complete"] = False
    handoff = data.get("handoff_summary")
    require(nonempty(handoff) and len(handoff) <= 1600, "handoff must be concise (1..1600 characters)")
    record = {
        "launch_index": len(rounds) + 1, "prepared_at": time.time() * 1000,
        "supervisor_session_id": data["supervisor_session_id"],
        "handoff_from": prior["session_id"] if prior else None,
        "handoff_summary": handoff, "tree_before": tree_hash(journal["last_snapshot"]),
        "round": len(run["rounds"]) + 1,
        "max_rounds": run.get("round_extension", {}).get("extended_max_rounds", run["max_rounds"]),
    }
    if recovery is not None:
        record["recovery"] = recovery
    run["rounds"].append(record)
    return {"task_id": task_id, **record, "worker_steps": WORKER_STEPS}


def reconcile_blocker(journal, data, sid):
    require(not any("finished_at" not in record for record in all_rounds(journal)),
            "human reconciliation requires no pending workers")
    task_id = data.get("task_id")
    run = task_run(journal, task_id)
    pending = next(item["task_id"] for item in journal["task_runs"] if not item["complete"])
    require(task_id == pending and run["rounds"] and not run["complete"],
            "only the current unfinished task can be reconciled")
    prior = run["rounds"][-1]
    report_data = prior.get("report") or {}
    require(report_data.get("status") == "BLOCKED"
            and report_data.get("reason") == "REQUIREMENT_CONFLICT"
            and not prior.get("human_reconciliation"),
            "only an unreconciled REQUIREMENT_CONFLICT report can be reconciled")
    require(not any(record.get("recovery") for record in run["rounds"])
            and len(run["rounds"]) < run.get("max_rounds", 0),
            "human reconciliation cannot restore or extend task budgets")
    require(data.get("resolution") == "FALSE_HANDOFF"
            and data.get("requirements_unchanged") is True
            and data.get("user_authorized") is True,
            "reconciliation must establish a false handoff, unchanged approved requirements, and user authority")
    evidence = data.get("evidence")
    authorization = data.get("authorization_evidence")
    require(nonempty(evidence) and len(evidence) <= 1600
            and nonempty(authorization) and len(authorization) <= 800,
            "reconciliation and authorization evidence must be concise")
    require(source_snapshot() == journal["last_snapshot"]
            and blocked_round_tree_is_current(journal, prior),
            "source changed since the blocked worker; reconciliation cannot account for source changes")
    reconciliation = {
        "resolution": "FALSE_HANDOFF",
        "requirements_unchanged": True,
        "user_authorized": True,
        "evidence": evidence,
        "authorization_evidence": authorization,
        "supervisor_session_id": sid,
        "recorded_at": time.time() * 1000,
        "tree_hash": prior["tree_after"],
    }
    prior["human_reconciliation"] = reconciliation
    return {"task_id": task_id, **reconciliation, "next_action": task_next_action(run)}


def blocked_round_tree_is_current(journal, record):
    current = record.get("tree_after")
    for transition in journal.get("approval_transitions", []):
        if transition.get("after_launch") == record.get("launch_index"):
            if transition.get("tree_before") != current:
                return False
            current = transition.get("tree_after")
    return current == tree_hash(journal["last_snapshot"])


def allowed_check(command):
    require(nonempty(command), "validation command must be a nonempty string")
    try:
        args = shlex.split(command)
    except ValueError as exc:
        raise GateError("invalid validation command") from exc
    require(args and not any(token in command for token in ("\n", "\r", "\0")), "invalid check")
    allowed = (
        args[:2] == ["go", "test"]
        or args == ["go", "vet", "./..."]
        or args == ["golangci-lint", "run", "./..."]
        or (len(args) == 2 and args[0] == "make"
            and args[1] in {"lint", "vet", "test", "workflow-test", "check-toolchain"})
        or args == ["scripts/integration.sh"]
        or command == DOCS_CHECK
        or args == ["python3", "-m", "unittest", "scripts/test_openspec_gate.py"]
    )
    require(allowed, "check is not in the setup-managed command allowlist")
    return args


def linux_test_invocation(args):
    if sys.platform == "linux":
        return args, None
    require(sys.platform == "darwin", "Linux checks need Linux or a supported local Docker host")
    host = os.environ.get("DOCKER_HOST", "")
    if not host:
        try:
            result = subprocess.run(["docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}"],
                                    cwd=ROOT, check=True, capture_output=True, text=True, timeout=15)
            host = result.stdout.strip()
        except (OSError, subprocess.SubprocessError) as exc:
            raise GateError("cannot inspect local Docker context") from exc
    require(host.startswith("unix://"), "Linux checks require a local Docker daemon")
    name = f"ncsync-check-{os.getpid()}-{time.time_ns()}"
    return (["docker", "run", "--rm", "--name", name, "--platform", "linux/arm64",
             "-v", f"{ROOT}:/workspace:ro", "-w", "/workspace",
             "-e", "GOCACHE=/tmp/ncsync-gocache", "-e", "GOMODCACHE=/tmp/ncsync-gomodcache",
             "golang:1.27.4", *args], name)


def portable_invocation(args):
    """Describe the actual command without persisting the checkout bind path."""
    mount = f"{ROOT}:/workspace:ro"
    parts = ['"$PWD:/workspace:ro"' if arg == mount else shlex.quote(arg) for arg in args]
    invocation = " ".join(parts)
    require(not contains_private_path(invocation, str(ROOT), str(Path.home())),
            "validation invocation contains a private path")
    return invocation


def run_validation(path, journal, command, required, environment="host"):
    require(command in required, "validation is not required by the approved plan")
    args = allowed_check(command)
    before = tree_hash()
    require(before == tree_hash(journal["last_snapshot"]), "unaccounted source changes before validation")
    cached = next((v for v in journal["validations"]
                   if v["command"] == command and v["tree_hash"] == before
                   and v.get("environment", "host") == environment), None)
    if cached is not None:
        return cached
    log_name = f"checks/{len(journal['validations']) + 1:04d}.log"
    log = safe_runtime_path(path, log_name)
    require(not log.exists(), "validation log already exists")
    log.parent.mkdir(parents=True, exist_ok=True)
    started = time.time() * 1000
    result, detail, container_name = "FAIL", "", None
    invocation = "<unavailable>"
    with tempfile.TemporaryFile(mode="w+b") as stream:
        try:
            if environment == "linux":
                args, container_name = linux_test_invocation(args)
            invocation = portable_invocation(args)
            with subprocess.Popen(args, cwd=ROOT, stdout=stream, stderr=subprocess.STDOUT,
                                  start_new_session=True) as process:
                try:
                    code = process.wait(timeout=CHECK_TIMEOUT)
                    result = "PASS" if code == 0 else "FAIL"
                    detail = f"exit {code}"
                except subprocess.TimeoutExpired:
                    with contextlib.suppress(ProcessLookupError):
                        os.killpg(process.pid, signal.SIGTERM)
                    try:
                        process.wait(timeout=5)
                    except subprocess.TimeoutExpired:
                        pass
                    # Kill surviving descendants even if the group leader exited.
                    with contextlib.suppress(ProcessLookupError):
                        os.killpg(process.pid, signal.SIGKILL)
                    process.wait()
                    if container_name:
                        subprocess.run(["docker", "rm", "-f", container_name], cwd=ROOT,
                                       stdout=stream, stderr=subprocess.STDOUT, timeout=30, check=False)
                    detail = f"timeout after {CHECK_TIMEOUT}s"
                except BaseException:
                    with contextlib.suppress(ProcessLookupError):
                        os.killpg(process.pid, signal.SIGKILL)
                    process.wait()
                    if container_name:
                        with contextlib.suppress(OSError, subprocess.SubprocessError):
                            subprocess.run(["docker", "rm", "-f", container_name], cwd=ROOT,
                                           stdout=stream, stderr=subprocess.STDOUT, timeout=30, check=False)
                    raise
        except GateError as exc:
            result, detail = "NOT_RUN", str(exc)
        except OSError as exc:
            result, detail = "NOT_RUN", type(exc).__name__
        stream.flush()
        stream.seek(0)
        raw = stream.read(16 * 1024 * 1024 + 1)
        try:
            require(len(raw) <= 16 * 1024 * 1024, "validation output exceeds safe retention limit")
            output = normalize_paths(raw.decode("utf-8", errors="replace"), str(ROOT), str(Path.home()))
            retained = f"environment={environment}; invocation={invocation}\n{output}".encode("utf-8")
            require(not contains_private_path(retained.decode("utf-8"), str(ROOT), str(Path.home())),
                    "validation output contains a private path")
        except (GateError, ValueError):
            result, detail = "NOT_RUN", "validation output could not be safely retained"
            retained = b"validation output could not be safely retained\n"
    with log.open("xb") as stream:
        stream.write(retained)
        stream.flush()
        os.fsync(stream.fileno())
    after = tree_hash()
    require(before == after, "validation changed source files; stop and investigate")
    validation = {
        "command": command, "result": result, "detail": detail, "tree_hash": before,
        "environment": environment, "invocation": invocation,
        "started_at": started, "finished_at": time.time() * 1000,
        "log": log_name, "log_hash": hashlib.sha256(log.read_bytes()).hexdigest(),
    }
    journal["validations"].append(validation)
    return validation


def execution(name, operation, data):
    """Single-writer task state; only explicit restart retires an existing budget."""
    path = change_dir(name)
    lockfile = safe_runtime_path(path, "execution.lock")
    lockfile.parent.mkdir(parents=True, exist_ok=True)
    with lockfile.open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError as exc:
            raise GateError("another execution operation is active") from exc
        return execution_locked(path, operation, data)


def git_index_entries():
    try:
        raw = subprocess.run(["git", "ls-files", "--stage", "-z"], cwd=ROOT, check=True,
                             capture_output=True, timeout=30).stdout
    except (OSError, subprocess.SubprocessError) as exc:
        raise GateError("cannot inspect Git index for rollback") from exc
    entries = {}
    for item in raw.split(b"\0"):
        if not item:
            continue
        header, name = item.split(b"\t", 1)
        mode, oid, stage = header.decode("ascii").split()
        require(stage == "0", "unmerged index prevents restart")
        entries[os.fsdecode(name)] = (mode, oid)
    return entries


def restart_preview(path):
    """Verify rollback without relying on the current task contract."""
    journal = read_execution(path, require_current=False, validate_contracts=False)
    rounds = all_rounds(journal)
    active = command_json(["opencode", "api", "get", "/api/session/active"]).get("data")
    require(isinstance(active, dict), "cannot verify active sessions")
    for record in rounds:
        sid = record.get("session_id")
        require(nonempty(sid) and sid not in active, "worker identity or termination is unknown")
        worker = session_info(sid, *TASK_AGENT)
        require(worker.get("parentID") == record["supervisor_session_id"]
                and worker.get("outcome") in {"succeeded", "failed", "interrupted"}
                and isinstance((worker.get("time") or {}).get("idle"), (int, float)),
                "worker is not confirmed stopped")
        no_background_work(sid)
    last = journal["last_snapshot"]
    require(all(isinstance(k, str) and isinstance(v, str) for k, v in last.items()),
            "invalid recorded source snapshot")
    current = source_snapshot()
    drifted = [name for name in set(last) | set(current)
               if last.get(name) != current.get(name) and not workflow_control_file(name)
               and name != "openspec/specs/engineering/spec.md"]
    require(not drifted, "unaccounted source changes prevent restart")
    baseline = journal.get("initial_snapshot")
    index = git_index_entries()
    if baseline is None:
        # Older journals lack a start manifest. Reconstruct only an all-added
        # execution, and prove the result against its first recorded tree hash.
        baseline = dict(last)
        for record in rounds:
            files = record.get("files_changed", [])
            require(isinstance(files, list), "cannot reconstruct legacy start")
            for name in files:
                require(isinstance(name, str) and name not in index and name in baseline,
                        "legacy baseline can only reconstruct added untracked files")
                baseline.pop(name)
        if rounds:
            require(tree_hash(baseline) == rounds[0].get("tree_before"),
                    "legacy baseline cannot be verified")
    require(isinstance(baseline, dict) and all(isinstance(k, str) and isinstance(v, str)
                                               for k, v in baseline.items()),
            "invalid execution baseline")
    require(not rounds or tree_hash(baseline) == rounds[0].get("tree_before"),
            "execution baseline does not match the first worker")
    files = []
    for name in sorted(set(baseline) | set(last)):
        if baseline.get(name) == last.get(name) or workflow_control_file(name) or name == "openspec/specs/engineering/spec.md":
            continue
        rel = Path(name)
        require(not rel.is_absolute() and ".." not in rel.parts and not name.startswith("openspec/changes/"),
                "unsafe rollback path")
        target = ROOT / rel
        require(target.parent.resolve().is_relative_to(ROOT.resolve()) and not target.is_symlink(),
                "unsafe rollback target")
        if name not in baseline:
            require(name not in index and name in current and target.is_file(),
                    "added file is staged, missing or unsafe")
            files.append({"path": name, "action": "remove", "current": current[name]})
        else:
            require(name in index, "original file cannot be reconstructed from the Git index")
            mode, oid = index[name]
            require(mode in {"100644", "100755"}, "unsupported original file mode")
            try:
                content = subprocess.run(["git", "cat-file", "blob", oid], cwd=ROOT, check=True,
                                         capture_output=True, timeout=30).stdout
            except (OSError, subprocess.SubprocessError) as exc:
                raise GateError("cannot reconstruct original file") from exc
            original_mode = stat.S_IFREG | (0o755 if mode == "100755" else 0o644)
            digest = hashlib.sha256(str(original_mode).encode() + content).hexdigest()
            require(digest == baseline[name], "Git index does not match the original file")
            files.append({"path": name, "action": "restore", "current": current.get(name),
                          "original": digest, "mode": mode, "oid": oid})
    pending = [record for record in rounds if "finished_at" not in record]
    require(not pending or (len(pending) == 1 and pending[0].get("tree_before") == tree_hash(last)),
            "pending worker source state cannot be verified")
    evidence = {"journal": hashlib.sha256(safe_runtime_path(path, "execution.json").read_bytes()).hexdigest(),
                "current_tree": tree_hash(current), "baseline_tree": tree_hash(baseline),
                "plan_fingerprint": fingerprint(path), "files": files}
    token = hashlib.sha256(json.dumps(evidence, sort_keys=True).encode()).hexdigest()
    return {**evidence, "token": token, "pending_stopped": len(pending)}


def restart_execution(path, preview, data, sid):
    require(data.get("confirmation") == f"restart {path.name}"
            and data.get("token") == preview["token"] and nonempty(data.get("reason"))
            and data.get("external_effects_resolved") is True,
            "restart requires explicit confirmation, current preview token, reason and resolved external effects")
    reports = path / "reports"
    retired = safe_runtime_path(path, f'retired/{preview["token"]}')
    require(not retired.exists(), "restart evidence already exists")
    evidence_files = []
    for file in reports.iterdir():
        if file.name in {"execution.json", "plan.json", "review.json", "apply.json", "checks"} or re.fullmatch(
                r"(?:plan|review|apply)-[0-9a-f]{64}\.json", file.name):
            require(not file.is_symlink(), "unsafe restart evidence")
            if file.is_dir():
                require(file.name == "checks" and not any(item.is_symlink() for item in file.rglob("*")),
                        "unsafe restart check logs")
            evidence_files.append(file)
    require(any(file.name == "execution.json" for file in evidence_files), "missing execution evidence")
    before = source_snapshot()
    require(tree_hash(before) == preview["current_tree"], "source changed after restart preview")
    marker = safe_runtime_path(path, "restart-in-progress.json")
    atomic_json(marker, {"change": path.name, "token": preview["token"], "session_id": sid,
                         "reason": data["reason"], "files": preview["files"]})
    retired.mkdir(parents=True)
    def sync_directory(directory):
        descriptor = os.open(directory, os.O_RDONLY)
        try:
            os.fsync(descriptor)
        finally:
            os.close(descriptor)
    sync_directory(retired.parent)
    for entry in preview["files"]:
        target = ROOT / entry["path"]
        require(source_snapshot().get(entry["path"]) == entry.get("current"),
                "source changed during rollback")
        require(not target.is_symlink() and target.parent.resolve().is_relative_to(ROOT.resolve()),
                "unsafe rollback target")
        if entry["action"] == "remove":
            require(entry["path"] not in git_index_entries(), "added file became staged during rollback")
            target.unlink()
        else:
            content = subprocess.run(["git", "cat-file", "blob", entry["oid"]], cwd=ROOT,
                                     check=True, capture_output=True, timeout=30).stdout
            original_mode = stat.S_IFREG | (0o755 if entry["mode"] == "100755" else 0o644)
            require(hashlib.sha256(str(original_mode).encode() + content).hexdigest() == entry["original"],
                    "original blob changed during rollback")
            target.parent.mkdir(parents=True, exist_ok=True)
            with tempfile.NamedTemporaryFile(dir=target.parent, delete=False) as stream:
                temporary = Path(stream.name)
                stream.write(content)
                stream.flush()
                os.fsync(stream.fileno())
            os.chmod(temporary, 0o755 if entry["mode"] == "100755" else 0o644)
            os.replace(temporary, target)
        sync_directory(target.parent)
    after = source_snapshot()
    expected = dict(before)
    for entry in preview["files"]:
        require(after.get(entry["path"]) == entry.get("original"), "rollback verification failed")
        if entry["action"] == "remove":
            expected.pop(entry["path"])
        else:
            expected[entry["path"]] = entry["original"]
    require(after == expected, "source changed during rollback")
    for file in evidence_files:
        os.replace(file, retired / file.name)
    sync_directory(retired)
    sync_directory(reports)
    contracts, _ = task_contracts((path / "tasks.md").read_text(encoding="utf-8"))
    sync_checkboxes(path, {"task_runs": [{"task_id": key, "complete": False} for key in contracts]})
    atomic_json(retired / "restart.json", {"change": path.name, "token": preview["token"],
                "session_id": sid, "reason": data["reason"], "files": preview["files"],
                "external_effects_resolved": True, "before_tree": preview["current_tree"],
                "after_tree": tree_hash(after)})
    marker.unlink()
    sync_directory(reports)
    return {"restarted": True, "retired_evidence": str(retired.relative_to(ROOT)),
            "files": preview["files"], "next_phase": "plan"}


def execution_locked(path, operation, data):
    require(isinstance(data, dict), "execution payload must be an object")
    require(not safe_runtime_path(path, "restart-in-progress.json").exists(),
            "interrupted restart requires human reconciliation")
    file = safe_runtime_path(path, "execution.json")
    tasks = (path / "tasks.md").read_text(encoding="utf-8")
    contracts, final_checks = task_contracts(tasks)
    sid = data.get("supervisor_session_id") or os.environ.get("OPENCODE_SESSION_ID")
    if operation not in {"status", "usage"}:
        actual_sid = os.environ.get("OPENCODE_SESSION_ID")
        require(not actual_sid or actual_sid == sid, "cannot impersonate another supervisor")
        supervisor_info(sid)
        data = {**data, "supervisor_session_id": sid}
    if operation in {"restart-preview", "restart"}:
        preview = restart_preview(path)
        return preview if operation == "restart-preview" else restart_execution(path, preview, data, sid)
    if operation == "reconcile-stale":
        journal = read_execution(path, require_current=False)
        require(journal["plan_fingerprint"] != fingerprint(path)
                and sid in journal["supervisor_sessions"],
                "stale reconciliation requires an existing supervisor and stale approval")
        old_plan = report(path, path.name, "plan", journal["plan_fingerprint"])
        old_review = report(path, path.name, "review", journal["plan_fingerprint"])
        require(old_plan and old_review.get("session_id") == journal["review_session_id"],
                "stale reconciliation requires original approvals")
        pending = [record for record in all_rounds(journal) if "finished_at" not in record]
        require(len(pending) == 1 and pending[0].get("session_id") == data.get("session_id"),
                "stale reconciliation requires exactly the identified pending child")
        record = pending[0]
        run = next(item for item in journal["task_runs"] if record in item["rounds"])
        snapshot = source_snapshot()
        changed = sorted(name for name in set(snapshot) | set(journal["last_snapshot"])
                         if snapshot.get(name) != journal["last_snapshot"].get(name))
        controls = [name for name in changed if workflow_control_file(name)]
        worker_files = [name for name in changed if not workflow_control_file(name)]
        require("scripts/openspec-gate.py" in controls
                and set(controls) <= {"scripts/openspec-gate.py", "scripts/test_openspec_gate.py"}
                and scoped_files(worker_files, contracts[run["task_id"]]["scope"]),
                "stale reconciliation only permits the gate fix and scoped worker changes")
        original_tree = dict(snapshot)
        for name in controls:
            if name in journal["last_snapshot"]:
                original_tree[name] = journal["last_snapshot"][name]
            else:
                original_tree.pop(name, None)
        candidate = next((json_message(m) for m in session_messages(record["session_id"])
                          if (json_message(m) or {}).get("task_id") == run["task_id"]), None)
        require(isinstance(candidate, dict) and candidate.get("tree_hash") == tree_hash(original_tree)
                and sorted(candidate.get("files_changed", [])) == worker_files
                and nonempty(data.get("failure_evidence")),
                "stale worker report must match the reconstructed pre-control tree")
        record.update(worker_failure="INVALID_REPORT", failure_evidence=data["failure_evidence"],
                      report=None, invalid_report=candidate)
        worker = session_info(record["session_id"], *TASK_AGENT)
        record["finished_at"] = (worker.get("time") or {}).get("idle")
        verify_task_session(record, run["task_id"], record["round"], record["max_rounds"], set(),
                            run["required_validations"], contracts[run["task_id"]]["environment"])
        record["files_changed"] = worker_files
        record["tree_after"] = tree_hash(original_tree)
        journal["last_snapshot"] = original_tree
        output = {"task_id": run["task_id"], "recorded": True, "status": "INVALID_REPORT"}
    elif operation == "start":
        configured_agents()
        _, value, _, review_sid = check_apply(path.name)
        if not file.exists():
            require(not any(task_checklist(tasks)[1]), "checked tasks have no journal; operator reconciliation required")
            journal = {
                "version": 1, "change": path.name, "plan_fingerprint": value,
                "review_session_id": review_sid, "supervisor_sessions": [sid],
                "task_runs": [{"task_id": task_id, "complete": False, "rounds": [],
                               "required_validations": contract["checks"]}
                              for task_id, contract in contracts.items()],
                "validations": [], "last_snapshot": source_snapshot(),
            }
            journal["initial_snapshot"] = dict(journal["last_snapshot"])
        else:
            journal = read_execution(path, require_current=False)
            if journal["plan_fingerprint"] != value:
                reauthorize_execution(path, journal, value, review_sid, sid, contracts, data)
            else:
                require(journal["review_session_id"] == review_sid,
                        "review changed; operator reconciliation required")
            if sid not in journal["supervisor_sessions"]:
                journal["supervisor_sessions"].append(sid)
            verify_approval_transitions(path, journal)
        output = execution_summary(journal)
    else:
        journal = read_execution(path)
        if operation in {"status", "usage"}:
            return execution_summary(journal) if operation == "status" else execution_usage(path, journal)
        require(sid in journal["supervisor_sessions"], "start/resume execution in this session first")
        rounds = all_rounds(journal)
        pending = [record for record in rounds if "finished_at" not in record]
        if operation == "reconcile-blocker":
            require(source_snapshot() == journal["last_snapshot"],
                    "unaccounted implementation changes; stop before reconciliation")
            output = reconcile_blocker(journal, data, sid)
        elif operation == "prepare":
            require(source_snapshot() == journal["last_snapshot"], "unaccounted implementation changes; stop")
            output = prepare_round(journal, data, contracts)
        elif operation == "diagnose":
            require(not pending, "reconcile the worker before diagnosis")
            run = task_run(journal, data.get("task_id"))
            require(run["rounds"] and not any(r.get("recovery") for r in run["rounds"]),
                    "no further diagnosis/recovery allowance")
            require((run["rounds"][-1].get("report") or {}).get("reason") not in STOP_REASONS,
                    "requirements/scope/user-decision blockers need replanning")
            if "diagnostic_pass" not in run:
                require(nonempty(data.get("cause")) and nonempty(data.get("evidence")),
                        "diagnosis needs an observed cause and evidence")
                run["diagnostic_pass"] = {
                    "started_at": time.time() * 1000, "supervisor_session_id": sid,
                    "cause": data["cause"], "evidence": data["evidence"], "max_inspections": 3,
                }
            output = run["diagnostic_pass"]
        elif operation in {"attach", "finish", "worker-failed"}:
            require(len(pending) == 1, "expected exactly one reserved/running worker")
            record = pending[0]
            task_id = next(run["task_id"] for run in journal["task_runs"] if record in run["rounds"])
            if operation == "attach":
                require("session_id" not in record, "worker already attached")
                worker_sid = data.get("session_id")
                require(worker_sid not in {r.get("session_id") for r in rounds} | set(journal["supervisor_sessions"]),
                        "worker session was already used")
                worker = session_info(worker_sid, *TASK_AGENT)
                require(worker.get("parentID") == record["supervisor_session_id"] and not worker.get("fork")
                        and (worker.get("time") or {}).get("created", 0) >= record["prepared_at"],
                        "worker is not a new child of this reservation")
                record["session_id"] = worker_sid
                output = {"task_id": task_id, "session_id": worker_sid}
            else:
                require("session_id" in record, "unknown worker: inspect supervisor launch evidence; never relaunch blindly")
                if operation == "worker-failed":
                    record.update(worker_failure=data.get("worker_failure"), failure_evidence=data.get("failure_evidence"),
                                  report=None)
                    if record["worker_failure"] == "INVALID_REPORT":
                        record["invalid_report"] = next(
                            (json_message(m) for m in session_messages(record["session_id"])
                             if (json_message(m) or {}).get("task_id") == task_id), None)
                else:
                    record["report"] = data.get("report")
                worker = session_info(record["session_id"], *TASK_AGENT)
                finished = (worker.get("time") or {}).get("idle")
                require(isinstance(finished, (int, float)) and finished >= record["prepared_at"],
                        "worker completion time cannot be verified")
                record["finished_at"] = finished
                verify_task_session(record, task_id, record["round"], record["max_rounds"], set(),
                                    task_run(journal, task_id)["required_validations"],
                                    contracts[task_id]["environment"])
                snapshot = source_snapshot()
                changed = sorted(name for name in set(snapshot) | set(journal["last_snapshot"])
                                 if snapshot.get(name) != journal["last_snapshot"].get(name))
                require(scoped_files(changed, contracts[task_id]["scope"]), "worker changed files outside approved scope")
                record["files_changed"] = changed
                record["tree_after"] = tree_hash(snapshot)
                if operation == "finish":
                    report_data = record["report"]
                    require(sorted(report_data["files_changed"]) == changed, "worker file report does not match actual changes")
                    require(report_data["tree_hash"] == tree_hash(snapshot), "worker report describes a different source tree")
                    if report_data["status"] == "SUCCESS":
                        passed = {v["command"] for v in report_data["validations"] if v["result"] == "PASS"}
                        require(set(contracts[task_id]["checks"]) <= passed, "worker omitted a required check")
                journal["last_snapshot"] = snapshot
                output = {"task_id": task_id, "recorded": True,
                          "status": (record.get("report") or {}).get("status", "INTERRUPTED")}
        elif operation == "reject-task":
            require(not pending and source_snapshot() == journal["last_snapshot"],
                    "reconcile the worker and source before rejecting acceptance")
            run = task_run(journal, data.get("task_id"))
            require(not run["complete"] and run["rounds"]
                    and (run["rounds"][-1].get("report") or {}).get("status") == "SUCCESS",
                    "only an unaccepted successful worker can be rejected")
            record = run["rounds"][-1]
            require(not record.get("acceptance_rejection"),
                    "acceptance rejection already recorded")
            require(nonempty(data.get("reason")) and nonempty(data.get("evidence")),
                    "acceptance rejection needs a reason and concrete evidence")
            record["acceptance_rejection"] = {
                "reason": data["reason"], "evidence": data["evidence"],
                "supervisor_session_id": sid, "recorded_at": time.time() * 1000,
            }
            output = {"task_id": run["task_id"], "rejected": True}
        elif operation == "complete-task":
            require(not pending, "worker still pending")
            run = task_run(journal, data.get("task_id"))
            require(run["rounds"] and (run["rounds"][-1].get("report") or {}).get("status") == "SUCCESS",
                    "cannot complete a task without verified worker success")
            require(not run["rounds"][-1].get("acceptance_rejection"),
                    "rejected worker success requires corrective recovery")
            require(data.get("acceptance_verified") is True and nonempty(data.get("evidence")),
                    "supervisor must verify acceptance and cite evidence")
            run["complete"] = True
            run["rounds"][-1]["acceptance_evidence"] = data["evidence"]
            output = {"task_id": run["task_id"], "complete": True}
        elif operation in {"validate", "validate-early"}:
            require(not pending, "reconcile the worker before validation")
            if operation == "validate":
                require(all(run["complete"] for run in journal["task_runs"]),
                        "finish all tasks before final validation")
            else:
                require(any(not run["complete"] for run in journal["task_runs"])
                        and any(run["complete"] for run in journal["task_runs"]),
                        "early validation requires accepted and unfinished tasks")
            required = set(final_checks) | {cmd for contract in contracts.values() for cmd in contract["checks"]}
            environment = ("linux" if data.get("command") in linux_checks(tasks, contracts)
                           else "host-toolchain" if data.get("command") == DOCS_CHECK else "host")
            output = run_validation(path, journal, data.get("command"), required, environment)
            if operation == "validate-early":
                output["early"] = True
        elif operation == "report":
            require(not pending and all(run["complete"] for run in journal["task_runs"]),
                    "execution is incomplete")
            current = tree_hash()
            require(current == tree_hash(journal["last_snapshot"]), "implementation changed since workers ran")
            required = set(final_checks) | {cmd for contract in contracts.values() for cmd in contract["checks"]}
            validations = [v for v in journal["validations"] if v["tree_hash"] == current]
            require(required <= {v["command"] for v in validations if v["result"] == "PASS"},
                    "required final-tree validations have not all passed")
            require(linux_checks(tasks, contracts) <= {v["command"] for v in validations
                    if v["result"] == "PASS" and v.get("environment") == "linux"},
                    "required Linux validations have not passed on Linux")
            require(DOCS_CHECK not in required or any(v["command"] == DOCS_CHECK
                    and v["result"] == "PASS" and v.get("environment") == "host-toolchain"
                    for v in validations), "required documentation validation has not passed with its toolchain")
            output = {
                "review_session_id": journal["review_session_id"], "tree_hash": current,
                "supervisor_sessions": journal["supervisor_sessions"], "task_runs": public_runs(journal),
                "approval_transitions": public_transitions(journal),
                "validations": validations, "execution_journal": "reports/execution.json",
            }
        else:
            raise GateError("unknown execution operation")
    atomic_json(file, journal)
    sync_checkboxes(path, journal)
    return output


def check_archive(name):
    path, value, sessions, review_session = check_apply(name)
    apply = report(path, name, "apply", value)
    if apply.get("review_session_id") != review_session:
        raise GateError("implementation report does not identify the current review")
    journal = read_execution(path)
    verify_approval_transitions(path, journal)
    require(apply["task_runs"] == public_runs(journal)
            and apply.get("supervisor_sessions") == journal["supervisor_sessions"]
            and apply.get("approval_transitions", []) == public_transitions(journal)
            and apply["review_session_id"] == journal["review_session_id"]
            and all(run["complete"] for run in journal["task_runs"]),
            "apply report does not match the persistent execution journal")
    tasks = (path / "tasks.md").read_text(encoding="utf-8")
    verify_task_runs(apply, tasks, sessions | {apply["session_id"]})
    for run in journal["task_runs"]:
        for record in run["rounds"]:
            recovery = record.get("recovery") or {}
            if recovery.get("kind") in {"EARLY_VALIDATION", "FINAL_VALIDATION"}:
                failed = recovery.get("failed_check")
                require(failed in journal["validations"] and failed.get("result") == "FAIL"
                        and failed.get("tree_hash") == record["tree_before"]
                        and failed.get("finished_at") <= record["prepared_at"]
                        and (recovery["kind"] != "EARLY_VALIDATION" or failed.get("early") is True),
                        "repair lacks its recorded validation failure")
                log = safe_runtime_path(path, failed["log"])
                require(hashlib.sha256(log.read_bytes()).hexdigest() == failed["log_hash"],
                        "repair validation log changed")
    current = tree_hash()
    require(apply.get("tree_hash") == current == tree_hash(journal["last_snapshot"]),
            "implementation changed since validation")
    contracts, final_checks = task_contracts(tasks)
    required = set(final_checks) | {cmd for contract in contracts.values() for cmd in contract["checks"]}
    validations = [v for v in journal["validations"] if v["tree_hash"] == current]
    require(apply["validations"] == validations
            and required <= {v["command"] for v in validations if v["result"] == "PASS"}
            and linux_checks(tasks, contracts) <= {v["command"] for v in validations
                                                   if v["result"] == "PASS"
                                                   and v.get("environment") == "linux"}
            and (DOCS_CHECK not in required or any(v["command"] == DOCS_CHECK
                 and v["result"] == "PASS" and v.get("environment") == "host-toolchain"
                 for v in validations))
            and all(v["result"] == "PASS" for v in validations), "missing final-tree validation evidence")
    for validation in validations:
        log = safe_runtime_path(path, validation["log"])
        require(hashlib.sha256(log.read_bytes()).hexdigest() == validation["log_hash"],
                "validation log changed")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("fingerprint", "tree", "drift", "execution", "record",
                                           "check-review", "check-apply", "check-archive"))
    parser.add_argument("change")
    parser.add_argument("--op", choices=("start", "status", "usage", "restart-preview", "restart", "prepare", "reconcile-blocker", "diagnose", "attach", "finish",
                                        "worker-failed", "reconcile-stale", "reject-task", "complete-task", "validate", "validate-early", "report"))
    parser.add_argument("--data", default="{}", help="JSON execution payload; never a shell program")
    parser.add_argument("--phase", choices=("plan", "review", "apply"))
    args = parser.parse_args()
    try:
        if args.action == "fingerprint":
            print(fingerprint(change_dir(args.change)))
        elif args.action == "tree":
            change_dir(args.change)
            print(tree_hash())
        elif args.action == "drift":
            print(json.dumps(drift(args.change), indent=2))
        elif args.action == "execution":
            require(args.op is not None, "execution needs --op")
            print(json.dumps(execution(args.change, args.op, json.loads(args.data)), indent=2))
        elif args.action == "record":
            require(args.phase is not None, "record needs --phase")
            print(json.dumps(record_phase(args.change, args.phase, json.loads(args.data)), indent=2))
        elif args.action == "check-review":
            check_review(args.change)
            print("PASS: planning gate")
        elif args.action == "check-apply":
            check_apply(args.change)
            print("PASS: review gate")
        else:
            check_archive(args.change)
            print("PASS: archive gate")
    except (GateError, OSError, UnicodeError, json.JSONDecodeError) as exc:
        print(f"BLOCKED: {exc}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
