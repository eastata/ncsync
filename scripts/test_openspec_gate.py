import copy
import fnmatch
import importlib.util
import json
import os
import re
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import MagicMock, patch

spec = importlib.util.spec_from_file_location("openspec_gate", Path(__file__).with_name("openspec-gate.py"))
gate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gate)
REAL_SNAPSHOT = gate.source_snapshot
REAL_VERIFY_PLAN = gate.verify_plan
PRIMARY = ("build", "openai/gpt-6.1-terra-flex")

TASKS = """## Implementation
- [ ] T01: Test the change
  Scope: `internal/demo/*`
  Acceptance: Empty input is handled without changing existing behavior.
  Category: host-unit
  Environment: host
  Validation: `go test ./internal/demo`

## Final validation
- `go vet ./...`
- `make lint`
- `make workflow-test`
"""

DOCUMENTATION_TASK = f"""- [ ] T02: Reconcile documentation
  Scope: `docs/**`
  Acceptance: {gate.DOCS_ACCEPTANCE}
  Category: documentation-build
  Environment: host-toolchain
  Validation: `{gate.DOCS_CHECK}`
"""
TASKS_WITH_DOCUMENTATION = TASKS.replace(
    "\n## Final validation", f"\n{DOCUMENTATION_TASK}\n## Final validation"
).replace("- `make workflow-test`\n", f"- `make workflow-test`\n- `{gate.DOCS_CHECK}`\n")
DOCUMENTATION_BUILD_TASKS = TASKS.replace(
    "T01: Test the change", "T01: Reconcile documentation"
).replace(
    "Scope: `internal/demo/*`", "Scope: `docs/**`"
).replace(
    "Empty input is handled without changing existing behavior.", gate.DOCS_ACCEPTANCE
).replace(
    "Category: host-unit", "Category: documentation-build"
).replace(
    "Environment: host", "Environment: host-toolchain"
).replace(
    "go test ./internal/demo", gate.DOCS_CHECK
).replace(
    "- `make workflow-test`\n", f"- `make workflow-test`\n- `{gate.DOCS_CHECK}`\n"
)


class GateTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.path = self.root / "openspec/changes/example"
        (self.path / "specs/demo").mkdir(parents=True)
        (self.path / "reports").mkdir()
        for name, text in {
            ".openspec.yaml": "schema: spec-driven\n",
            "proposal.md": "proposal\n", "design.md": "design\n",
            "tasks.md": TASKS, "specs/demo/spec.md": "delta\n",
        }.items():
            (self.path / name).write_text(text)
        self.sessions, self.messages = {}, {}
        self.running_jobs = {}
        self.snapshot = {"internal/demo/demo.go": "original"}
        self.clock, self.worker_count = 1000000, 0
        self.patch(gate, "ROOT", self.root)
        self.patch(gate, "source_snapshot", side_effect=lambda: dict(self.snapshot))
        self.patch(gate, "verify_plan")
        self.patch(gate, "command_json", side_effect=self.api)
        self.patch(gate.time, "time", side_effect=self.now)
        # The test harness's own session is not the simulated supervisor.
        env = patch.dict(os.environ)
        env.start()
        self.addCleanup(env.stop)
        os.environ.pop("OPENCODE_SESSION_ID", None)
        self.phase_report("plan")
        self.phase_report("review")
        self.register_session("ses_apply", *PRIMARY)

    def patch(self, target, attribute, *args, **kwargs):
        handle = patch.object(target, attribute, *args, **kwargs)
        result = handle.start()
        self.addCleanup(handle.stop)
        return result

    def now(self):
        self.clock += 10
        return self.clock / 1000

    def register_session(self, sid, agent, model, parent=None, created=None):
        provider, model_id = model.split("/")
        self.sessions[sid] = {
            "agent": agent, "model": {"providerID": provider, "id": model_id},
            "location": {"directory": str(self.root)}, "outcome": "succeeded",
            "time": {"created": created or self.clock, "idle": self.clock + 2},
        }
        if parent:
            self.sessions[sid]["parentID"] = parent
        self.messages[sid] = []

    def message(self, sid, data):
        session = self.sessions[sid]
        return {
            "type": "assistant", "agent": session["agent"], "model": session["model"],
            "content": [{"type": "text", "text": json.dumps(data)}],
        }

    def api(self, args):
        from urllib.parse import parse_qs, urlsplit
        url = urlsplit(args[-1])
        path = url.path
        if path.startswith("/api/agent/"):
            worker = path.endswith("ops-task")
            agent, model = gate.TASK_AGENT if worker else PRIMARY
            provider, model_id = model.split("/")
            return {"data": {"id": agent, "model": {"providerID": provider, "id": model_id},
                             "mode": "subagent" if worker else "primary",
                             "steps": gate.WORKER_STEPS if worker else 120}}
        if path == "/api/experimental/job":
            sid = parse_qs(url.query)["sessionID"][0]
            return {"data": self.running_jobs.get(sid, [])}
        sid = path.split("/")[3]
        if path.endswith("/message"):
            return {"data": self.messages[sid], "cursor": {"next": None, "previous": None}}
        return {"data": self.sessions[sid]}

    def phase_report(self, phase, **changes):
        sid = f"ses_{phase}"
        self.register_session(sid, *PRIMARY)
        data = {
            "change": "example", "phase": phase, "agent": PRIMARY[0],
            "model": PRIMARY[1], "session_id": sid,
            "inputs": ["proposal.md"], "actions": ["checked"], "outputs": ["report"],
            "validations": [{"command": "test", "result": "PASS"}],
            "unresolved_issues": [], "decision": gate.DECISIONS[phase],
            "next_phase": gate.NEXT[phase], "plan_fingerprint": gate.fingerprint(self.path),
        }
        data.update(changes)
        (self.path / f"reports/{phase}.json").write_text(json.dumps(data))
        self.messages[sid] = [self.message(sid, data)]
        return data

    def execute(self, op, **data):
        data.setdefault("supervisor_session_id", "ses_apply")
        return gate.execution("example", op, data)

    def start(self):
        return self.execute("start")

    def journal(self):
        return gate.read_execution(self.path)

    def prepare(self, **changes):
        data = {
            "task_id": "T01", "max_rounds": 2, "estimate_rationale": "Implementation and focused tests.",
            "handoff_summary": "Task acceptance, scope, checks and current progress.",
        }
        data.update(changes)
        if data.get("recovery"):
            self.execute("diagnose", task_id=data["task_id"],
                         cause=data["recovery"]["diagnosis"], evidence=data["recovery"]["evidence"],
                         **({"supervisor_session_id": data["supervisor_session_id"]}
                            if "supervisor_session_id" in data else {}))
        return self.execute("prepare", **data)

    def worker(self, prepared, status="SUCCESS", reason=None, change=True,
               change_path="internal/demo/demo.go", **changes):
        self.worker_count += 1
        sid = f"ses_worker{self.worker_count}"
        self.clock += 10
        self.register_session(sid, *gate.TASK_AGENT, parent=prepared["supervisor_session_id"],
                              created=prepared["prepared_at"] + 1)
        self.execute("attach", session_id=sid)
        files = []
        if change:
            self.snapshot[change_path] = str(self.worker_count)
            files = [change_path]
        data = {
            "task_id": prepared["task_id"], "round": prepared["round"], "max_rounds": prepared["max_rounds"],
            "status": status,
            "reason": reason or {"SUCCESS": "COMPLETED", "IN_PROGRESS": "BUDGET_EXHAUSTED",
                                 "BLOCKED": "MISSING_CONTEXT"}[status],
            "summary": "Implemented or identified the exact next step.",
            "tree_hash": gate.tree_hash(), "files_changed": files,
            "validations": [{"command": "go test ./internal/demo",
                             "result": "PASS" if status == "SUCCESS" else "FAIL"}],
            "remaining_work": ["Finish empty input handling."] if status == "IN_PROGRESS" else [],
            "blockers": ["Missing fixture behavior."] if status == "BLOCKED" else [],
        }
        data.update(changes)
        self.messages[sid] = [self.message(sid, data), {"type": "user", "text": f"Implement {prepared['task_id']}."}]
        return sid, data

    def finish(self, prepared, **options):
        _, report = self.worker(prepared, **options)
        self.execute("finish", report=report)
        return report

    def complete(self, task_id="T01"):
        return self.execute("complete-task", task_id=task_id, acceptance_verified=True,
                            evidence="Reviewed diff and focused test output against acceptance.")

    def correction(self, **changes):
        data = {"kind": "CORRECTION", "diagnosis": "Missing fixture fact.",
                "adjustment": "Supply the observed empty fixture.", "evidence": "Observed fixture and failure."}
        data.update(changes)
        return data

    def validations(self, fail=None):
        def process(args, **kwargs):
            kwargs["stdout"].write(b"focused check output\n")
            proc = MagicMock()
            proc.__enter__.return_value = proc
            proc.wait.return_value = 1 if " ".join(args) == fail else 0
            return proc
        with patch.object(gate.subprocess, "Popen", side_effect=process):
            return [self.execute("validate", command=command)
                    for command in ("go test ./internal/demo", "go vet ./...", "make lint", "make workflow-test")]

    def completed(self):
        self.start()
        self.finish(self.prepare())
        self.complete()
        self.validations()
        fields = self.execute("report")
        return self.phase_report("apply", **fields)

    def test_approved_completed_execution_allows_archive(self):
        self.completed()
        gate.check_archive("example")

    def test_review_requires_current_plan(self):
        (self.path / "reports/plan.json").unlink()
        with self.assertRaises(gate.GateError):
            gate.check_review("example")

    def test_rejected_or_missing_review_blocks_apply(self):
        self.phase_report("review", decision="REJECTED")
        with self.assertRaises(gate.GateError):
            gate.check_apply("example")
        (self.path / "reports/review.json").unlink()
        with self.assertRaises(gate.GateError):
            gate.check_apply("example")

    def test_changed_plan_or_permanent_spec_invalidates_approval(self):
        (self.path / "design.md").write_text("changed")
        with self.assertRaises(gate.GateError):
            gate.check_apply("example")
        (self.path / "design.md").write_text("design\n")
        permanent = self.root / "openspec/specs/demo/spec.md"
        permanent.parent.mkdir(parents=True)
        permanent.write_text("new constraint")
        with self.assertRaises(gate.GateError):
            gate.check_apply("example")

    def test_changed_workflow_control_invalidates_approval(self):
        (self.root / "opencode.jsonc").write_text("{}")
        with self.assertRaises(gate.GateError):
            gate.check_apply("example")

    def test_changed_openspec_config_invalidates_approval(self):
        (self.root / "openspec/config.yaml").write_text("schema: spec-driven\n")
        with self.assertRaises(gate.GateError):
            gate.check_apply("example")

    def test_nonlocal_or_unsupported_schema_is_not_silently_implemented(self):
        (self.path / "tasks.md").write_text(TASKS_WITH_DOCUMENTATION)
        status = {"isPlanningComplete": True, "schemaName": "spec-driven",
                  "root": {"path": str(self.root)}, "changeRoot": str(self.path)}
        with patch.object(gate, "command_json", return_value=status), \
                patch.object(gate.subprocess, "run"):
            REAL_VERIFY_PLAN("example")
            status["changeRoot"] = "/external/store/changes/example"
            with self.assertRaises(gate.GateError):
                REAL_VERIFY_PLAN("example")
            status["changeRoot"] = str(self.path)
            status["schemaName"] = "other"
            with self.assertRaises(gate.GateError):
                REAL_VERIFY_PLAN("example")

    def test_plan_gate_requires_a_last_documentation_task(self):
        status = {"isPlanningComplete": True, "schemaName": "spec-driven",
                  "root": {"path": str(self.root)}, "changeRoot": str(self.path)}
        invalid = (
            TASKS,
            TASKS_WITH_DOCUMENTATION.replace("T02: Reconcile documentation", "T02: Other task"),
            TASKS_WITH_DOCUMENTATION.replace("Scope: `docs/**`", "Scope: `docs/one.md`"),
            TASKS_WITH_DOCUMENTATION.replace(gate.DOCS_ACCEPTANCE, "Build the site."),
            TASKS_WITH_DOCUMENTATION.replace(f"- `{gate.DOCS_CHECK}`\n", ""),
            TASKS_WITH_DOCUMENTATION.replace("\n## Final validation", """
- [ ] T03: Another task
  Scope: `internal/demo/*`
  Acceptance: Works.
  Category: host-unit
  Environment: host
  Validation: `go test ./internal/demo`

## Final validation"""),
        )
        with patch.object(gate, "command_json", return_value=status), \
                patch.object(gate.subprocess, "run"):
            for tasks in invalid:
                with self.subTest(tasks=tasks), self.assertRaises(gate.GateError):
                    (self.path / "tasks.md").write_text(tasks)
                    REAL_VERIFY_PLAN("example")
            (self.path / "tasks.md").write_text(TASKS_WITH_DOCUMENTATION)
            REAL_VERIFY_PLAN("example")

    def test_effective_agent_limits_are_verified_before_start(self):
        original = self.api
        def wrong_steps(args):
            response = original(args)
            if "/api/agent/ops-task?" in args[-1]:
                response["data"]["steps"] = 100000
            return response
        with patch.object(gate, "command_json", side_effect=wrong_steps):
            with self.assertRaises(gate.GateError):
                self.start()
        self.assertFalse((self.path / "reports/execution.json").exists())

    def test_same_primary_session_can_plan_review_and_apply(self):
        plan = self.phase_report("plan")
        review = self.phase_report("review", session_id=plan["session_id"])
        self.assertEqual(review["session_id"], plan["session_id"])
        gate.check_apply("example")

    def test_phase_sessions_cannot_be_children_or_forks(self):
        self.sessions["ses_review"]["parentID"] = "ses_plan"
        with self.assertRaises(gate.GateError):
            gate.check_apply("example")
        self.sessions["ses_review"].pop("parentID")
        self.sessions["ses_apply"]["fork"] = {"sessionID": "ses_old"}
        with self.assertRaises(gate.GateError):
            self.start()

    def test_record_uses_current_session_and_preserves_old_report(self):
        data = {"decision": "READY_FOR_REVIEW", "next_phase": "review",
                "inputs": ["plan"], "actions": ["reviewed"], "outputs": ["report"],
                "unresolved_issues": [], "validations": [{"command": "strict", "result": "PASS"}]}
        with patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_plan"}):
            gate.record_phase("example", "plan", {**data, "session_id": "ses_forged"})
        saved = json.loads((self.path / "reports/plan.json").read_text())
        self.assertEqual(saved["session_id"], "ses_plan")
        self.assertTrue(list((self.path / "reports").glob("plan-*.json")))
        gate.check_review("example")

    def test_record_rejects_invalid_decision_and_missing_session(self):
        with self.assertRaises(gate.GateError):
            gate.record_phase("example", "plan", {})
        with patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_plan"}):
            with self.assertRaises(gate.GateError):
                gate.record_phase("example", "plan", {"decision": "BLOCKED"})

    def test_rejected_review_invalidates_previous_approval(self):
        with patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_apply"}):
            gate.record_phase("example", "review",
                              {"decision": "REJECTED", "reason": "Task is not feasible."})
        with self.assertRaises(gate.GateError):
            gate.check_apply("example")
        self.assertTrue(list((self.path / "reports").glob("review-*.json")))

    def test_same_session_records_all_phases_and_archives(self):
        common = {"inputs": ["artifacts"], "actions": ["checked"], "outputs": ["evidence"],
                  "unresolved_issues": [], "validations": [{"command": "test", "result": "PASS"}]}
        with patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_apply"}):
            gate.record_phase("example", "plan",
                              {**common, "decision": "READY_FOR_REVIEW", "next_phase": "review"})
            gate.record_phase("example", "review",
                              {**common, "decision": "APPROVED", "next_phase": "apply"})
            self.start()
            self.finish(self.prepare())
            self.complete()
            self.validations()
            gate.record_phase("example", "apply",
                              {**common, "decision": "COMPLETED", "next_phase": "archive"})
            gate.check_archive("example")

    def test_explicit_message_order_and_pagination(self):
        calls = []
        def pages(args):
            calls.append(args[-1])
            if "cursor=" not in args[-1]:
                return {"data": [{"type": "user"}], "cursor": {"next": "opaque +/"}}
            return {"data": [self.message("ses_review", {"phase": "review"})], "cursor": {"next": None}}
        with patch.object(gate, "command_json", side_effect=pages):
            self.assertEqual(len(gate.session_messages("ses_review")), 2)
        self.assertIn("order=desc", calls[0])
        self.assertIn("cursor=opaque+%2B%2F", calls[1])
        self.assertNotIn("order=", calls[1])

    def test_repeated_message_cursor_fails_closed(self):
        with patch.object(gate, "command_json", return_value={"data": [], "cursor": {"next": "same"}}):
            with self.assertRaises(gate.GateError):
                gate.session_messages("ses_review")

    def test_invalid_name_missing_artifact_and_symlink_rejected(self):
        with self.assertRaises(gate.GateError):
            gate.change_dir("../example")
        (self.path / "design.md").unlink()
        with self.assertRaises(gate.GateError):
            gate.fingerprint(self.path)
        (self.path / "design.md").symlink_to(self.path / "proposal.md")
        with self.assertRaises(gate.GateError):
            gate.fingerprint(self.path)

    def test_task_ids_and_machine_readable_contracts_required(self):
        self.assertEqual(gate.task_checklist(TASKS), (["T01"], [False]))
        for text in (TASKS.replace("T01: ", ""), TASKS + "- [ ] T01: Duplicate\n",
                     TASKS.replace("  Acceptance:", "  Missing:"),
                     TASKS.replace("  Scope:", "  Missing:"),
                     TASKS.replace("  Validation:", "  Missing:"),
                     TASKS.replace("- `make lint`\n", "")):
            with self.subTest(text=text), self.assertRaises(gate.GateError):
                gate.task_contracts(text)
        for scope in ("../outside/*", "/outside/*", "*"):
            with self.subTest(scope=scope), self.assertRaises(gate.GateError):
                gate.task_contracts(TASKS.replace("internal/demo/*", scope))
        with self.assertRaises(gate.GateError):
            gate.task_contracts(TASKS.replace("  Acceptance: Empty input is handled without changing existing behavior.",
                                             "  Acceptance:"))
        with self.assertRaises(gate.GateError):
            gate.task_contracts(TASKS.replace("`go test ./internal/demo`", "`sh -c true`"))

    def test_initial_round_limit_is_hard_bounded(self):
        self.start()
        for maximum in (0, -1, 4, 1000000, True):
            with self.subTest(maximum=maximum), self.assertRaises(gate.GateError):
                self.prepare(max_rounds=maximum)

    def test_task_and_global_limits(self):
        many = TASKS.replace("- [ ] T01: Test the change\n", "".join(
            f"- [ ] T{i:02}: Task\n  Scope: `internal/demo/*`\n  Acceptance: Works.\n  Category: host-unit\n  Environment: host\n"
            "  Validation: `go test ./internal/demo`\n" for i in range(1, 22)))
        with self.assertRaises(gate.GateError):
            gate.task_contracts(many)
        self.start()
        with patch.object(gate, "MAX_TOTAL_ROUNDS", 0), self.assertRaises(gate.GateError):
            self.prepare()

    def test_pending_reservation_prevents_parallel_launch(self):
        self.start()
        self.prepare()
        with self.assertRaises(gate.GateError):
            self.prepare()
        self.assertEqual(self.journal()["task_runs"][0]["rounds"][0]["round"], 1)

    def test_tasks_start_in_dependency_order(self):
        file = self.path / "tasks.md"
        file.write_text(TASKS.replace("\n## Final validation", """
- [ ] T02: Follow up
  Scope: `internal/demo/*`
  Acceptance: The next behavior works.
  Category: host-unit
  Environment: host
  Validation: `go test ./internal/demo`

## Final validation"""))
        self.phase_report("plan")
        self.phase_report("review")
        self.start()
        self.assertEqual(self.execute("status")["tasks"][1]["next_action"], "WAIT")
        with self.assertRaises(gate.GateError):
            self.prepare(task_id="T02")
        self.finish(self.prepare())
        self.complete()
        self.finish(self.prepare(task_id="T02"))
        self.complete("T02")
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")

    def test_worker_must_be_new_child_of_supervisor(self):
        self.start()
        prepared = self.prepare()
        self.register_session("ses_old", *gate.TASK_AGENT, parent="ses_other",
                              created=prepared["prepared_at"] + 1)
        with self.assertRaises(gate.GateError):
            self.execute("attach", session_id="ses_old")
        self.sessions["ses_old"]["parentID"] = "ses_apply"
        self.sessions["ses_old"]["time"]["created"] = prepared["prepared_at"] - 1
        with self.assertRaises(gate.GateError):
            self.execute("attach", session_id="ses_old")

    def test_worker_cannot_reuse_session_or_receive_followup(self):
        self.start()
        prepared = self.prepare()
        sid, data = self.worker(prepared)
        self.messages[sid].append({"type": "user"})
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)

    def test_idle_worker_with_running_background_shell_cannot_finish(self):
        self.start()
        sid, data = self.worker(self.prepare())
        self.running_jobs[sid] = [{"kind": "shell", "status": "running", "sessionID": sid}]
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)
        self.running_jobs[sid] = []
        self.execute("finish", report=data)

    def test_worker_prompt_must_be_narrow_without_attachments(self):
        self.start()
        sid, data = self.worker(self.prepare())
        self.messages[sid][-1]["text"] = "x" * (gate.MAX_TASK_PROMPT_CHARS + 1)
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)
        self.messages[sid][-1].update(text="Implement T01.", files=[{"path": "entire-change.md"}])
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)

    def test_worker_model_steps_and_report_are_verified(self):
        self.start()
        sid, data = self.worker(self.prepare())
        self.sessions[sid]["model"]["id"] = "wrong"
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)
        self.sessions[sid]["model"]["id"] = gate.TASK_AGENT[1].split("/")[1]
        prompt = {"type": "user", "text": "Implement T01."}
        self.messages[sid] = [self.message(sid, data)] * (gate.WORKER_STEPS + 1) + [prompt]
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)
        self.messages[sid] = [self.message(sid, {**data, "summary": "different"}), prompt]
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)

    def test_success_requires_all_focused_checks_and_no_remaining_work(self):
        self.start()
        sid, data = self.worker(self.prepare(), validations=[{"command": "true", "result": "PASS"}])
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)
        data["validations"] = [{"command": "go test ./internal/demo", "result": "PASS"}]
        data["remaining_work"] = ["not really done"]
        self.messages[sid][0] = self.message(sid, data)
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)

    def test_worker_file_list_scope_and_tree_must_match(self):
        self.start()
        sid, data = self.worker(self.prepare(), files_changed=[])
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)
        data["files_changed"] = ["internal/demo/demo.go"]
        data["tree_hash"] = "0" * 64
        self.messages[sid][0] = self.message(sid, data)
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)
        self.snapshot["internal/other/other.go"] = "unapproved"
        data.update(files_changed=sorted(self.snapshot), tree_hash=gate.tree_hash())
        self.messages[sid][0] = self.message(sid, data)
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)

    def test_protected_paths_cannot_be_scoped_in(self):
        for name in ("AGENTS.md", ".agents/skills/custom/SKILL.md", "opencode.jsonc",
                     "nested/opencode.json", "nested/AGENTS.md", "Makefile",
                     "scripts/test_openspec_gate.py", ".github/AGENTS.md",
                     ".github/.opencode/agents/ops-task.md"):
            with self.subTest(name=name):
                self.assertFalse(gate.scoped_files([name], ["*"]))

    def test_github_files_are_scoped_implementation_not_controls(self):
        for name in (".github/workflows/release.yml", ".github/workflows/tests.yml",
                     ".github/release/helper.py", ".github/CODEOWNERS"):
            with self.subTest(name=name):
                self.assertTrue(gate.scoped_files([name], [".github/**"]))
                self.assertFalse(gate.scoped_files([name], ["internal/demo/*"]))
                self.assertFalse(gate.workflow_control_file(name))
        self.assertTrue(gate.workflow_control_file(".github/AGENTS.md"))
        self.assertTrue(gate.workflow_control_file(".github/.opencode/agents/ops-task.md"))
        with self.assertRaises(gate.GateError):
            gate.control_only_transition({}, {".github/workflows/release.yml": "changed"})

    def test_github_workflow_fingerprint_and_worker_attribution(self):
        workflow = self.root / ".github/workflows/release.yml"
        workflow.parent.mkdir(parents=True)
        before = gate.fingerprint(self.path)
        workflow.write_text("release workflow\n")
        self.assertEqual(gate.fingerprint(self.path), before)
        tasks = (self.path / "tasks.md")
        tasks.write_text(tasks.read_text().replace("`internal/demo/*`", "`.github/workflows/*`"))
        self.phase_report("plan")
        self.phase_report("review")
        self.start()
        prepared = self.prepare()
        self.snapshot[".github/workflows/release.yml"] = "new workflow"
        _, report = self.worker(prepared, change=False,
                                files_changed=[".github/workflows/release.yml"])
        self.execute("finish", report=report)
        self.complete()
        self.assertEqual(self.journal()["last_snapshot"][".github/workflows/release.yml"],
                         "new workflow")
        self.snapshot[".github/workflows/release.yml"] = "unaccounted edit"
        with self.assertRaises(gate.GateError):
            self.execute("prepare", task_id="T01", handoff_summary="Unexpected edit.")

    def test_checkbox_only_helper_and_acceptance_required(self):
        self.start()
        before = gate.fingerprint(self.path)
        self.finish(self.prepare())
        with self.assertRaises(gate.GateError):
            self.execute("complete-task", task_id="T01")
        self.complete()
        self.assertIn("- [x] T01:", (self.path / "tasks.md").read_text())
        self.assertEqual(before, gate.fingerprint(self.path))

    def test_checkbox_update_preserves_crlf_and_repairs_after_journal_commit(self):
        file = self.path / "tasks.md"
        file.write_bytes(TASKS.replace("\n", "\r\n").encode())
        self.phase_report("plan")
        self.phase_report("review")
        self.start()
        before = file.read_bytes()
        self.finish(self.prepare())
        with patch.object(gate, "sync_checkboxes", side_effect=OSError("interrupted update")):
            with self.assertRaises(OSError):
                self.complete()
        self.assertTrue(self.journal()["task_runs"][0]["complete"])
        self.assertEqual(file.read_bytes(), before)
        self.start()
        self.assertEqual(file.read_bytes(), before.replace(b"[ ] T01", b"[x] T01"))

    def test_in_progress_uses_fresh_sessions(self):
        self.start()
        self.finish(self.prepare(), status="IN_PROGRESS")
        self.finish(self.prepare())
        self.complete()
        journal = self.journal()
        rounds = journal["task_runs"][0]["rounds"]
        self.assertNotEqual(rounds[0]["session_id"], rounds[1]["session_id"])
        self.assertEqual(rounds[1]["handoff_from"], rounds[0]["session_id"])

    def test_blocked_then_one_corrective_recovery_is_accepted(self):
        self.start()
        self.finish(self.prepare(), status="BLOCKED")
        with self.assertRaises(gate.GateError):
            self.prepare()
        self.finish(self.prepare(recovery=self.correction()))
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")

    def test_unaccepted_success_can_be_corrected_and_archived(self):
        self.start()
        self.finish(self.prepare(max_rounds=3))
        with self.assertRaises(gate.GateError):
            self.prepare(recovery=self.correction())
        self.execute("reject-task", task_id="T01", reason="Missing assertion.",
                     evidence="demo_test.go does not check the resumed state.")
        with self.assertRaises(gate.GateError):
            self.complete()
        prepared = self.prepare(recovery=self.correction())
        self.assertEqual(prepared["round"], 2)
        self.assertEqual(prepared["max_rounds"], 3)
        self.finish(prepared)
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")
        rounds = self.journal()["task_runs"][0]["rounds"]
        self.assertEqual(rounds[0]["report"]["status"], "SUCCESS")
        self.assertIn("resumed state", rounds[0]["acceptance_rejection"]["evidence"])
        self.assertNotIn("acceptance_evidence", rounds[0])

    def test_rejected_success_with_progress_uses_remaining_normal_rounds(self):
        self.start()
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "START")
        self.finish(self.prepare(max_rounds=3))
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "VERIFY_ACCEPTANCE")
        self.execute("reject-task", task_id="T01", reason="Missing test.", evidence="No assertion.")
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "CONTINUE")
        self.register_session("ses_resume", *PRIMARY)
        self.execute("start", supervisor_session_id="ses_resume")
        prepared = self.prepare(supervisor_session_id="ses_resume")
        self.assertEqual(prepared["round"], 2)
        self.assertNotIn("recovery", prepared)
        self.finish(prepared)
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")

    def test_rejected_success_without_source_progress_needs_diagnosed_recovery(self):
        self.start()
        self.finish(self.prepare(max_rounds=3), change=False)
        self.execute("reject-task", task_id="T01", reason="Missing test.", evidence="No assertion.")
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "DIAGNOSE_OR_RECOVER")
        with self.assertRaises(gate.GateError):
            self.prepare()
        prepared = self.prepare(recovery=self.correction())
        self.finish(prepared)
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")

    def test_multiple_rejected_successes_use_rounds_then_one_recovery(self):
        self.start()
        self.finish(self.prepare(max_rounds=2))
        self.execute("reject-task", task_id="T01", reason="First gap.", evidence="First assertion missing.")
        self.finish(self.prepare())
        self.execute("reject-task", task_id="T01", reason="Second gap.", evidence="Second assertion missing.")
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "DIAGNOSE_OR_RECOVER")
        with self.assertRaises(gate.GateError):
            self.prepare()
        prepared = self.prepare(recovery=self.correction())
        self.assertEqual(prepared["max_rounds"], 3)
        self.finish(prepared)
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")

    def test_failed_acceptance_of_recovery_is_recorded_and_stops(self):
        self.start()
        self.finish(self.prepare(max_rounds=1))
        self.execute("reject-task", task_id="T01", reason="Missing test.", evidence="No assertion.")
        self.finish(self.prepare(recovery=self.correction()))
        self.execute("reject-task", task_id="T01", reason="Still missing.", evidence="No assertion after repair.")
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "STOP")
        with self.assertRaises(gate.GateError):
            self.complete()
        with self.assertRaises(gate.GateError):
            self.prepare(recovery=self.correction())

    def test_rejected_corrective_success_uses_unused_initial_round_and_archives(self):
        self.start()
        sid, _ = self.worker(self.prepare(max_rounds=3), tree_hash="NOT_COMPUTED")
        self.execute("worker-failed", worker_failure="INVALID_REPORT", failure_evidence="Missing tree hash.")
        self.finish(self.prepare(recovery=self.correction()))
        self.execute("reject-task", task_id="T01", reason="Unsafe mode.", evidence="Existing mode changes.")
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "CONTINUE")
        prepared = self.prepare()
        self.assertEqual(prepared["round"], 3)
        self.assertNotIn("recovery", prepared)
        self.finish(prepared)
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")
        self.assertEqual(self.journal()["task_runs"][0]["rounds"][0]["session_id"], sid)

    def test_rejected_corrective_success_without_progress_stops(self):
        self.start()
        self.finish(self.prepare(max_rounds=3), status="BLOCKED")
        self.finish(self.prepare(recovery=self.correction()), change=False)
        self.execute("reject-task", task_id="T01", reason="Still wrong.", evidence="No fix.")
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "STOP")
        with self.assertRaises(gate.GateError):
            self.prepare()

    def test_invalid_report_with_scoped_progress_uses_initial_round(self):
        self.start()
        sid, data = self.worker(self.prepare(max_rounds=3), tree_hash="NOT_COMPUTED")
        self.execute("worker-failed", worker_failure="INVALID_REPORT", failure_evidence="Missing hash.")
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "CONTINUE")
        self.finish(self.prepare())
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")
        self.assertEqual(self.journal()["task_runs"][0]["rounds"][0]["invalid_report"], data)

    def test_invalid_report_terminal_reason_does_not_continue(self):
        self.start()
        self.worker(self.prepare(max_rounds=3), status="BLOCKED", reason="REQUIREMENT_CONFLICT",
                    tree_hash="NOT_COMPUTED")
        self.execute("worker-failed", worker_failure="INVALID_REPORT", failure_evidence="Missing hash.")
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "STOP")
        with self.assertRaises(gate.GateError):
            self.prepare()
        with self.assertRaises(gate.GateError):
            self.prepare(recovery=self.correction())

    def test_user_reconciliation_of_false_handoff_preserves_report_and_budget(self):
        self.start()
        self.finish(self.prepare(max_rounds=3), status="BLOCKED", reason="REQUIREMENT_CONFLICT")
        before = self.journal()["task_runs"][0]["rounds"][0]["report"]
        with self.assertRaises(gate.GateError):
            self.prepare()
        with self.assertRaises(gate.GateError):
            self.execute("reconcile-blocker", task_id="T01", resolution="FALSE_HANDOFF",
                         requirements_unchanged=True, user_authorized=False,
                         evidence="The handoff was wrong.",
                         authorization_evidence="No authorization.")
        with self.assertRaises(gate.GateError):
            self.execute("reconcile-blocker", task_id="T01", resolution="FALSE_HANDOFF",
                         requirements_unchanged=False, user_authorized=True,
                         evidence="The task requirement changed.",
                         authorization_evidence="User authorized reconciliation.")
        result = self.execute(
            "reconcile-blocker", task_id="T01", resolution="FALSE_HANDOFF",
            requirements_unchanged=True, user_authorized=True,
            evidence="The inspected implementation disproves the handoff assertion.",
            authorization_evidence="The user explicitly authorized direct workflow reconciliation.",
        )
        self.assertEqual(result["next_action"], "CONTINUE")
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "CONTINUE")
        reconciled = self.journal()["task_runs"][0]["rounds"][0]
        self.assertEqual(reconciled["report"], before)
        self.assertEqual(reconciled["human_reconciliation"]["resolution"], "FALSE_HANDOFF")
        prepared = self.prepare()
        self.assertEqual((prepared["round"], prepared["max_rounds"]), (2, 3))
        self.assertNotIn("recovery", prepared)
        self.finish(prepared)
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")

    def test_blocked_round_tree_accepts_only_approved_control_transition(self):
        before = {"docs/configuration.md": "a"}
        after = {**before, "scripts/openspec-gate.py": "b"}
        record = {"launch_index": 7, "tree_after": gate.tree_hash(before)}
        journal = {
            "last_snapshot": after,
            "approval_transitions": [{
                "after_launch": 7,
                "tree_before": gate.tree_hash(before),
                "tree_after": gate.tree_hash(after),
            }],
        }
        self.assertTrue(gate.blocked_round_tree_is_current(journal, record))
        journal["approval_transitions"][0]["tree_before"] = "0" * 64
        self.assertFalse(gate.blocked_round_tree_is_current(journal, record))
        journal["approval_transitions"][0]["tree_before"] = gate.tree_hash(before)
        journal["last_snapshot"] = {**after, "internal/demo/demo.go": "unaccounted"}
        self.assertFalse(gate.blocked_round_tree_is_current(journal, record))

    def test_reconciled_continuation_archives_across_control_transitions(self):
        self.start()
        self.finish(self.prepare(max_rounds=3), status="BLOCKED", reason="REQUIREMENT_CONFLICT")
        self.update_workflow_and_reapprove("before-reconciliation")
        self.execute("start", unchanged_started_requirements=True,
                     reauthorization_evidence="Compared the original task and worker prompt.")
        self.execute("reconcile-blocker", task_id="T01", resolution="FALSE_HANDOFF",
                     requirements_unchanged=True, user_authorized=True,
                     evidence="The inspected implementation disproves the handoff assertion.",
                     authorization_evidence="The user authorized reconciliation.")
        self.update_workflow_and_reapprove("after-reconciliation")
        self.execute("start", unchanged_started_requirements=True,
                     reauthorization_evidence="Compared the unchanged task and worker prompt.")
        self.finish(self.prepare())
        self.complete()
        self.validations()
        fields = self.execute("report")
        apply = self.phase_report("apply", **fields)
        gate.check_archive("example")

        tampered = copy.deepcopy(apply)
        tampered["approval_transitions"][1]["tree_before"] = "0" * 64
        with self.assertRaisesRegex(gate.GateError, "approval transition does not match worker history"):
            gate.verify_task_runs(tampered, (self.path / "tasks.md").read_text(), {"ses_plan", "ses_review", "ses_apply"})

        tampered = copy.deepcopy(apply)
        tampered["task_runs"][0]["rounds"][1]["tree_before"] = "0" * 64
        with self.assertRaisesRegex(gate.GateError, "unaccounted source changes between workers"):
            gate.verify_task_runs(tampered, (self.path / "tasks.md").read_text(), {"ses_plan", "ses_review", "ses_apply"})

    def test_status_guides_pending_blocked_and_terminal_outcomes(self):
        self.start()
        prepared = self.prepare(max_rounds=3)
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "RECONCILE_PENDING")
        self.finish(prepared, status="BLOCKED")
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "DIAGNOSE_OR_RECOVER")
        self.finish(self.prepare(recovery=self.correction()), status="IN_PROGRESS")
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "STOP")

    def test_rejected_success_blocks_next_task_until_corrected(self):
        file = self.path / "tasks.md"
        file.write_text(TASKS.replace("\n## Final validation", """
- [ ] T02: Follow up
  Scope: `internal/demo/*`
  Acceptance: The next behavior works.
  Category: host-unit
  Environment: host
  Validation: `go test ./internal/demo`

## Final validation"""))
        self.phase_report("plan")
        self.phase_report("review")
        self.start()
        self.finish(self.prepare())
        self.execute("reject-task", task_id="T01", reason="Missing test.", evidence="No assertion.")
        with self.assertRaises(gate.GateError):
            self.prepare(task_id="T02")
        self.finish(self.prepare(recovery=self.correction()))
        self.complete()
        self.finish(self.prepare(task_id="T02"))
        self.complete("T02")
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")

    def test_rejected_success_uses_one_recovery_and_preserves_budget_on_resume(self):
        self.start()
        self.finish(self.prepare(max_rounds=1))
        with self.assertRaises(gate.GateError):
            self.execute("reject-task", task_id="T01", reason="Missing test.", evidence="")
        self.execute("reject-task", task_id="T01", reason="Missing test.", evidence="No assertion.")
        with self.assertRaises(gate.GateError):
            self.execute("reject-task", task_id="T01", reason="Other.", evidence="Other.")
        self.register_session("ses_resume", *PRIMARY)
        summary = self.execute("start", supervisor_session_id="ses_resume")
        self.assertTrue(summary["tasks"][0]["last_round"]["acceptance_rejection"])
        prepared = self.prepare(supervisor_session_id="ses_resume", recovery=self.correction())
        self.assertEqual(prepared["max_rounds"], 2)
        self.finish(prepared, status="IN_PROGRESS")
        with self.assertRaises(gate.GateError):
            self.prepare(supervisor_session_id="ses_resume", recovery=self.correction())

    def test_cannot_reject_accepted_success_or_use_wrong_recovery(self):
        self.start()
        self.finish(self.prepare())
        self.execute("reject-task", task_id="T01", reason="Missing test.", evidence="No assertion.")
        with self.assertRaises(gate.GateError):
            self.prepare(recovery=self.correction(kind="FINAL_VALIDATION", failed_check={"result": "FAIL"}))

    def test_accepted_success_still_requires_final_validation_failure(self):
        self.start()
        self.finish(self.prepare())
        self.complete()
        with self.assertRaises(gate.GateError):
            self.execute("reject-task", task_id="T01", reason="Missing test.", evidence="No assertion.")
        with self.assertRaises(gate.GateError):
            self.prepare(recovery=self.correction())

    def test_rejection_checks_source_and_archive_rejects_missing_evidence(self):
        self.start()
        self.finish(self.prepare())
        self.snapshot["internal/demo/demo.go"] = "unaccounted"
        with self.assertRaises(gate.GateError):
            self.execute("reject-task", task_id="T01", reason="Missing test.", evidence="No assertion.")
        self.snapshot["internal/demo/demo.go"] = "1"
        self.execute("reject-task", task_id="T01", reason="Missing test.", evidence="No assertion.")
        self.finish(self.prepare(recovery=self.correction()))
        self.complete()
        self.validations()
        journal = self.journal()
        del journal["task_runs"][0]["rounds"][0]["acceptance_rejection"]["evidence"]
        (self.path / "reports/execution.json").write_text(json.dumps(journal))
        self.phase_report("apply", **self.execute("report"))
        with self.assertRaises(gate.GateError):
            gate.check_archive("example")

    def test_exhausted_budget_gets_exactly_one_extra_round(self):
        self.start()
        self.finish(self.prepare(max_rounds=1), status="IN_PROGRESS")
        with self.assertRaises(gate.GateError):
            self.prepare()
        prepared = self.prepare(recovery=self.correction())
        self.assertEqual(prepared["max_rounds"], 2)
        self.finish(prepared)
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")
        with self.assertRaises(gate.GateError):
            self.prepare(recovery=self.correction())

    def test_failed_recovery_stops_even_with_unused_normal_budget(self):
        self.start()
        self.finish(self.prepare(max_rounds=3), status="BLOCKED")
        self.finish(self.prepare(recovery=self.correction()), status="IN_PROGRESS")
        with self.assertRaises(gate.GateError):
            self.prepare()

    def test_bad_requirements_or_scope_cannot_be_automatically_retried(self):
        self.start()
        self.finish(self.prepare(), status="BLOCKED", reason="REQUIREMENT_CONFLICT")
        with self.assertRaises(gate.GateError):
            self.prepare(recovery=self.correction())

    def test_diagnosis_pass_survives_resume_without_new_allowance(self):
        self.start()
        self.finish(self.prepare(), status="BLOCKED")
        first = self.execute("diagnose", task_id="T01", cause="Missing fact.", evidence="Fixture.")
        self.register_session("ses_resume", *PRIMARY)
        self.execute("start", supervisor_session_id="ses_resume")
        resumed = self.execute("diagnose", task_id="T01", supervisor_session_id="ses_resume",
                               cause="Try restarting diagnosis.", evidence="Different.")
        self.assertEqual(first, resumed)
        self.assertEqual(resumed["max_inspections"], 3)

    def test_no_progress_cannot_consume_another_normal_round(self):
        self.start()
        self.finish(self.prepare(max_rounds=3), status="IN_PROGRESS", change=False)
        self.finish(self.prepare(), status="IN_PROGRESS", change=False)
        with self.assertRaises(gate.GateError):
            self.prepare()

    def test_resume_keeps_round_budget_and_partial_changes(self):
        self.start()
        self.finish(self.prepare(max_rounds=1), status="IN_PROGRESS")
        self.register_session("ses_resume", *PRIMARY)
        summary = self.execute("start", supervisor_session_id="ses_resume")
        self.assertEqual(summary["rounds_used"], 1)
        with self.assertRaises(gate.GateError):
            self.execute("prepare", supervisor_session_id="ses_resume", task_id="T01",
                         max_rounds=3, estimate_rationale="reset", handoff_summary="retry")

    def test_resume_can_reconcile_attached_worker_from_original_supervisor(self):
        self.start()
        sid, data = self.worker(self.prepare())
        self.register_session("ses_resume", *PRIMARY)
        self.execute("start", supervisor_session_id="ses_resume")
        self.execute("finish", supervisor_session_id="ses_resume", report=data)
        self.assertEqual(self.journal()["task_runs"][0]["rounds"][0]["session_id"], sid)

    def test_checked_task_without_journal_is_not_silently_adopted(self):
        (self.path / "tasks.md").write_text(TASKS.replace("[ ]", "[x]"))
        with self.assertRaises(gate.GateError):
            self.start()

    def test_stale_or_corrupt_journal_is_never_reset(self):
        self.start()
        file = self.path / "reports/execution.json"
        file.write_text("broken")
        with self.assertRaises(gate.GateError):
            self.start()
        self.assertEqual(file.read_text(), "broken")

    def update_workflow_and_reapprove(self, value="changed-control"):
        (self.root / "opencode.json").write_text(json.dumps({"changed": value}))
        self.snapshot["opencode.json"] = value
        common = {"inputs": ["artifacts"], "actions": ["reviewed"], "outputs": ["evidence"],
                  "unresolved_issues": [], "validations": [{"command": "strict", "result": "PASS"}]}
        with patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_apply"}):
            gate.record_phase("example", "plan",
                              {**common, "decision": "READY_FOR_REVIEW", "next_phase": "review"})
            gate.record_phase("example", "review",
                              {**common, "decision": "APPROVED", "next_phase": "apply"})

    def test_workflow_reauthorization_preserves_rounds_and_archives(self):
        self.start()
        self.finish(self.prepare(max_rounds=2))
        self.execute("reject-task", task_id="T01", reason="Missing test.", evidence="No assertion.")
        self.execute("diagnose", task_id="T01", cause="Missing assertion.", evidence="Inspected test.")
        old = self.journal()
        self.update_workflow_and_reapprove()
        with self.assertRaises(gate.GateError):
            self.start()
        self.execute("start", unchanged_started_requirements=True,
                     reauthorization_evidence="Compared the approved task and prior worker prompt.")
        journal = self.journal()
        self.assertEqual(journal["task_runs"], old["task_runs"])
        self.assertEqual(journal["task_runs"][0]["max_rounds"], 2)
        self.assertEqual(len(journal["approval_transitions"]), 1)
        self.assertEqual(journal["approval_transitions"][0]["changed_controls"], ["opencode.json"])
        self.finish(self.prepare())
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")
        self.assertTrue(list((self.path / "reports").glob("plan-*.json")))
        self.assertTrue(list((self.path / "reports").glob("review-*.json")))

    def test_reauthorization_before_first_worker_archives(self):
        self.start()
        self.update_workflow_and_reapprove()
        self.execute("start", unchanged_started_requirements=True,
                     reauthorization_evidence="No task has started.")
        self.finish(self.prepare())
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")

    def test_multiple_reauthorizations_bridge_same_worker_boundary(self):
        self.start()
        self.finish(self.prepare(), status="IN_PROGRESS")
        for value in ("first-control", "second-control"):
            self.update_workflow_and_reapprove(value)
            self.execute("start", unchanged_started_requirements=True,
                         reauthorization_evidence="Compared the worker prompt.")
        self.assertEqual(len(self.journal()["approval_transitions"]), 2)
        self.finish(self.prepare())
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")

    def test_reauthorization_blocks_pending_or_accepted_work(self):
        self.start()
        self.prepare()
        with self.assertRaises(gate.GateError):
            self.update_workflow_and_reapprove()

    def test_reauthorization_blocks_unaccounted_noncontrol_source(self):
        self.start()
        self.finish(self.prepare(), status="IN_PROGRESS")
        self.snapshot["internal/demo/demo.go"] = "unaccounted edit"
        with self.assertRaises(gate.GateError):
            self.update_workflow_and_reapprove()

    def test_reauthorization_requires_evidence_for_accepted_work(self):
        self.start()
        self.finish(self.prepare())
        self.complete()
        old = self.journal()["task_runs"]
        self.update_workflow_and_reapprove()
        with self.assertRaises(gate.GateError):
            self.execute("start", unchanged_started_requirements=True,
                         reauthorization_evidence="Compared the worker prompt.")
        self.execute("start", unchanged_started_requirements=True,
                     reauthorization_evidence="Compared the worker prompt.",
                     accepted_tasks_verified=True, accepted_tasks_evidence="Reviewed accepted task and evidence.")
        self.assertEqual(old, self.journal()["task_runs"])
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")

    def test_completed_change_reauthorizes_and_revalidates_without_losing_evidence(self):
        self.completed()
        old_journal = self.journal()
        old_apply = (self.path / "reports/apply.json").read_bytes()
        self.update_workflow_and_reapprove()
        self.execute("start", unchanged_started_requirements=True,
                     reauthorization_evidence="Compared started task and original prompt.",
                     accepted_tasks_verified=True, accepted_tasks_evidence="Reverified accepted behavior.")
        with self.assertRaises(gate.GateError):
            self.execute("report")
        self.assertEqual(self.journal()["task_runs"], old_journal["task_runs"])
        self.assertEqual(self.journal()["validations"], old_journal["validations"])
        self.validations()
        with patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_apply"}):
            gate.record_phase("example", "apply", {
                "decision": "COMPLETED", "next_phase": "archive", "inputs": ["approval"],
                "actions": ["revalidated"], "outputs": ["report"], "unresolved_issues": [],
            })
        backups = list((self.path / "reports").glob("apply-*.json"))
        self.assertEqual(len(backups), 1)
        self.assertEqual(json.loads(backups[0].read_bytes()), json.loads(old_apply))
        gate.check_archive("example")

    def test_drift_reports_source_and_normalized_artifact_changes_read_only(self):
        common = {"decision": "READY_FOR_REVIEW", "next_phase": "review", "inputs": ["artifacts"],
                  "actions": ["planned"], "outputs": ["plan"], "unresolved_issues": [],
                  "validations": [{"command": "strict", "result": "PASS"}]}
        with patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_apply"}):
            gate.record_phase("example", "plan", common)
        self.phase_report("review")
        self.start()
        (self.path / "tasks.md").write_text(TASKS.replace("[ ]", "[x]"))
        self.snapshot["opencode.json"] = "new"
        self.snapshot["internal/demo/demo.go"] = "unaccounted"
        journal_before = (self.path / "reports/execution.json").read_bytes()
        result = gate.drift("example")
        self.assertEqual(result["planning_artifact_changes"], [])
        self.assertEqual(result["source_changes"], [
            {"path": "internal/demo/demo.go", "change": "modified"},
            {"path": "opencode.json", "change": "added"},
        ])
        self.assertEqual(result["pending_rounds"], 0)
        self.assertEqual((self.path / "reports/execution.json").read_bytes(), journal_before)
        (self.path / "design.md").write_text("changed requirements")
        self.assertEqual(gate.drift("example")["planning_artifact_changes"],
                         [{"path": "design.md", "change": "modified"}])

    def test_drift_marks_legacy_planning_snapshot_unknown(self):
        self.start()
        result = gate.drift("example")
        self.assertIsNone(result["planning_artifact_changes"])
        self.assertIn("older plan", result["note"])

    def test_drift_without_execution_or_with_changed_task_contract(self):
        result = gate.drift("example")
        self.assertIsNone(result["source_changes"])
        self.assertIsNone(result["pending_rounds"])
        self.start()
        (self.path / "tasks.md").write_text(TASKS.replace("T01:", "T02:"))
        result = gate.drift("example")
        self.assertNotEqual(result["current_fingerprint"], result["journal_fingerprint"])
        self.assertEqual(result["pending_rounds"], 0)

    def test_engineering_classification_transition_needs_separate_evidence(self):
        engineering = self.root / "openspec/specs/engineering/spec.md"
        engineering.parent.mkdir(parents=True)
        engineering.write_text("old")
        self.snapshot["openspec/specs/engineering/spec.md"] = "old"
        self.phase_report("plan")
        self.phase_report("review")
        self.start()
        self.finish(self.prepare())
        self.complete()
        previous = self.journal()["task_runs"]
        engineering.write_text("classified")
        self.snapshot["openspec/specs/engineering/spec.md"] = "classified"
        self.update_workflow_and_reapprove()
        data = {"unchanged_started_requirements": True, "reauthorization_evidence": "Compared prompts.",
                "accepted_tasks_verified": True, "accepted_tasks_evidence": "Reviewed acceptance."}
        with self.assertRaises(gate.GateError):
            self.execute("start", **data)
        self.execute("start", **data, engineering_requirements_reconciled=True,
                     engineering_reconciliation_evidence="Compared old and new test classifications.")
        self.assertEqual(previous, self.journal()["task_runs"])
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")

    def test_early_validation_repairs_accepted_task_once_and_preserves_order(self):
        tasks = TASKS.replace("\n## Final validation", """
- [ ] T02: Continue the change
  Scope: `internal/demo/*`
  Acceptance: Existing behavior remains covered.
  Category: host-unit
  Environment: host
  Validation: `go test ./internal/demo`

## Final validation""")
        (self.path / "tasks.md").write_text(tasks)
        self.phase_report("plan")
        self.phase_report("review")
        self.start()
        self.finish(self.prepare())
        self.complete()
        interrupted = self.prepare(task_id="T02")
        _, malformed = self.worker(interrupted, tree_hash={"invalid": "hash"})
        self.execute("worker-failed", worker_failure="INVALID_REPORT", failure_evidence="Malformed task report.")
        self.assertEqual(self.journal()["task_runs"][1]["rounds"][0]["invalid_report"], malformed)
        def failed_process(args, **kwargs):
            kwargs["stdout"].write(b"attributable lint failure\n")
            proc = MagicMock()
            proc.__enter__.return_value = proc
            proc.wait.return_value = 1
            return proc
        with patch.object(gate.subprocess, "Popen", side_effect=failed_process):
            failed = self.execute("validate-early", command="make lint")
        self.assertEqual(failed["result"], "FAIL")
        self.assertTrue(failed["early"])
        with self.assertRaises(gate.GateError):
            self.prepare(recovery=self.correction(kind="FINAL_VALIDATION", failed_check=failed))
        repair = self.correction(kind="EARLY_VALIDATION", failed_check=failed)
        prepared = self.prepare(recovery=repair)
        self.finish(prepared)
        self.complete()
        with self.assertRaises(gate.GateError):
            self.prepare(recovery=repair)
        self.finish(self.prepare(task_id="T02", recovery=self.correction()))
        self.complete("T02")
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")
        (self.path / "reports" / failed["log"]).write_text("tampered")
        with self.assertRaises(gate.GateError):
            gate.check_archive("example")

    def test_early_repair_rejects_forged_and_stale_failure(self):
        tasks = TASKS.replace("\n## Final validation", """
- [ ] T02: Continue the change
  Scope: `internal/demo/*`
  Acceptance: Existing behavior remains covered.
  Category: host-unit
  Environment: host
  Validation: `go test ./internal/demo`

## Final validation""")
        (self.path / "tasks.md").write_text(tasks)
        self.phase_report("plan")
        self.phase_report("review")
        self.start()
        self.finish(self.prepare())
        self.complete()
        bogus = {"result": "FAIL", "early": True, "tree_hash": gate.tree_hash()}
        with self.assertRaises(gate.GateError):
            self.prepare(recovery=self.correction(kind="EARLY_VALIDATION", failed_check=bogus))

    def test_failed_early_repair_cannot_be_retried_or_skipped(self):
        tasks = TASKS.replace("\n## Final validation", """
- [ ] T02: Continue the change
  Scope: `internal/demo/*`
  Acceptance: Existing behavior remains covered.
  Category: host-unit
  Environment: host
  Validation: `go test ./internal/demo`

## Final validation""")
        (self.path / "tasks.md").write_text(tasks)
        self.phase_report("plan")
        self.phase_report("review")
        self.start()
        self.finish(self.prepare())
        self.complete()
        def failed_process(args, **kwargs):
            kwargs["stdout"].write(b"failure\n")
            proc = MagicMock()
            proc.__enter__.return_value = proc
            proc.wait.return_value = 1
            return proc
        with patch.object(gate.subprocess, "Popen", side_effect=failed_process):
            failed = self.execute("validate-early", command="make lint")
        repair = self.prepare(recovery=self.correction(kind="EARLY_VALIDATION", failed_check=failed))
        self.finish(repair, status="IN_PROGRESS")
        self.assertEqual(self.execute("status")["tasks"][0]["next_action"], "STOP")
        with self.assertRaises(gate.GateError):
            self.prepare(recovery=self.correction(kind="EARLY_VALIDATION", failed_check=failed))
        with self.assertRaises(gate.GateError):
            self.prepare(task_id="T02")

    def test_reauthorization_requires_new_review_and_prior_approval_reports(self):
        self.start()
        self.finish(self.prepare(), status="IN_PROGRESS")
        (self.root / "opencode.json").write_text("{}")
        self.snapshot["opencode.json"] = "changed-control"
        with self.assertRaises(gate.GateError):
            self.execute("start", unchanged_started_requirements=True,
                         reauthorization_evidence="Compared the worker prompt.")
        self.update_workflow_and_reapprove()
        for file in (self.path / "reports").glob("review-*.json"):
            file.unlink()
        with self.assertRaises(gate.GateError):
            self.execute("start", unchanged_started_requirements=True,
                         reauthorization_evidence="Compared the worker prompt.")

    def test_reauthorization_blocks_nonworkflow_spec_change(self):
        self.start()
        self.finish(self.prepare(), status="IN_PROGRESS")
        self.snapshot["openspec/specs/storage/spec.md"] = "changed-requirements"
        with self.assertRaises(gate.GateError):
            self.update_workflow_and_reapprove()

    def test_reauthorization_rejects_unlinked_worker_tree(self):
        self.start()
        self.finish(self.prepare(), status="IN_PROGRESS")
        self.update_workflow_and_reapprove()
        journal_file = self.path / "reports/execution.json"
        journal = json.loads(journal_file.read_text())
        journal["last_snapshot"]["internal/demo/demo.go"] = "unlinked"
        journal_file.write_text(json.dumps(journal))
        with self.assertRaises(gate.GateError):
            self.execute("start", unchanged_started_requirements=True,
                         reauthorization_evidence="Compared the worker prompt.")

    def test_reauthorization_rejects_tampered_transition(self):
        self.start()
        self.finish(self.prepare(), status="IN_PROGRESS")
        self.update_workflow_and_reapprove()
        self.execute("start", unchanged_started_requirements=True,
                     reauthorization_evidence="Compared the worker prompt.")
        self.finish(self.prepare())
        self.complete()
        self.validations()
        journal = self.journal()
        journal["approval_transitions"][0]["snapshot_after"]["internal/demo/demo.go"] = "tampered"
        (self.path / "reports/execution.json").write_text(json.dumps(journal))
        self.phase_report("apply", **self.execute("report"))
        with self.assertRaises(gate.GateError):
            gate.check_archive("example")

    def test_structurally_corrupt_journal_fails_closed(self):
        self.start()
        journal = self.journal()
        journal["task_runs"][0]["rounds"] = [{"report": "incomplete"}]
        (self.path / "reports/execution.json").write_text(json.dumps(journal))
        with self.assertRaises(gate.GateError):
            self.start()

    def test_symlink_evidence_and_competing_writers_fail_closed(self):
        file = self.path / "reports/execution.json"
        file.symlink_to(self.path / "proposal.md")
        with self.assertRaises(gate.GateError):
            self.start()
        file.unlink()
        with (self.path / "reports/execution.lock").open("a") as lock:
            gate.fcntl.flock(lock, gate.fcntl.LOCK_EX | gate.fcntl.LOCK_NB)
            with self.assertRaises(gate.GateError):
                self.start()

    def test_external_changes_block_new_work(self):
        self.start()
        self.snapshot["internal/demo/demo.go"] = "user edit"
        with self.assertRaises(gate.GateError):
            self.prepare()

    def test_interrupted_worker_consumes_budget_and_needs_recovery(self):
        self.start()
        sid, _ = self.worker(self.prepare())
        self.sessions[sid]["outcome"] = "interrupted"
        self.execute("worker-failed", worker_failure="INTERRUPTED", failure_evidence="Session interrupted.")
        with self.assertRaises(gate.GateError):
            self.prepare()
        self.finish(self.prepare(recovery=self.correction()))

    def test_invalid_report_can_recover_but_existing_report_cannot_be_discarded(self):
        self.start()
        sid, _ = self.worker(self.prepare())
        with self.assertRaises(gate.GateError):
            self.execute("worker-failed", worker_failure="INVALID_REPORT", failure_evidence="No JSON.")
        self.messages[sid][0] = self.message(sid, {})
        self.execute("worker-failed", worker_failure="INVALID_REPORT", failure_evidence="No task JSON.")
        self.finish(self.prepare(recovery=self.correction()))

    def test_malformed_task_json_is_retained_for_one_recovery(self):
        self.start()
        sid, data = self.worker(self.prepare(), tree_hash={"wrong": "type"})
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)
        self.execute("worker-failed", worker_failure="INVALID_REPORT", failure_evidence="Malformed source hash.")
        record = self.journal()["task_runs"][0]["rounds"][0]
        self.assertEqual(record["invalid_report"], data)
        self.finish(self.prepare(recovery=self.correction()))

    def test_stale_pending_worker_reconciles_omitted_check_without_losing_tree(self):
        control = self.root / "scripts/openspec-gate.py"
        control.parent.mkdir(parents=True)
        control.write_text("old")
        self.snapshot["scripts/openspec-gate.py"] = "old"
        self.phase_report("plan")
        self.phase_report("review")
        self.start()
        sid, data = self.worker(self.prepare(), validations=[{"command": "docker run go test", "result": "PASS"}])
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)
        control.write_text("new")
        self.snapshot["scripts/openspec-gate.py"] = "new"
        with self.assertRaises(gate.GateError):
            self.execute("reconcile-stale", session_id="ses_unknown", failure_evidence="Missing exact check.")
        self.snapshot["outside/user.go"] = "unaccounted"
        with self.assertRaises(gate.GateError):
            self.execute("reconcile-stale", session_id=sid, failure_evidence="Missing exact check.")
        del self.snapshot["outside/user.go"]
        self.running_jobs[sid] = [{"id": "still-running"}]
        with self.assertRaises(gate.GateError):
            self.execute("reconcile-stale", session_id=sid, failure_evidence="Missing exact check.")
        self.running_jobs[sid] = []
        self.execute("reconcile-stale", session_id=sid, failure_evidence="Missing exact check.")
        journal = gate.read_execution(self.path, require_current=False)
        record = journal["task_runs"][0]["rounds"][0]
        self.assertEqual(record["invalid_report"], data)
        self.assertEqual(record["tree_after"], data["tree_hash"])
        self.assertEqual(journal["last_snapshot"]["scripts/openspec-gate.py"], "old")
        self.assertEqual(len(journal["task_runs"][0]["rounds"]), 1)

    def test_linux_task_requires_classification_and_real_worker_invocation(self):
        tasks = TASKS.replace("Category: host-unit", "Category: linux-storage").replace(
            "Environment: host", "Environment: linux")
        (self.path / "tasks.md").write_text(tasks)
        self.phase_report("plan")
        self.phase_report("review")
        self.start()
        invocation = ('docker run --rm --platform linux/arm64 -v "$PWD:/workspace:ro" '
                      '-w /workspace golang:1.27.4 go test ./internal/demo')
        validation = {"command": "go test ./internal/demo", "result": "PASS",
                      "environment": "linux", "invocation": invocation}
        sid, data = self.worker(self.prepare(), validations=[validation])
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)
        tool = {"type": "assistant", "agent": gate.TASK_AGENT[0], "model": self.sessions[sid]["model"],
                "content": [{"type": "tool", "name": "shell", "state": {
                    "status": "completed", "input": {"command": invocation}, "metadata": {"exit": 0}}}]}
        self.messages[sid].insert(1, tool)
        self.execute("finish", report=data)
        self.complete()

    def test_linux_worker_rejects_absolute_bind_and_requires_exact_shell_evidence(self):
        command = "go test ./internal/demo"
        portable = ('docker run --rm --platform linux/arm64 -v "$PWD:/workspace:ro" '
                    '-w /workspace golang:1.27.4 ' + command)
        absolute = portable.replace('"$PWD:/workspace:ro"', f'"{self.root}:/workspace:ro"')
        def messages(invocation):
            return [{"content": [{"type": "tool", "name": "shell", "state": {
                "status": "completed", "input": {"command": invocation}, "metadata": {"exit": 0}}}]}]

        with patch.object(gate.sys, "platform", "darwin"):
            with self.assertRaises(gate.GateError):
                gate.verify_linux_worker_check(messages(absolute), {"command": command, "invocation": absolute})
            with self.assertRaises(gate.GateError):
                gate.verify_linux_worker_check(messages(absolute), {"command": command, "invocation": portable})
            gate.verify_linux_worker_check(messages(portable), {"command": command, "invocation": portable})

    def test_linux_classification_and_final_checks_are_enforced(self):
        with self.assertRaises(gate.GateError):
            gate.task_contracts(TASKS.replace("  Environment: host\n", ""))
        with self.assertRaises(gate.GateError):
            gate.task_contracts(TASKS.replace("Environment: host", "Environment: linux"))
        tasks = TASKS + "\n## Linux validation\n- `go test ./internal/demo`\n"
        contracts, checks = gate.task_contracts(tasks)
        self.assertIn("go test ./internal/demo", gate.linux_checks(tasks, contracts))
        self.assertIn("go test ./internal/demo", contracts["T01"]["checks"])
        with self.assertRaises(gate.GateError):
            gate.task_contracts(tasks.replace("- `go test ./internal/demo`\n",
                                              "- `go test ./other`\n"))

    def test_linux_runner_uses_native_or_isolated_local_docker(self):
        with patch.object(gate.sys, "platform", "linux"):
            args, name = gate.linux_test_invocation(["go", "test", "./..."])
            self.assertEqual(args, ["go", "test", "./..."])
            self.assertIsNone(name)
        with patch.object(gate.sys, "platform", "darwin"), patch.dict(os.environ, {"DOCKER_HOST": "tcp://remote"}):
            with self.assertRaises(gate.GateError):
                gate.linux_test_invocation(["go", "test", "./..."])
        with patch.object(gate.sys, "platform", "darwin"), patch.dict(os.environ, {"DOCKER_HOST": "unix:///local"}):
            args, name = gate.linux_test_invocation(["go", "test", "./..."])
            self.assertIn("linux/arm64", args)
            self.assertIn(f"{self.root}:/workspace:ro", args)
            self.assertTrue(name.startswith("ncsync-check-"))
            self.assertEqual(args[-3:], ["go", "test", "./..."])

    def test_atomic_evidence_rejects_private_paths_in_nested_values_and_keys(self):
        file = self.path / "reports/private.json"
        for value in ({"nested": [str(self.root / "secret")]},
                      {str(self.root / "secret"): "value"},
                      {"nested": ["Q:" + "\\" + "Users" + "\\" + "fixture" + "\\file"]}):
            with self.subTest(value_type=type(value).__name__):
                with self.assertRaises(gate.GateError):
                    gate.atomic_json(file, value)
                self.assertFalse(file.exists())

    def test_validation_retains_sanitized_output_and_portable_invocation(self):
        self.start()
        self.finish(self.prepare())
        self.complete()
        args = ["docker", "run", "--rm", "-v", f"{self.root}:/workspace:ro",
                "-w", "/workspace", "golang:1.27.4", "go", "test", "./internal/demo"]

        def process(actual, **kwargs):
            self.assertEqual(actual, args)
            kwargs["stdout"].write((str(self.root / "file") + "\n").encode() + b"\xff\n")
            proc = MagicMock()
            proc.__enter__.return_value = proc
            proc.wait.return_value = 0
            return proc

        with patch.object(gate, "linux_test_invocation", return_value=(args, "fixture")), \
                patch.object(gate.subprocess, "Popen", side_effect=process):
            result = gate.run_validation(self.path, self.journal(), "go test ./internal/demo",
                                         {"go test ./internal/demo"}, "linux")
        log = (self.path / "reports" / result["log"]).read_bytes()
        self.assertEqual(result["result"], "PASS")
        self.assertIn('"$PWD:/workspace:ro"', result["invocation"])
        self.assertNotIn(str(self.root).encode(), log)
        self.assertIn(b"./file", log)
        self.assertIn("\ufffd".encode(), log)
        self.assertEqual(result["log_hash"], gate.hashlib.sha256(log).hexdigest())

    def test_validation_sanitization_failure_never_reports_success(self):
        self.start()
        self.finish(self.prepare())
        self.complete()
        def process(args, **kwargs):
            kwargs["stdout"].write(b"unsafe output")
            proc = MagicMock()
            proc.__enter__.return_value = proc
            proc.wait.return_value = 0
            return proc

        with patch.object(gate.subprocess, "Popen", side_effect=process), \
                patch.object(gate, "normalize_paths", side_effect=ValueError("unsafe")):
            result = gate.run_validation(self.path, self.journal(), "go test ./internal/demo",
                                         {"go test ./internal/demo"})
        self.assertEqual(result["result"], "NOT_RUN")
        self.assertNotIn(b"unsafe output", (self.path / "reports" / result["log"]).read_bytes())

    def test_final_linux_evidence_is_required_and_cached_separately(self):
        tasks = TASKS.replace("Category: host-unit", "Category: linux-storage").replace(
            "Environment: host", "Environment: linux")
        (self.path / "tasks.md").write_text(tasks)
        self.phase_report("plan")
        self.phase_report("review")
        with patch.object(gate.sys, "platform", "linux"):
            self.start()
            command = "go test ./internal/demo"
            validation = {"command": command, "result": "PASS", "environment": "linux", "invocation": command}
            sid, data = self.worker(self.prepare(), validations=[validation])
            self.messages[sid].insert(1, {
                "type": "assistant", "agent": gate.TASK_AGENT[0], "model": self.sessions[sid]["model"],
                "content": [{"type": "tool", "name": "shell", "state": {
                    "status": "completed", "input": {"command": command}, "metadata": {"exit": 0}}}]})
            self.execute("finish", report=data)
            self.complete()
            results = self.validations()
            self.assertEqual(results[0]["environment"], "linux")
            self.phase_report("apply", **self.execute("report"))
            gate.check_archive("example")
            journal = self.journal()
            journal["validations"][0]["environment"] = "host"
            (self.path / "reports/execution.json").write_text(json.dumps(journal))
            with self.assertRaises(gate.GateError):
                self.execute("report")

    def test_validation_cache_reuses_identical_check_on_same_tree(self):
        self.start()
        self.finish(self.prepare())
        self.complete()
        self.validations()
        with patch.object(gate.subprocess, "Popen") as process:
            result = self.execute("validate", command="go vet ./...")
            process.assert_not_called()
        self.assertEqual(result["result"], "PASS")

    def test_validation_requires_approved_command(self):
        self.start()
        self.finish(self.prepare())
        self.complete()
        with self.assertRaises(gate.GateError):
            self.execute("validate", command="true")
        with self.assertRaises(gate.GateError):
            gate.allowed_check("sh -c true")

    def test_documentation_check_contract_is_exact_and_classified(self):
        tasks = DOCUMENTATION_BUILD_TASKS
        contracts, _ = gate.task_contracts(tasks)
        self.assertEqual(contracts["T01"]["checks"], [gate.DOCS_CHECK])
        self.assertEqual(gate.allowed_check(gate.DOCS_CHECK), [gate.DOCS_CHECK])
        for spelling in (f"'{gate.DOCS_CHECK}'", f"{gate.DOCS_CHECK} ", f"{gate.DOCS_CHECK} --skip-build"):
            with self.subTest(spelling=spelling), self.assertRaises(gate.GateError):
                gate.allowed_check(spelling)
        for invalid in (
            tasks.replace("Environment: host-toolchain", "Environment: host"),
            tasks.replace("Category: documentation-build", "Category: host-unit").replace(
                "Environment: host-toolchain", "Environment: host"),
            tasks.replace(gate.DOCS_CHECK, "go test ./internal/demo"),
            tasks.replace(gate.DOCS_CHECK, gate.DOCS_CHECK + " --skip-build"),
            tasks.replace(f"`{gate.DOCS_CHECK}`", f"`{gate.DOCS_CHECK}` `go test ./internal/demo`"),
        ):
            with self.subTest(invalid=invalid), self.assertRaises(gate.GateError):
                gate.task_contracts(invalid)

    def test_documentation_worker_and_final_tree_need_real_evidence(self):
        tasks = DOCUMENTATION_BUILD_TASKS
        self.snapshot = {"docs/usage/getting-started.md": "accepted public guide"}
        (self.path / "tasks.md").write_text(tasks)
        self.phase_report("plan")
        self.phase_report("review")
        self.start()
        validation = {"command": gate.DOCS_CHECK, "result": "PASS",
                      "environment": "host-toolchain", "invocation": gate.DOCS_CHECK}
        sid, data = self.worker(self.prepare(), validations=[validation],
                                change_path="docs/usage/getting-started.md")
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)
        tool = {"type": "assistant", "agent": gate.TASK_AGENT[0], "model": self.sessions[sid]["model"],
                "content": [{"type": "tool", "name": "shell", "state": {
                    "status": "completed", "input": {"command": gate.DOCS_CHECK}, "metadata": {"exit": 1}}}]}
        self.messages[sid].insert(1, tool)
        with self.assertRaises(gate.GateError):
            self.execute("finish", report=data)
        tool["content"][0]["state"]["metadata"]["exit"] = 0
        self.execute("finish", report=data)
        self.complete()
        with patch.object(gate.subprocess, "Popen") as process:
            process.return_value.__enter__.return_value.wait.return_value = 0
            results = [self.execute("validate", command=command)
                       for command in (gate.DOCS_CHECK, "go vet ./...", "make lint", "make workflow-test")]
        self.assertEqual(results[0]["environment"], "host-toolchain")
        self.assertEqual(results[0]["invocation"], gate.DOCS_CHECK)
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")
        journal = self.journal()
        journal["validations"][0]["environment"] = "host"
        (self.path / "reports/execution.json").write_text(json.dumps(journal))
        with self.assertRaises(gate.GateError):
            self.execute("report")

    def test_documentation_evidence_rejects_wrong_environment_or_invocation(self):
        validation = {"command": gate.DOCS_CHECK, "result": "PASS",
                      "environment": "host-toolchain", "invocation": gate.DOCS_CHECK}
        message = {"content": [{"type": "tool", "name": "shell", "state": {
            "status": "completed", "input": {"command": gate.DOCS_CHECK}, "metadata": {"exit": 0}}}]}
        for field, value in (("environment", "host"), ("invocation", gate.DOCS_CHECK + " --skip-build")):
            invalid = {**validation, field: value}
            with self.subTest(field=field), self.assertRaises(gate.GateError):
                gate.verify_documentation_worker_check([message], invalid)
        gate.verify_documentation_worker_check([message], validation)

    def test_documentation_reconciliation_can_keep_accepted_guides_unchanged(self):
        (self.path / "tasks.md").write_text(DOCUMENTATION_BUILD_TASKS)
        self.phase_report("plan")
        self.phase_report("review")
        self.start()
        validation = {"command": gate.DOCS_CHECK, "result": "PASS",
                      "environment": "host-toolchain", "invocation": gate.DOCS_CHECK}
        sid, data = self.worker(
            self.prepare(), change=False, validations=[validation],
            summary="Compared requirements with the accepted public docs; no guide edit needed.")
        self.messages[sid].insert(1, {
            "content": [{"type": "tool", "name": "shell", "state": {
                "status": "completed", "input": {"command": gate.DOCS_CHECK},
                "metadata": {"exit": 0}}}]})
        self.execute("finish", report=data)
        self.complete()
        self.assertEqual(data["files_changed"], [])

    def test_validation_timeout_kills_process_group(self):
        self.start()
        self.finish(self.prepare())
        self.complete()
        process = MagicMock()
        process.__enter__.return_value = process
        process.pid = 12345
        process.wait.side_effect = [subprocess.TimeoutExpired("go", 900),
                                    subprocess.TimeoutExpired("go", 5), 0]
        with patch.object(gate.subprocess, "Popen", return_value=process), \
                patch.object(gate.os, "killpg") as kill:
            result = self.execute("validate", command="go vet ./...")
        self.assertEqual(result["result"], "FAIL")
        self.assertEqual([call.args for call in kill.call_args_list],
                         [(12345, gate.signal.SIGTERM), (12345, gate.signal.SIGKILL)])

    def test_missing_validator_is_not_a_pass(self):
        self.start()
        self.finish(self.prepare())
        self.complete()
        with patch.object(gate.subprocess, "Popen", side_effect=FileNotFoundError):
            result = self.execute("validate", command="make lint")
        self.assertEqual(result["result"], "NOT_RUN")
        with self.assertRaises(gate.GateError):
            self.execute("report")

    def test_snapshot_hashes_bytes_modes_symlinks_and_untracked_paths(self):
        code = self.root / "internal/demo/demo.go"
        code.parent.mkdir(parents=True)
        code.write_bytes(b"first")
        link = self.root / "link"
        link.symlink_to("internal/demo/demo.go")
        names = b"internal/demo/demo.go\0link\0openspec/changes/example/tasks.md\0"
        with patch.object(gate.subprocess, "run", return_value=MagicMock(stdout=names)):
            first = REAL_SNAPSHOT()
            code.write_bytes(b"second")
            second = REAL_SNAPSHOT()
            self.assertNotEqual(first["internal/demo/demo.go"], second["internal/demo/demo.go"])
            code.chmod(code.stat().st_mode ^ 0o100)
            self.assertNotEqual(second["internal/demo/demo.go"], REAL_SNAPSHOT()["internal/demo/demo.go"])
        self.assertEqual(set(first), {"internal/demo/demo.go", "link"})

    def test_final_failure_can_reopen_same_task_without_resetting_budget(self):
        self.start()
        self.finish(self.prepare(max_rounds=1))
        self.complete()
        validations = self.validations(fail="go vet ./...")
        failed = next(v for v in validations if v["result"] == "FAIL")
        with self.assertRaises(gate.GateError):
            self.execute("report")
        repair = self.correction(kind="FINAL_VALIDATION", failed_check=failed)
        prepared = self.prepare(recovery=repair)
        self.assertEqual(prepared["round"], 2)
        self.finish(prepared)
        self.complete()
        self.validations()
        self.phase_report("apply", **self.execute("report"))
        gate.check_archive("example")

    def test_success_cannot_reopen_without_real_final_failure(self):
        self.start()
        self.finish(self.prepare())
        self.complete()
        with self.assertRaises(gate.GateError):
            self.prepare(recovery=self.correction(kind="FINAL_VALIDATION",
                                                 failed_check={"result": "FAIL"}))

    def test_archive_rejects_tree_drift_and_changed_logs(self):
        self.completed()
        self.snapshot["internal/demo/demo.go"] = "changed after tests"
        with self.assertRaises(gate.GateError):
            gate.check_archive("example")
        self.snapshot["internal/demo/demo.go"] = "1"
        (self.path / "reports/checks/0001.log").write_text("altered output")
        with self.assertRaises(gate.GateError):
            gate.check_archive("example")

    def test_archive_rejects_forged_ledger_or_overlapping_sessions(self):
        self.completed()
        journal = self.journal()
        changed = copy.deepcopy(journal["task_runs"])
        changed[0]["rounds"][0]["handoff_summary"] = "not in journal"
        data = json.loads((self.path / "reports/apply.json").read_text())
        self.phase_report("apply", **{k: v for k, v in data.items()
                                     if k not in {"task_runs", "phase"}}, task_runs=changed)
        with self.assertRaises(gate.GateError):
            gate.check_archive("example")

    def test_archive_rejects_overlapping_actual_round_times(self):
        self.start()
        self.finish(self.prepare(), status="IN_PROGRESS")
        self.finish(self.prepare())
        self.complete()
        self.validations()
        fields = self.execute("report")
        rounds = fields["task_runs"][0]["rounds"]
        first, second = rounds
        # Match the edited session time so only the cross-session overlap fails.
        first["finished_at"] = second["prepared_at"] + 2
        self.sessions[first["session_id"]]["time"]["idle"] = first["finished_at"]
        self.phase_report("apply", **fields)
        with self.assertRaises(gate.GateError):
            gate.check_archive("example")

    def test_session_identity_cannot_be_spoofed(self):
        with patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_other"}):
            with self.assertRaises(gate.GateError):
                self.start()

    def test_usage_counts_all_known_sessions_once_and_marks_snapshot(self):
        self.start()
        self.finish(self.prepare())
        for session in self.sessions.values():
            session["cost"] = 0.01
            session["tokens"] = {"input": 10, "output": 2, "reasoning": 1,
                                "cache": {"read": 0, "write": 0}}
        result = self.execute("usage")
        self.assertEqual(len(result["sessions"]), 4)
        self.assertAlmostEqual(result["total_cost"], 0.04)
        self.assertIn("snapshot", result["note"])

    def test_timed_out_verification_fails_closed(self):
        with patch.object(gate.subprocess, "run", side_effect=subprocess.TimeoutExpired("opencode", 30)):
            other = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(other)
            with self.assertRaises(other.GateError):
                other.command_json(["opencode", "api"])


class RestartTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.root_patch = patch.object(gate, "ROOT", self.root)
        self.root_patch.start()
        self.addCleanup(self.root_patch.stop)
        subprocess.run(["git", "init", "-q"], cwd=self.root, check=True)
        (self.root / "source.txt").write_text("original\n")
        subprocess.run(["git", "add", "source.txt"], cwd=self.root, check=True)
        (self.root / "unrelated.txt").write_text("keep\n")
        self.path = self.root / "openspec/changes/example"
        (self.path / "reports").mkdir(parents=True)
        (self.path / "specs/demo").mkdir(parents=True)
        for name, text in {".openspec.yaml": "schema: spec-driven\n", "proposal.md": "proposal\n",
                           "design.md": "design\n", "tasks.md": TASKS_WITH_DOCUMENTATION,
                           "specs/demo/spec.md": "delta\n"}.items():
            (self.path / name).write_text(text)
        self.initial = gate.source_snapshot()
        (self.root / "source.txt").write_text("changed\n")
        (self.root / "added.txt").write_text("added\n")
        self.last = gate.source_snapshot()
        self.journal = {
            "version": 1, "change": "example", "plan_fingerprint": "old",
            "supervisor_sessions": ["ses_apply"], "validations": [],
            "initial_snapshot": self.initial, "last_snapshot": self.last,
            "task_runs": [{"task_id": "T01", "complete": False,
                           "required_validations": ["go test ./old"], "max_rounds": 2,
                           "estimate_rationale": "test", "rounds": [{
                               "round": 1, "launch_index": 1, "prepared_at": 1,
                               "supervisor_session_id": "ses_apply", "session_id": "ses_worker",
                               "tree_before": gate.tree_hash(self.initial),
                               "files_changed": ["added.txt", "source.txt"], "finished_at": 2}]}],
        }
        (self.path / "reports/execution.json").write_text(json.dumps(self.journal))
        (self.path / "reports/plan.json").write_text('{"decision":"old"}')
        (self.path / "reports/review.json").write_text('{"decision":"old"}')
        self.patch(gate, "command_json", return_value={"data": {}})
        self.patch(gate, "session_info", return_value={
            "parentID": "ses_apply", "outcome": "interrupted", "time": {"idle": 2}})
        self.patch(gate, "no_background_work")
        self.patch(gate, "supervisor_info", return_value={})
        env = patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_primary"})
        env.start()
        self.addCleanup(env.stop)

    def patch(self, target, name, **kwargs):
        patcher = patch.object(target, name, **kwargs)
        result = patcher.start()
        self.addCleanup(patcher.stop)
        return result

    def preview(self):
        return gate.execution("example", "restart-preview", {})

    def restart(self, preview, **changes):
        data = {"confirmation": "restart example", "token": preview["token"],
                "reason": "User requested restart", "external_effects_resolved": True}
        data.update(changes)
        return gate.execution("example", "restart", data)

    def test_restart_restores_index_baseline_and_retires_evidence(self):
        tasks = self.path / "tasks.md"
        tasks.write_text(tasks.read_text().replace("- [ ] T01:", "- [x] T01:"))
        preview = self.preview()
        self.assertEqual([(item["path"], item["action"]) for item in preview["files"]],
                         [("added.txt", "remove"), ("source.txt", "restore")])
        result = self.restart(preview)
        self.assertEqual((self.root / "source.txt").read_text(), "original\n")
        self.assertFalse((self.root / "added.txt").exists())
        self.assertEqual((self.root / "unrelated.txt").read_text(), "keep\n")
        self.assertIn("- [ ] T01:", tasks.read_text())
        retired = self.root / result["retired_evidence"]
        self.assertEqual(json.loads((retired / "execution.json").read_text()), self.journal)
        self.assertTrue((retired / "plan.json").exists())
        self.assertFalse((self.path / "reports/review.json").exists())
        self.assertFalse((self.path / "reports/restart-in-progress.json").exists())

    def test_restart_requires_confirmation_and_current_preview(self):
        preview = self.preview()
        for changes in ({"confirmation": "yes"}, {"external_effects_resolved": False},
                        {"token": "outdated"}, {"reason": ""}):
            with self.subTest(changes=changes), self.assertRaises(gate.GateError):
                self.restart(preview, **changes)
        self.assertEqual((self.root / "source.txt").read_text(), "changed\n")
        self.assertTrue((self.path / "reports/execution.json").exists())

    def test_restart_blocks_unaccounted_changes_and_active_worker(self):
        (self.root / "unrelated.txt").write_text("user edit\n")
        with self.assertRaisesRegex(gate.GateError, "unaccounted"):
            self.preview()
        (self.root / "unrelated.txt").write_text("keep\n")
        with patch.object(gate, "command_json", return_value={"data": {"ses_worker": {"type": "running"}}}):
            with self.assertRaisesRegex(gate.GateError, "termination"):
                self.preview()

    def test_restart_refuses_unrecoverable_initial_content(self):
        subprocess.run(["git", "add", "source.txt"], cwd=self.root, check=True)
        with self.assertRaisesRegex(gate.GateError, "original file"):
            self.preview()
        self.assertEqual((self.root / "source.txt").read_text(), "changed\n")

    def test_legacy_added_only_baseline_is_verified(self):
        (self.root / "source.txt").write_text("original\n")
        self.journal.pop("initial_snapshot")
        self.journal["last_snapshot"] = gate.source_snapshot()
        self.journal["task_runs"][0]["rounds"][0]["files_changed"] = ["added.txt"]
        (self.path / "reports/execution.json").write_text(json.dumps(self.journal))
        preview = self.preview()
        self.assertEqual([item["path"] for item in preview["files"]], ["added.txt"])
        self.restart(preview)
        self.assertFalse((self.root / "added.txt").exists())

    def test_interrupted_restart_blocks_all_phases(self):
        (self.path / "reports/restart-in-progress.json").write_text("{}")
        with self.assertRaisesRegex(gate.GateError, "interrupted restart"):
            self.preview()
        with self.assertRaisesRegex(gate.GateError, "interrupted restart"):
            gate.record_phase_locked(self.path, "plan", {"decision": "BLOCKED", "reason": "test"})

    def test_partial_rollback_leaves_marker_and_retains_approvals(self):
        preview = self.preview()
        original = Path.unlink
        def fail_on_source(file, *args, **kwargs):
            if file.name == "added.txt":
                raise OSError("simulated failure")
            return original(file, *args, **kwargs)
        with patch.object(Path, "unlink", fail_on_source), self.assertRaises(OSError):
            self.restart(preview)
        self.assertTrue((self.path / "reports/restart-in-progress.json").exists())
        self.assertTrue((self.path / "reports/execution.json").exists())
        with self.assertRaisesRegex(gate.GateError, "interrupted restart"):
            self.preview()

    def test_staged_added_file_and_background_work_block_restart(self):
        subprocess.run(["git", "add", "added.txt"], cwd=self.root, check=True)
        with self.assertRaisesRegex(gate.GateError, "staged"):
            self.preview()
        subprocess.run(["git", "rm", "--cached", "-q", "added.txt"], cwd=self.root, check=True)
        with patch.object(gate, "no_background_work", side_effect=gate.GateError("background")):
            with self.assertRaisesRegex(gate.GateError, "background"):
                self.preview()


class AgentContractTests(unittest.TestCase):
    def test_default_context_does_not_bootstrap_openspec(self):
        root = Path(__file__).resolve().parent.parent
        text = (root / "AGENTS.md").read_text()
        self.assertIn("`🪶` as its first", text)
        self.assertIn("OpenSpec is inactive by default", text)
        self.assertIn("only when the user selects the `openspec` primary agent", text)
        self.assertIn("without adopting the workflow", text)
        self.assertNotIn("openspec/specs/", text)
        self.assertNotIn("openspec/config.yaml", text)
        self.assertLess(len(text), 1200)
        config = json.loads((root / "opencode.json").read_text())
        self.assertNotIn("instructions", config)
        self.assertNotIn("default_agent", config)
        self.assertNotIn("build", config.get("agents", {}))
        self.assertFalse((root / ".opencode/agents/build.md").exists())

    def test_openspec_primary_agent_is_opt_in_and_bootstraps_context(self):
        root = Path(__file__).resolve().parent.parent
        text, _ = self.agent("openspec")
        frontmatter, body = text.split("---", 2)[1:]
        self.assertRegex(frontmatter, r"(?m)^mode: primary$")
        self.assertRegex(frontmatter, r'(?m)^color: "#A855F7"$')
        for field in ("model", "hidden", "disabled"):
            self.assertNotRegex(frontmatter, rf"(?m)^{field}:")
        self.assertIn("load `ops-context` with the skill tool", body)
        self.assertIn("does not authorize a phase", body)
        self.assertIn("fresh Build session", body)
        context = (root / ".opencode/skills/ops-context/SKILL.md").read_text()
        self.assertIn("selected `openspec` primary agent", context)

    def test_context_skill_owns_bootstrap_and_canary(self):
        root = Path(__file__).resolve().parent.parent
        text = (root / ".opencode/skills/ops-context/SKILL.md").read_text()
        frontmatter, body = text.split("---", 2)[1:]
        self.assertNotIn("opencode/autoinvoke: false", frontmatter)
        self.assertNotIn("disable-model-invocation: true", frontmatter)
        self.assertIn("`🔮` as the very first character", body)
        for path in ("openspec/specs/engineering/spec.md",
                     "openspec/specs/workflow/spec.md", "openspec/config.yaml"):
            self.assertIn(path, body)
            self.assertTrue((root / path).is_file())
        self.assertIn("machine-readable reports", body)
        self.assertIn("does not start a phase", body)
        self.assertIn("start a new session", body)
        self.assertIn("single owner of the shared bootstrap", body)
        self.assertIn("once per session", body)
        self.assertIn("only after both reads succeed", body)
        self.assertIn("instead of reading it separately", body)
        self.assertIn("changed inputs", body)
        self.assertIn("missing inputs after", body)
        self.assertIn("not a shared on-disk flag", body)
        self.assertIn("never let deduplication skip required CLI state", body)

    def test_startup_includes_greetings_before_any_response(self):
        root = Path(__file__).resolve().parent.parent
        text, _ = self.agent("openspec")
        body = text.split("---", 2)[2]
        self.assertIn("Your first action in a fresh session must be to load `ops-context`", body)
        self.assertIn("Complete its bootstrap before any user-facing response", body)
        self.assertIn('greetings, acknowledgements, "Test"', body)
        self.assertIn("not something deferred until project work", body)
        self.assertIn("completed bootstrap are already model-visible", body)
        self.assertIn("do not\nclaim activation or invent the activated canary", body)
        # Keep the canary owned by the skill: merely selecting the agent must
        # not fake successful context loading by prescribing its emoji here.
        self.assertNotIn("🔮", body)
        self.assertNotIn("Before project work", body)
        default = (root / "AGENTS.md").read_text()
        self.assertIn("`ops-context` before any reply, even a greeting", default)

    def test_workflow_skills_are_explicit_only(self):
        root = Path(__file__).resolve().parent.parent
        paths = list((root / ".opencode/skills").glob("ops-*/SKILL.md"))
        paths += list((root / ".agents/skills").glob("openspec*/SKILL.md"))
        self.assertGreaterEqual(len(paths), 12)
        for path in paths:
            with self.subTest(skill=path.parent.name):
                frontmatter, body = path.read_text().split("---", 2)[1:]
                if path.parent.name == "ops-context":
                    self.assertNotIn("opencode/autoinvoke: false", frontmatter)
                    continue
                self.assertIn("metadata:\n  opencode/autoinvoke: false", frontmatter)
                if (path.parent.name.startswith("ops-")
                        and path.parent.name != "ops-context"):
                    self.assertTrue(body.lstrip().startswith(
                        "Use only in the selected `openspec` primary agent."))
                    self.assertIn("only if its instructions are missing", body)
                    self.assertIn("Reuse its shared bootstrap", body)
                    self.assertNotIn("Read AGENTS.md", body)
                    self.assertNotIn("engineering and workflow specs", body)
                    self.assertNotIn("authorizes that bootstrap", body)

    def test_only_openspec_primary_can_use_workflow_tools(self):
        root = Path(__file__).resolve().parent.parent
        global_rules = json.loads((root / "opencode.json").read_text())["permissions"]
        _, primary_rules = self.agent("openspec")
        _, worker_rules = self.agent("ops-task")
        primary_rules = global_rules + primary_rules
        worker_rules = global_rules + worker_rules
        skills = [path.parent.name for path in
                  (root / ".opencode/skills").glob("ops-*/SKILL.md")]
        for skill in skills:
            with self.subTest(skill=skill):
                self.assertEqual(self.effect(global_rules, "skill", skill), "deny")
                self.assertEqual(self.effect(primary_rules, "skill", skill), "allow")
                self.assertEqual(self.effect(worker_rules, "skill", skill),
                                 "allow" if skill == "ops-context" else "deny")
        self.assertEqual(self.effect(global_rules, "subagent", "ops-task"), "deny")
        self.assertEqual(self.effect(primary_rules, "subagent", "ops-task"), "allow")
        for agent in ("general", "explore", "openspec", "other-agent"):
            self.assertEqual(self.effect(primary_rules, "subagent", agent), "deny")
        self.assertEqual(self.effect(worker_rules, "subagent", "ops-task"), "deny")
        for skill in ("openspec-apply-change", "openspec-sync-specs",
                      "openspec-archive-change"):
            self.assertEqual(self.effect(primary_rules, "skill", skill), "deny")
        # Out-of-spec coding permissions are not changed by the workflow boundary.
        self.assertEqual(self.effect(global_rules, "edit", "internal/demo.go"), "allow")
        self.assertEqual(self.effect(global_rules, "subagent", "general"), "allow")

    def test_worker_assignment_has_origin_and_no_duplicate_bootstrap(self):
        root = Path(__file__).resolve().parent.parent
        worker, _ = self.agent("ops-task")
        apply = (root / ".opencode/skills/ops-apply/SKILL.md").read_text()
        self.assertIn("only from the `openspec` primary agent", worker)
        self.assertIn("BLOCKED/MISSING_CONTEXT", worker)
        self.assertIn("only if its instructions", worker)
        self.assertIn("Reuse its bootstrap and unchanged inputs", worker)
        self.assertIn("Identify yourself as", apply)
        self.assertIn("do not copy the shared bootstrap", apply)

    def test_worker_can_load_only_context_skill_and_keeps_json_contract(self):
        text, rules = self.agent("ops-task")
        self.assertEqual(self.effect(rules, "skill", "ops-context"), "allow")
        for skill in ("ops-plan", "ops-apply", "openspec", "other-skill"):
            self.assertEqual(self.effect(rules, "skill", skill), "deny")
        self.assertIn("load `ops-context` with the skill tool", text)
        self.assertIn("keep the final JSON report unprefixed", text)
        self.assertIn("Report exactly one JSON object, no prose or code fence", text)

    def agent(self, name):
        text = (Path(__file__).resolve().parent.parent / ".opencode/agents" / f"{name}.md").read_text()
        frontmatter = text.split("---", 2)[1]
        rules = []
        for line in frontmatter.splitlines():
            line = line.strip()
            if line.startswith("- action:"):
                rules.append({"action": line.split(":", 1)[1].strip().strip('"')})
            elif rules and line.startswith(("resource:", "effect:")):
                key, value = line.split(":", 1)
                rules[-1][key] = value.strip().strip('"')
        return text, rules

    def effect(self, rules, action, resource):
        effect = "allow"
        for rule in rules:
            matches = (fnmatch.fnmatchcase(resource, rule["resource"])
                       or (rule["resource"].endswith(" *") and resource == rule["resource"][:-2]))
            if fnmatch.fnmatchcase(action, rule["action"]) and matches:
                effect = rule["effect"]
        return effect

    def test_models_and_step_limits_match_gate(self):
        text, _ = self.agent("ops-task")
        self.assertRegex(text, rf"(?m)^model: {re.escape(gate.TASK_AGENT[1])}$")
        self.assertRegex(text, rf"(?m)^steps: {gate.WORKER_STEPS}$")
        self.assertRegex(text, r"(?m)^mode: subagent$")
        self.assertEqual(gate.TASK_AGENT[1], "openai/gpt-6-luna-flex")

    def test_skills_delegate_only_apply_and_record_evidence(self):
        root = Path(__file__).resolve().parent.parent / ".opencode/skills"
        skills = {name: (root / f"ops-{name}/SKILL.md").read_text()
                  for name in ("plan", "review", "apply", "archive")}
        self.assertIn("ops-task", skills["apply"])
        self.assertIn("Never\nimplement application tasks", skills["apply"])
        for name in ("plan", "review", "apply"):
            self.assertIn(f"--phase {name}", skills[name])
        self.assertIn("check-archive", skills["archive"])

    def test_worker_and_supervisor_require_evidence_and_continuation(self):
        worker, _ = self.agent("ops-task")
        skill = (Path(__file__).resolve().parent.parent
                 / ".opencode/skills/ops-apply/SKILL.md").read_text()
        self.assertIn("inspect the actual assertions", worker)
        self.assertIn("report IN_PROGRESS", worker)
        self.assertIn("reject-task", skill)
        self.assertIn("normal continuation", skill)
        self.assertIn("unchanged_started_requirements:true", skill)
        self.assertIn("do not ask the user for routine in-scope continuations", skill)

    def test_worker_permissions_protect_controls_and_route_questions(self):
        _, rules = self.agent("ops-task")
        for path in ("AGENTS.md", "nested/AGENTS.md", "opencode.jsonc", "nested/opencode.json",
                     ".agents/skills/custom/SKILL.md", ".opencode/skills/ops-apply/SKILL.md",
                     ".opencode/agents/ops-task.md",
                     "openspec/changes/example/tasks.md", "scripts/openspec-gate.py",
                     "scripts/test_openspec_gate.py", "Makefile", ".github/AGENTS.md",
                     ".github/.opencode/agents/ops-task.md"):
            self.assertEqual(self.effect(rules, "edit", path), "deny", path)
        for action in ("question", "subagent", "execute", "opencode_session_mutate"):
            self.assertEqual(self.effect(rules, action, "*"), "deny")
        self.assertEqual(self.effect(rules, "edit", "internal/demo/demo.go"), "allow")
        for path in (".github/workflows/release.yml", ".github/workflows/tests.yml",
                     ".github/release/helper.py", ".github/CODEOWNERS"):
            self.assertEqual(self.effect(rules, "edit", path), "allow", path)
        for command in ("gofmt -w internal/demo/demo.go", "make lint", "make workflow-test",
                        "go test ./internal/demo"):
            self.assertEqual(self.effect(rules, "shell", command), "allow")
        self.assertEqual(self.effect(rules, "shell", "sh -c true"), "deny")
        self.assertEqual(self.effect(rules, "read", ".env"), "deny")

    def test_worker_documentation_permissions_are_narrow(self):
        _, rules = self.agent("ops-task")
        allowed = (
            "scripts/check-docs.sh", "chmod +x scripts/check-docs.sh",
            "docker run --rm example jekyll build",
        )
        denied = ("scripts/check-docs.sh --skip-build", "chmod +x scripts/other.sh",
                  "chmod 777 scripts/check-docs.sh", "chmod +x scripts/check-docs.sh other",
                  "python3 -c pass", "ruby -e pass",
                  "ruby --version", "bundle --version", "bundle install", "bundle lock",
                  "bundle check", "bundle exec jekyll build --baseurl /example",
                  "bundle exec jekyll serve", "bundle exec ruby -e pass",
                  "bundle config set path elsewhere", "npm install")
        for command in allowed:
            with self.subTest(command=command):
                self.assertEqual(self.effect(rules, "shell", command), "allow")
        for command in denied:
            with self.subTest(command=command):
                self.assertEqual(self.effect(rules, "shell", command), "deny")
        self.assertEqual(self.effect(rules, "webfetch",
                         "https://docs.kernel.org/admin-guide/cgroup-v2.html"), "allow")
        self.assertEqual(self.effect(rules, "webfetch", "https://example.com/"), "deny")

    def test_worker_allows_git_docker_and_go_development(self):
        commands = (
            "git", "git add internal/demo/demo.go", "git commit -m change",
            "git fetch origin", "git pull --ff-only", "git push origin feature",
            "git switch -c feature", "git reset --soft HEAD~1",
            "docker version", "docker build -t ncsync:test .",
            "docker compose up -d", "docker compose logs --no-color",
            "docker compose down --volumes", "docker run --rm ncsync:test",
            "docker volume create ncsync-test", "docker-compose up -d",
            "go version", "go env", "go get example.com/module@latest",
            "go mod download", "go mod tidy", "go mod edit -require=example.com/module@v1.0.0",
            "go install example.com/tool@latest", "go build ./...", "go test ./...",
            "gofmt -w internal/demo/demo.go", "make check", "golangci-lint version",
        )
        for agent in ("ops-task",):
            _, rules = self.agent(agent)
            for command in commands:
                with self.subTest(agent=agent, command=command):
                    self.assertEqual(self.effect(rules, "shell", command), "allow")

    def test_worker_allows_only_read_only_github_actions_commands(self):
        allowed = (
            "gh --version", "gh run list", "gh run view 123 --log",
            "gh run view 123 --log-failed --repo owner/repo",
            "gh run watch 123 --exit-status", "gh run download 123 --dir .integration/artifacts",
            "gh workflow list", "gh workflow view tests.yml",
        )
        denied = (
            "gh run rerun 123", "gh run cancel 123", "gh run delete 123",
            "gh workflow run tests.yml", "gh workflow enable tests.yml",
            "gh workflow disable tests.yml", "gh api repos/owner/repo/actions/runs",
            "gh api --method POST repos/owner/repo/actions/workflows/tests.yml/dispatches",
            "gh alias set mutate anything", "gh extension exec mutate",
            "gh pr create --title change --body change",
        )
        for agent in ("ops-task",):
            _, rules = self.agent(agent)
            for command in allowed:
                with self.subTest(agent=agent, command=command):
                    self.assertEqual(self.effect(rules, "shell", command), "allow")
            for command in denied:
                with self.subTest(agent=agent, command=command):
                    self.assertEqual(self.effect(rules, "shell", command), "deny")


if __name__ == "__main__":
    unittest.main()
