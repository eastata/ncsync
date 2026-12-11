"""Execution tests use mocked OpenCode sessions, not live-provider evidence."""

import importlib.util
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("openspec_gate", Path(__file__).with_name("openspec-gate.py"))
gate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gate)
REAL_SNAPSHOT = gate.source_snapshot
REAL_VERIFY_PLAN = gate.verify_plan
REAL_ROOT = gate.ROOT

TASKS = f"""## Implementation
- [ ] T01: Handle empty input
  Scope: `internal/demo/*`
  Acceptance: Empty input is safe; nonempty behavior is unchanged.
  Category: host-unit
  Environment: host
  Validation: `go test ./internal/demo`

- [ ] T02: Reconcile documentation
  Scope: `docs/**`
  Acceptance: {gate.DOCS_ACCEPTANCE}
  Category: documentation-build
  Environment: host-toolchain
  Validation: `{gate.DOCS_CHECK}`

## Final validation
- `go vet ./...`
- `make lint`
- `make workflow-test`
- `{gate.DOCS_CHECK}`
"""


class GateTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.path = self.root / "openspec/changes/example"
        (self.path / "specs/demo").mkdir(parents=True)
        (self.root / "openspec/specs/engineering").mkdir(parents=True)
        (self.root / "openspec/specs/engineering/spec.md").write_text("engineering")
        for name, text in {".openspec.yaml": "schema: spec-driven", "proposal.md": "proposal",
                           "design.md": "design", "tasks.md": TASKS, "specs/demo/spec.md": "delta"}.items():
            (self.path / name).write_text(text)
        self.snapshot = {"internal/demo/demo.go": "initial"}
        self.sessions, self.messages, self.jobs = {}, {}, {}
        self.count = 0
        self.mock(gate, "ROOT", self.root)
        self.mock(gate, "source_snapshot", side_effect=lambda: dict(self.snapshot))
        self.mock(gate, "verify_plan")
        self.mock(gate, "command_json", side_effect=self.api)
        env = patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_primary"})
        env.start()
        self.addCleanup(env.stop)
        self.session("ses_primary")
        self.approvals()

    def mock(self, obj, name, *args, **kwargs):
        handle = patch.object(obj, name, *args, **kwargs)
        result = handle.start()
        self.addCleanup(handle.stop)
        return result

    def session(self, sid, worker=False):
        provider, model = gate.TASK_AGENT[1].split("/") if worker else ("openai", "primary-model")
        self.sessions[sid] = {"agent": "ops-task" if worker else "openspec",
                              "model": {"providerID": provider, "id": model},
                              "location": {"directory": str(self.root)},
                              "time": {"created": gate.time.time() * 1000 + 1},
                              "outcome": "running"}
        if worker:
            self.sessions[sid]["parentID"] = "ses_primary"
        self.messages[sid] = []

    def api(self, args):
        from urllib.parse import parse_qs, urlsplit
        url = urlsplit(args[-1])
        if url.path.startswith("/api/agent/"):
            provider, model = gate.TASK_AGENT[1].split("/")
            return {"data": {"mode": "subagent", "steps": gate.WORKER_STEPS,
                              "model": {"providerID": provider, "id": model}}}
        if url.path == "/api/experimental/job":
            return {"data": self.jobs.get(parse_qs(url.query)["sessionID"][0], [])}
        sid = url.path.split("/")[3]
        if url.path.endswith("/message"):
            return {"data": self.messages[sid], "cursor": {"next": None}}
        return {"data": self.sessions[sid]}

    def approvals(self):
        for phase in ("plan", "review"):
            gate.atomic_json(gate.evidence_path(self.path, phase + ".json"), {
                "change": "example", "decision": gate.DECISIONS[phase],
                "plan_fingerprint": gate.fingerprint(self.path)})

    def execute(self, op, **data):
        return gate.execution("example", op, data)

    def start(self, key="host/pinned/tools-v1"):
        return self.execute("start", environment_key=key)

    def journal(self):
        return gate.read_execution(self.path)

    def prepare(self, task="T01", **extra):
        data = {"task_id": task, "context": {
            "objective": "Empty input safely returns an empty result.",
            "non_goals": "No new interfaces or unrelated cleanup.",
            "interfaces": "demo.go and demo_test.go; existing Handle signature.",
            "invariants": "Preserve ownership and nonempty behavior.",
            "progress": "No previous edits."},
            "budget": {"startup": 3, "implementation": 13, "verification": 6}, **extra}
        return self.execute("prepare", **data)

    def launch(self, prepared, text=None, change=True):
        self.count += 1
        sid = f"ses_child{self.count}"
        self.session(sid, True)
        self.execute("attach", session_id=sid)
        self.messages[sid] = [{"type": "user", "text": json.dumps(prepared["packet"])}]
        return self.stop(sid, prepared, text, change)

    def stop(self, sid, prepared, text=None, change=True):
        if change:
            name = "docs/guide.md" if prepared["task_id"] == "T02" else "internal/demo/demo.go"
            self.snapshot[name] = str(self.count) + str(gate.time.time())
        self.sessions[sid]["outcome"] = "succeeded"
        self.sessions[sid]["time"]["idle"] = gate.time.time() * 1000 + 100
        if prepared.get("followup"):
            self.messages[sid].insert(0, {"type": "user", "text": json.dumps(prepared["packet"])})
        self.messages[sid].insert(0, {"type": "assistant",
                                     "agent": "ops-task", "model": self.sessions[sid]["model"],
                                     "content": [{
            "type": "text", "text": text if text is not None else json.dumps({
                "status": "ready", "summary": "Implemented behavior and assertions.", "remaining": []})}]})
        return sid

    def finish(self, task="T01", text=None, change=True):
        prepared = self.prepare(task)
        sid = self.launch(prepared, text, change)
        return sid, self.execute("finish")

    def checks(self, task="T01"):
        contracts, _ = gate.task_contracts((self.path / "tasks.md").read_text())
        return [self.execute("validate", command=c) for c in contracts[task]["checks"]]

    def run_true(self):
        return patch.object(gate, "allowed_check", return_value=["/usr/bin/true"])

    def review(self, task="T01", accepted=True, progress="useful"):
        return self.execute("review", task_id=task, accepted=accepted, progress=progress,
                            evidence="demo.go: Handle and demo_test.go: explicit empty/nonempty assertions.",
                            reason="" if accepted else "Add the missing nonempty assertion.")

    def complete(self):
        self.start()
        for task in ("T01", "T02"):
            self.finish(task)
            self.checks(task)
            self.review(task)
        for c in ("go test ./internal/demo", gate.DOCS_CHECK, "go vet ./...", "make lint", "make workflow-test"):
            self.execute("validate", command=c)
        return self.execute("report")

    def test_success_captures_actual_source_and_checks_then_archives(self):
        with self.run_true():
            report = self.complete()
        journal = self.journal()
        self.assertEqual(len(journal["attempts"]), 2)
        self.assertEqual(journal["attempts"][0]["files_changed"], ["internal/demo/demo.go"])
        self.assertEqual(report["tree_hash"], gate.digest(self.snapshot))
        self.assertTrue(all(t["state"] == "done" for t in report["tasks"].values()))
        data = {"decision": "COMPLETED", "unresolved_issues": [], "actions": ["checked"]}
        gate.record_phase("example", "apply", data)
        gate.check_archive("example")
        self.assertEqual((self.path / "tasks.md").read_text().count("[x]"), 2)

    def test_partial_progress_bounded_same_child_followup(self):
        self.start()
        sid, captured = self.finish(text='{"status":"partial","summary":"empty case done","remaining":["nonempty"]}')
        self.assertEqual(captured["result"]["claim"]["status"], "partial")
        self.review(accepted=False)
        prepared = self.prepare(session_id=sid)
        self.assertTrue(prepared["followup"])
        self.stop(sid, prepared)
        self.execute("finish")
        with self.run_true():
            self.checks()
        self.review()
        self.assertEqual(len(self.journal()["attempts"]), 2)
        self.assertEqual(self.journal()["tasks"]["T01"]["state"], "done")

    def test_malformed_and_missing_metadata_do_not_need_worker_retry(self):
        for output in ("done without JSON or tree hash", '{"status":"ready"}', ""):
            with self.subTest(output=output):
                # Same captured stopped work can be re-reviewed; no extra worker.
                if not self.journal_exists():
                    self.start()
                    sid, _ = self.finish(text=output)
                else:
                    sid = "ses_child1"
                self.messages[sid][0]["content"][0]["text"] = output
                parsed = gate.worker_result(self.messages[sid])
                self.assertEqual(parsed["format"], "malformed")
                with self.run_true():
                    self.checks()
                self.review()
                self.assertEqual(len(self.journal()["attempts"]), 1)

    def journal_exists(self):
        return gate.evidence_path(self.path, "execution.json").exists()

    def test_missing_response_is_not_passing_evidence(self):
        self.start()
        prepared = self.prepare()
        sid = self.launch(prepared)
        self.messages[sid] = [m for m in self.messages[sid] if m["type"] == "user"]
        captured = self.execute("finish")
        self.assertEqual(captured["result"]["format"], "missing")
        with self.assertRaisesRegex(gate.GateError, "missing passing"):
            self.review()
        with self.run_true():
            self.checks()
        self.review()

    def test_real_check_failure_then_scoped_lint_or_assertion_repair(self):
        self.start()
        self.finish()
        with patch.object(gate, "allowed_check", return_value=["/usr/bin/false"]):
            failed = self.checks()[0]
        self.assertEqual(failed["result"], "FAIL")
        with self.assertRaisesRegex(gate.GateError, "missing passing"):
            self.review()
        self.review(accepted=False)
        self.finish()
        with self.run_true():
            passed = self.checks()[0]
        self.assertEqual(passed["result"], "PASS")
        self.assertNotEqual(failed["tree_hash"], passed["tree_hash"])
        self.review()
        self.assertEqual([v["result"] for v in self.journal()["validations"]], ["FAIL", "PASS"])

    def test_semantic_rejection_and_reopen_done_task_use_normal_path(self):
        self.start()
        self.finish()
        with self.run_true():
            self.checks()
        self.review(accepted=False)
        self.assertEqual(self.journal()["tasks"]["T01"]["state"], "needs-work")
        self.review()
        self.review(accepted=False)  # later check exposes a real acceptance gap
        self.finish()
        with self.run_true():
            self.checks()
        self.review()

    def test_two_no_progress_turns_stop_and_resume_does_not_reset(self):
        self.start()
        for _ in range(2):
            self.finish(change=False)
            self.review(accepted=False, progress="none")
        self.assertEqual(self.journal()["tasks"]["T01"]["state"], "blocked")
        self.start()
        with self.assertRaisesRegex(gate.GateError, "blocked"):
            self.prepare()
        self.assertEqual(len(self.journal()["attempts"]), 2)

    def test_repeated_exhaustion_requires_new_decomposition_not_more_rounds(self):
        self.start()
        for _ in range(2):
            self.finish(text='{"status":"partial","reason":"budget","summary":"useful","remaining":["more"]}')
            self.review(accepted=False)
        with self.assertRaisesRegex(gate.GateError, "blocked"):
            self.prepare()

    def test_task_and_change_effort_bounds(self):
        self.start()
        for _ in range(gate.MAX_ATTEMPTS):
            self.finish()
            self.review(accepted=False)
        with self.assertRaisesRegex(gate.GateError, "blocked"):
            self.prepare()
        journal = self.journal()
        journal["tasks"]["T01"]["state"] = "needs-work"
        gate.atomic_json(gate.evidence_path(self.path, "execution.json"), journal)
        with self.assertRaisesRegex(gate.GateError, "effort bound"):
            self.prepare()

    def test_pause_capture_resume_and_safe_new_supervisor(self):
        self.start()
        prepared = self.prepare()
        sid = self.launch(prepared)
        self.execute("pause", reason="User withheld continuation.")
        self.execute("finish")  # capture stopped work while paused
        self.start()  # start must not silently clear a pause
        with self.assertRaisesRegex(gate.GateError, "paused"):
            self.checks()
        with self.assertRaisesRegex(gate.GateError, "explicit user"):
            self.execute("resume", user_requested=False, evidence="guess")
        self.session("ses_newprimary")
        with patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_newprimary"}):
            self.start()
            self.assertTrue(self.journal()["paused"])
            self.execute("resume", user_requested=True, evidence="User now requested continuation.")
            with self.run_true():
                self.checks()
            self.review()
        self.assertEqual(self.journal()["attempts"][0]["session_id"], sid)

    def test_pending_unknown_child_cannot_be_finished_or_relaunched(self):
        self.start()
        self.prepare()
        with self.assertRaisesRegex(gate.GateError, "unknown child"):
            self.execute("finish")
        self.start()
        with self.assertRaisesRegex(gate.GateError, "pending child"):
            self.prepare()

    def early_child(self):
        self.start()
        self.session("ses_early", True)
        self.sessions["ses_early"]["time"]["created"] = gate.time.time() * 1000 - 1000
        prepared = self.prepare()
        packet = dict(prepared["packet"])
        packet.pop("check_command")
        packet["progress"] = "Actual launch context, before reservation."
        prompt = json.dumps(packet) + ', "budget": ' + json.dumps(prepared["budget"]) + "}"
        self.messages["ses_primary"] = [{
            "id": "msg_launch", "type": "assistant", "content": [{
                "id": "call_launch", "type": "tool", "name": "subagent",
                "time": {"ran": self.sessions["ses_early"]["time"]["created"] - 1},
                "state": {"input": {"agent": "ops-task", "prompt": prompt},
                          "metadata": {"sessionID": "ses_early"}}}]}]
        self.messages["ses_early"] = [{"type": "user", "text":
                                       "You are a subagent spawned by another session.\n" + prompt}]
        self.stop("ses_early", prepared)
        return prepared

    def recover_early(self):
        return self.execute("recover-early", session_id="ses_early",
                            evidence="Inspected native launch and unchanged reservation baseline.")

    def test_recover_early_records_actual_packet_and_keeps_ordinary_review(self):
        prepared = self.early_child()
        with self.assertRaisesRegex(gate.GateError, "fresh child"):
            self.execute("attach", session_id="ses_early")
        self.recover_early()
        attempt = self.journal()["attempts"][-1]
        self.assertEqual(attempt["packet"], prepared["packet"])
        self.assertEqual(attempt["early_recovery"]["actual_packet"]["progress"],
                         "Actual launch context, before reservation.")
        self.assertEqual(attempt["early_recovery"]["launch_tool_id"], "call_launch")
        self.assertEqual(len(self.journal()["attempts"]), 1)
        result = self.execute("finish")
        self.assertTrue(result["scope_ok"])
        self.assertEqual(result["files_changed"], ["internal/demo/demo.go"])
        with self.assertRaisesRegex(gate.GateError, "passing"):
            self.review()
        with self.run_true():
            self.checks()
        self.review()

    def test_recover_early_rejects_running_jobs_and_missing_or_conflicting_evidence(self):
        prepared = self.early_child()
        baseline = self.journal()
        child = self.sessions["ses_early"]
        child["outcome"] = "running"
        with self.assertRaisesRegex(gate.GateError, "not known stopped"):
            self.recover_early()
        child["outcome"] = "succeeded"
        self.jobs["ses_early"] = [{"id": "job"}]
        with self.assertRaisesRegex(gate.GateError, "background"):
            self.recover_early()
        self.jobs["ses_early"] = []
        launch = self.messages["ses_primary"][0]["content"][0]
        launch["state"]["metadata"]["sessionID"] = "ses_other"
        with self.assertRaisesRegex(gate.GateError, "one native launch"):
            self.recover_early()
        launch["state"]["metadata"]["sessionID"] = "ses_early"
        self.messages["ses_early"][-1]["text"] = "different assignment"
        with self.assertRaisesRegex(gate.GateError, "assignment differs"):
            self.recover_early()
        self.assertEqual(self.journal(), baseline)
        self.assertEqual(prepared["tree_before"], gate.digest(baseline["last_snapshot"]))

    def test_recover_early_rejects_wrong_contract_duplicate_and_parent(self):
        self.early_child()
        launch = self.messages["ses_primary"][0]["content"][0]
        original = launch["state"]["input"]["prompt"]
        launch["state"]["input"]["prompt"] = original.replace('"task_id": "T01"', '"task_id": "T02"')
        with self.assertRaisesRegex(gate.GateError, "contract differs"):
            self.recover_early()
        launch["state"]["input"]["prompt"] = original
        self.messages["ses_primary"][0]["content"].append(dict(launch))
        with self.assertRaisesRegex(gate.GateError, "one native launch"):
            self.recover_early()
        self.messages["ses_primary"][0]["content"].pop()
        self.sessions["ses_early"]["parentID"] = "ses_other"
        with self.assertRaisesRegex(gate.GateError, "unused child"):
            self.recover_early()

    def test_recover_early_requires_original_turn_and_consistent_baseline(self):
        self.early_child()
        baseline = self.journal()
        self.messages["ses_early"].append({"type": "user", "text": "untracked follow-up"})
        with self.assertRaisesRegex(gate.GateError, "follow-ups"):
            self.recover_early()
        self.messages["ses_early"].pop()
        child = self.sessions["ses_early"]
        idle = child["time"]["idle"]
        child["time"]["idle"] = baseline["attempts"][-1]["prepared_at"] - 1
        with self.assertRaisesRegex(gate.GateError, "not known stopped"):
            self.recover_early()
        child["time"]["idle"] = idle
        child["model"]["id"] = "different"
        with self.assertRaisesRegex(gate.GateError, "agent/model"):
            self.recover_early()
        self.assertEqual(self.journal(), baseline)

    def test_recover_early_does_not_clear_pause_or_authorize_more_work(self):
        self.early_child()
        self.execute("pause", reason="User paused.")
        self.recover_early()
        with self.assertRaisesRegex(gate.GateError, "paused"):
            self.checks()
        self.execute("finish")
        self.review(accepted=False)
        with self.assertRaisesRegex(gate.GateError, "paused"):
            self.prepare()
        self.assertTrue(self.journal()["paused"])

    def test_recover_early_rejects_child_older_than_captured_work(self):
        self.early_child()
        journal = self.journal()
        journal["attempts"].insert(0, {
            "task_id": "T01", "parent_id": "ses_primary", "prepared_at": 1,
            "finished_at": self.sessions["ses_early"]["time"]["created"] + 1,
            "review": {"accepted": True}})
        gate.atomic_json(gate.evidence_path(self.path, "execution.json"), journal)
        with self.assertRaisesRegex(gate.GateError, "predates earlier captured work"):
            self.recover_early()
        self.assertEqual(self.journal(), journal)

    def test_running_or_background_child_blocks_capture(self):
        self.start()
        prepared = self.prepare()
        sid = self.launch(prepared)
        self.sessions[sid]["outcome"] = "running"
        with self.assertRaisesRegex(gate.GateError, "not known stopped"):
            self.execute("finish")
        self.sessions[sid]["outcome"] = "succeeded"
        self.jobs[sid] = [{"id": "job"}]
        with self.assertRaisesRegex(gate.GateError, "background"):
            self.execute("finish")
        self.jobs[sid] = []
        self.execute("finish")

    def test_wrong_parent_model_and_followup_identity_are_rejected(self):
        self.start()
        prepared = self.prepare()
        self.session("ses_wrong", True)
        self.sessions["ses_wrong"]["model"]["id"] = "expensive-unapproved"
        with self.assertRaisesRegex(gate.GateError, "agent/model"):
            self.execute("attach", session_id="ses_wrong")
        self.sessions["ses_wrong"]["model"]["id"] = gate.TASK_AGENT[1].split("/")[1]
        self.sessions["ses_wrong"]["parentID"] = "ses_other"
        with self.assertRaisesRegex(gate.GateError, "fresh child"):
            self.execute("attach", session_id="ses_wrong")
        self.launch(prepared)
        self.execute("finish")
        self.review(accepted=False)
        with self.assertRaisesRegex(gate.GateError, "same task"):
            self.prepare(session_id="ses_wrong")

    def test_out_of_scope_changes_retained_and_block_acceptance(self):
        self.start()
        prepared = self.prepare()
        self.launch(prepared)
        self.snapshot["AGENTS.md"] = "unexpected control edit"
        result = self.execute("finish")
        self.assertFalse(result["scope_ok"])
        self.assertIn("AGENTS.md", result["files_changed"])
        with self.assertRaisesRegex(gate.GateError, "scope/source"):
            self.review()
        self.assertEqual(self.snapshot["AGENTS.md"], "unexpected control edit")

    def test_unaccounted_source_stops_resume_until_explicit_reconciliation(self):
        self.start()
        self.snapshot["unrelated.go"] = "user work"
        with self.assertRaisesRegex(gate.GateError, "unaccounted"):
            self.start()
        self.execute("reconcile", affected_tasks=["T01"], evidence="Inspected unrelated work; no overlap.")
        self.start()

    def test_explicit_external_deletion_resolution_preserves_capture_and_allows_correction(self):
        name = "openspec/old-report.md"
        self.snapshot[name] = "unrelated report"
        self.start()
        prepared = self.prepare()
        self.launch(prepared)
        del self.snapshot[name]  # Same source delta as a concurrent staged deletion.
        captured = self.execute("finish")
        self.assertFalse(captured["scope_ok"])
        before = self.journal()
        self.execute("reconcile", affected_tasks=["T01"], evidence="Inspected external deletion; preserve.")
        with self.assertRaisesRegex(gate.GateError, "scope/source"):
            self.review(accepted=False)
        with self.assertRaisesRegex(gate.GateError, "review stopped"):
            self.prepare()
        self.execute("reconcile", affected_tasks=["T01"], external_files=[name],
                     evidence="Confirmed deletion is unrelated user work, not a worker edit.")
        # Resolving attribution is not acceptance or a replacement for fresh checks.
        with self.assertRaisesRegex(gate.GateError, "missing passing"):
            self.review()
        self.review(accepted=False)
        self.assertEqual(self.journal()["attempts"][0]["scope_ok"], False)
        for field in ("files_changed", "tree_before", "tree_after", "result"):
            self.assertEqual(self.journal()["attempts"][0][field], before["attempts"][0][field])
        self.assertNotIn(name, self.snapshot)
        self.assertEqual(len(self.journal()["attempts"]), 1)
        self.assertEqual(self.journal()["validations"], before["validations"])
        self.finish()
        with self.run_true():
            self.checks()
        self.review()

    def test_external_resolution_requires_all_and_only_captured_outside_paths(self):
        self.start()
        prepared = self.prepare()
        self.launch(prepared)
        self.snapshot["AGENTS.md"] = "unexpected edit"
        self.snapshot["other.go"] = "external work"
        self.execute("finish")
        before = self.journal()
        for external in (["other.go"], ["missing.go"], ["other.go", "other.go"],
                         ["AGENTS.md", "other.go", "internal/demo/demo.go"], "other.go", [None]):
            with self.subTest(external=external):
                with self.assertRaises(gate.GateError):
                    self.execute("reconcile", affected_tasks=["T01"], external_files=external,
                                 evidence="Inspected.")
                self.assertEqual(self.journal(), before)
        self.execute("reconcile", affected_tasks=["T02"], evidence="Other task only.")
        with self.assertRaisesRegex(gate.GateError, "scope/source"):
            self.review(accepted=False)

    def test_external_resolution_does_not_cover_new_source_or_later_attempt(self):
        self.start()
        prepared = self.prepare()
        self.launch(prepared)
        self.snapshot["external.go"] = "user work"
        self.execute("finish")
        self.execute("reconcile", affected_tasks=["T01"], external_files=["external.go"],
                     evidence="Confirmed external ownership.")
        self.snapshot["external.go"] = "changed again"
        with self.assertRaisesRegex(gate.GateError, "scope/source"):
            self.review(accepted=False)
        self.execute("reconcile", affected_tasks=["T01"], evidence="Inspected later source edit.")
        self.review(accepted=False)
        prepared = self.prepare()
        self.launch(prepared)
        self.snapshot["external.go"] = "another concurrent edit"
        self.execute("finish")
        with self.assertRaisesRegex(gate.GateError, "scope/source"):
            self.review(accepted=False)

    def test_new_supervisor_can_reconcile_external_repairs_before_start(self):
        self.start()
        self.finish()
        self.snapshot["scripts/gate.py"] = "authorized tooling repair"
        self.session("ses_repair")
        with patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_repair"}):
            with self.assertRaisesRegex(gate.GateError, "unaccounted"):
                self.start()
            self.execute("reconcile", affected_tasks=["T01"], evidence="Inspected authorized repair.")
            self.start()
            self.review(accepted=False)
        self.assertIn("ses_repair", self.journal()["supervisors"])
        self.assertEqual(len(self.journal()["attempts"]), 1)

    def test_external_resolution_requires_stopped_worker_and_current_approval(self):
        self.start()
        prepared = self.prepare()
        self.launch(prepared)
        with self.assertRaisesRegex(gate.GateError, "stop child"):
            self.execute("reconcile", affected_tasks=["T01"], evidence="Not stopped.")
        self.snapshot["external.go"] = "user work"
        self.execute("finish")
        (self.path / "proposal.md").write_text("changed requirements")
        with self.assertRaisesRegex(gate.GateError, "stale"):
            self.execute("reconcile", affected_tasks=["T01"], external_files=["external.go"],
                         evidence="No current approval.")

    def test_scope_resolution_is_plan_specific_and_does_not_reset_effort(self):
        self.start()
        prepared = self.prepare()
        self.launch(prepared)
        self.snapshot["external.go"] = "user work"
        self.execute("finish")
        self.execute("reconcile", affected_tasks=["T01"], external_files=["external.go"],
                     evidence="Confirmed external ownership.")
        self.review(accepted=False, progress="none")
        (self.path / "proposal.md").write_text("changed requirements")
        self.approvals()
        self.execute("reconcile", affected_tasks=["T01"], evidence="Reviewed changed plan.")
        with self.assertRaisesRegex(gate.GateError, "scope/source"):
            self.review(accepted=False)
        self.assertEqual(self.journal()["tasks"]["T01"]["no_progress"], 1)
        self.assertEqual(len(self.journal()["attempts"]), 1)
        self.execute("reconcile", affected_tasks=["T01"], external_files=["external.go"],
                     evidence="Rechecked attribution against the new plan.")
        self.review(accepted=False)
        self.assertEqual(self.journal()["tasks"]["T01"]["no_progress"], 1)

    def test_real_staged_deletion_can_be_reconciled_without_unstaging_or_resetting(self):
        subprocess.run(["git", "init", "-q", str(self.root)], check=True)
        source = self.root / "internal/demo/demo.go"
        source.parent.mkdir(parents=True)
        source.write_text("original")
        report = self.root / "openspec/old-report.md"
        report.write_text("unrelated historical report")
        git = ["git", "-C", str(self.root)]
        subprocess.run([*git, "add", "internal/demo/demo.go", "openspec/old-report.md"], check=True)
        subprocess.run([*git, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.test",
                        "-c", "commit.gpgsign=false", "commit", "-qm", "fixture"], check=True)
        with patch.object(gate, "source_snapshot", side_effect=REAL_SNAPSHOT):
            self.start()
            prepared = self.prepare()
            self.launch(prepared, change=False)
            source.write_text("implemented")
            subprocess.run([*git, "rm", "-q", "--", "openspec/old-report.md"], check=True)
            captured = self.execute("finish")
            self.assertFalse(captured["scope_ok"])
            self.assertEqual(captured["files_changed"],
                             ["internal/demo/demo.go", "openspec/old-report.md"])
            self.execute("reconcile", affected_tasks=["T01"], external_files=["openspec/old-report.md"],
                         evidence="Inspected unrelated staged deletion; retain it unchanged.")
            self.review(accepted=False)
            self.prepare()
        staged = subprocess.run([*git, "diff", "--cached", "--name-status"],
                                check=True, capture_output=True, text=True).stdout
        self.assertEqual(staged, "D\topenspec/old-report.md\n")
        self.assertFalse(report.exists())
        self.assertEqual(source.read_text(), "implemented")
        self.assertFalse(self.journal()["attempts"][0]["scope_ok"])

    def test_requirement_change_needs_current_review_only_affected_tasks_reopen(self):
        with self.run_true():
            self.complete()
        previous = self.journal()
        (self.path / "proposal.md").write_text("changed product requirements")
        self.assertFalse(self.execute("status")["requirements_current"])
        with self.assertRaisesRegex(gate.GateError, "stale"):
            self.start()
        self.approvals()
        self.execute("reconcile", affected_tasks=["T02"], evidence="Only docs acceptance affected; reviewed.")
        self.assertEqual(self.journal()["tasks"]["T01"]["state"], "done")
        self.assertEqual(self.journal()["tasks"]["T02"]["state"], "needs-work")
        self.assertEqual(self.journal()["attempts"], previous["attempts"])

    def test_reopened_acceptance_can_follow_later_repair_without_being_accepted_early(self):
        self.start()
        self.finish()
        with self.run_true():
            self.checks()
        self.review()
        self.execute("reconcile", affected_tasks=["T01"],
                     evidence="T01 reacceptance requires the later T02 correction.")
        before = self.journal()
        with self.assertRaisesRegex(gate.GateError, "T01.*execution_order.*reconcile"):
            self.prepare("T02")
        result = self.execute("reconcile", affected_tasks=["T01"], execution_order=["T02", "T01"],
                              evidence="T02 uses retained interfaces; T01 remains open until repair acceptance.")
        self.assertEqual(result["next_task"], "T02")
        self.assertEqual(result["execution_order"], ["T02", "T01"])
        after = self.journal()
        self.assertEqual(after["attempts"], before["attempts"])
        self.assertEqual(after["validations"], before["validations"])
        self.assertEqual(after["tasks"]["T01"]["state"], "needs-work")
        self.assertEqual(after["reconciliations"][-1]["execution_order_before"], ["T01", "T02"])
        with self.assertRaisesRegex(gate.GateError, "execution incomplete"):
            self.execute("report")
        self.finish("T02")
        with self.run_true():
            self.checks("T02")
        self.review("T02")
        self.assertEqual(self.execute("status")["next_task"], "T01")
        # The repair changed the source: old passing checks cannot accept T01.
        with self.assertRaisesRegex(gate.GateError, "missing passing"):
            self.review()
        with self.run_true():
            self.checks()
        self.review()
        self.assertEqual(len(self.journal()["attempts"]), 2)  # No new T01 turn.
        self.assertIsNone(self.execute("status")["next_task"])

    def test_execution_order_requires_a_complete_unique_permutation_atomically(self):
        self.start()
        before = self.journal()
        for order in ([], ["T01"], ["T02", "T02"], ["T01", "T03"], "T02,T01",
                      ["T02", None], [["T01"], "T02"]):
            with self.subTest(order=order):
                with self.assertRaisesRegex(gate.GateError, "execution_order"):
                    self.execute("reconcile", affected_tasks=["T01"], execution_order=order,
                                 evidence="Inspected order.")
                self.assertEqual(self.journal(), before)

    def test_order_override_preserved_for_tooling_but_invalidated_by_changed_plan(self):
        self.start()
        self.execute("reconcile", affected_tasks=["T01"], execution_order=["T02", "T01"],
                     evidence="Repair before reacceptance.")
        self.snapshot["scripts/gate.py"] = "equivalent tooling edit"
        self.execute("reconcile", affected_tasks=["T01"], evidence="Inspected tooling.")
        self.assertEqual(self.execute("status")["execution_order"], ["T02", "T01"])
        (self.path / "proposal.md").write_text("changed requirements")
        with self.assertRaisesRegex(gate.GateError, "stale"):
            self.execute("reconcile", affected_tasks=["T01"], execution_order=["T02", "T01"],
                         evidence="No fresh approval.")
        self.approvals()
        self.execute("reconcile", affected_tasks=["T01"], evidence="Reviewed new plan.")
        self.assertEqual(self.execute("status")["execution_order"], ["T01", "T02"])

    def test_order_override_does_not_bypass_pending_capture_review_pause_or_effort(self):
        self.start()
        prepared = self.prepare()
        self.launch(prepared)
        with self.assertRaisesRegex(gate.GateError, "stop child"):
            self.execute("reconcile", affected_tasks=["T01"], execution_order=["T02", "T01"],
                         evidence="Cannot reorder a pending worker.")
        self.execute("finish")
        self.execute("reconcile", affected_tasks=["T01"], execution_order=["T02", "T01"],
                     evidence="Repair before acceptance.")
        with self.assertRaisesRegex(gate.GateError, "review stopped"):
            self.prepare("T02")
        self.review(accepted=False, progress="none")
        self.execute("pause", reason="Explicit user pause.")
        self.execute("reconcile", affected_tasks=["T01"], execution_order=["T01", "T02"],
                     evidence="Restore order without resuming.")
        self.assertTrue(self.journal()["paused"])
        self.assertEqual(self.journal()["tasks"]["T01"]["no_progress"], 1)
        with self.assertRaisesRegex(gate.GateError, "user paused"):
            self.prepare()
        self.execute("resume", user_requested=True, evidence="User explicitly continued.")
        for _ in range(gate.MAX_ATTEMPTS - 1):
            self.finish()
            self.review(accepted=False)
        self.execute("reconcile", affected_tasks=["T01"], execution_order=["T01", "T02"],
                      evidence="Order change does not grant another turn.")
        with self.assertRaisesRegex(gate.GateError, "effort bound"):
            self.prepare()
        self.assertEqual(len(self.journal()["attempts"]), gate.MAX_ATTEMPTS)

    def test_decomposition_replaces_tasks_without_discarding_old_attempts(self):
        self.start()
        self.finish()
        self.review(accepted=False)
        text = (self.path / "tasks.md").read_text().replace("T01:", "T03:")
        (self.path / "tasks.md").write_text(text)
        self.approvals()
        with self.assertRaisesRegex(gate.GateError, "changed/new"):
            self.execute("reconcile", affected_tasks=["T02"], evidence="split")
        self.execute("reconcile", affected_tasks=["T03"], evidence="Reviewed smaller task; retains prior progress.")
        self.assertIn("T01", self.journal()["retired_tasks"])
        self.assertEqual(len(self.journal()["attempts"]), 1)
        self.prepare(task="T03")

    def test_budget_and_packet_validation(self):
        self.start()
        with self.assertRaisesRegex(gate.GateError, "size useful"):
            self.prepare(budget={"startup": 10, "implementation": 10, "verification": 4})
        with self.assertRaisesRegex(gate.GateError, "incomplete task"):
            self.prepare(context={"objective": "not enough"})
        prepared = self.prepare()
        self.assertLess(len(json.dumps(prepared["packet"])), gate.MAX_PROMPT)
        self.assertNotIn("ops-context", json.dumps(prepared["packet"]))

    def test_check_cache_source_environment_and_log_identity(self):
        self.start()
        self.finish()
        with self.run_true():
            first = self.checks()[0]
            self.assertEqual(self.checks()[0], first)
            self.assertEqual(len(self.journal()["validations"]), 1)
            self.start(key="changed-toolchain")
            second = self.checks()[0]
        self.assertNotEqual(first["environment_key"], second["environment_key"])
        log = gate.evidence_path(self.path, second["log"])
        log.write_text("tampered")
        with self.assertRaisesRegex(gate.GateError, "log changed"):
            self.review()

    def test_worker_can_capture_own_check_not_other_operations(self):
        self.start()
        prepared = self.prepare()
        sid = self.launch(prepared)
        self.sessions[sid]["outcome"] = "running"
        with patch.dict(os.environ, {"OPENCODE_SESSION_ID": sid}), self.run_true():
            self.assertEqual(self.checks()[0]["result"], "PASS")
            with self.assertRaisesRegex(gate.GateError, "primary session"):
                self.execute("pause", reason="not worker protocol")
            with self.assertRaisesRegex(gate.GateError, "outside task"):
                self.execute("validate", command="make lint")
        self.sessions[sid]["outcome"] = "succeeded"
        self.execute("finish")
        self.review()

    def test_timeout_is_failure_and_missing_tool_is_not_run(self):
        self.start()
        self.finish()
        with patch.object(gate, "allowed_check", return_value=["/bin/sleep", "10"]), \
                patch.object(gate, "CHECK_TIMEOUT", 0.01):
            # Explicit timeout exercises process cleanup without a long-running child.
            journal = self.journal()
            value = gate.run_validation(self.path, journal, "go test ./internal/demo",
                                        "host", "timeout-environment", timeout=0.01)
            self.assertEqual(value["result"], "FAIL")
            self.assertIn("timeout", value["detail"])
        with patch.object(gate, "allowed_check", return_value=["nonexistent-ncsync-check-tool"]):
            result = self.checks()[0]
        self.assertEqual(result["result"], "NOT_RUN")

    def test_wrong_platform_cannot_satisfy_linux_check(self):
        text = TASKS.replace("Category: host-unit", "Category: linux-storage").replace(
            "Environment: host\n", "Environment: linux\n")
        (self.path / "tasks.md").write_text(text)
        self.approvals()
        self.start()
        self.finish()
        with self.run_true(), patch.object(gate, "linux_invocation",
                                           side_effect=gate.GateError("Linux unavailable")):
            result = self.checks()[0]
        self.assertEqual(result["environment"], "linux")
        self.assertEqual(result["result"], "NOT_RUN")
        with self.assertRaisesRegex(gate.GateError, "missing passing"):
            self.review()

    def test_failed_or_rejected_phase_replaces_success_and_preserves_it(self):
        old = gate.phase_report(self.path, "review")
        gate.record_phase("example", "review", {"decision": "REJECTED", "reason": "oversized task"})
        with self.assertRaisesRegex(gate.GateError, "stale"):
            gate.check_apply("example")
        self.assertEqual(gate.load(gate.evidence_path(self.path, f"review-{gate.digest(old)}.json")), old)

    def test_old_journal_is_not_migrated_or_overwritten(self):
        file = gate.evidence_path(self.path, "execution.json")
        gate.atomic_json(file, {"version": 1, "archive": "preserve"})
        before = file.read_bytes()
        with self.assertRaisesRegex(gate.GateError, "unsupported/invalid"):
            self.start()
        self.assertEqual(file.read_bytes(), before)

    def test_tooling_edits_do_not_invalidate_product_but_dependency_edits_do(self):
        before = gate.fingerprint(self.path)
        (self.root / "AGENTS.md").write_text("equivalent refactor")
        (self.root / "openspec/specs/unrelated").mkdir()
        (self.root / "openspec/specs/unrelated/spec.md").write_text("unrelated")
        self.assertEqual(before, gate.fingerprint(self.path))
        (self.path / "design.md").write_text("depends on `openspec/specs/unrelated/spec.md`")
        declared = gate.fingerprint(self.path)
        (self.root / "openspec/specs/unrelated/spec.md").write_text("changed requirement")
        self.assertNotEqual(declared, gate.fingerprint(self.path))

    def test_changed_task_contract_cannot_be_reconciled_as_unaffected(self):
        self.start()
        file = self.path / "tasks.md"
        file.write_text(TASKS.replace("Empty input is safe;", "Empty input must error;"))
        self.approvals()
        with self.assertRaisesRegex(gate.GateError, "changed/new"):
            self.execute("reconcile", affected_tasks=["T02"], evidence="No effect claimed.")

    def test_global_turn_bound_survives_task_decomposition(self):
        self.start()
        with patch.object(gate, "MAX_LAUNCHES", 1):
            self.finish()
            self.review(accepted=False)
            with self.assertRaisesRegex(gate.GateError, "effort bound"):
                self.prepare()

    def test_revised_policy_retains_history_and_enforces_new_ceiling(self):
        self.assertEqual((gate.MAX_ATTEMPTS, gate.MAX_LAUNCHES), (6, 61))
        self.start()
        with patch.object(gate, "MAX_LAUNCHES", 1):
            self.finish()
            with self.run_true():
                self.checks()
            self.review(accepted=False)
            with self.assertRaisesRegex(gate.GateError, "effort bound"):
                self.prepare()
        before = self.journal()
        with patch.object(gate, "MAX_LAUNCHES", 2):
            self.execute("pause", reason="Explicit pause survives the policy revision.")
            self.start()
            self.execute("reconcile", affected_tasks=["T01"],
                         evidence="Inspected retained implementation; one small assertion remains.")
            with self.assertRaisesRegex(gate.GateError, "user paused"):
                self.prepare()
            self.execute("resume", user_requested=True, evidence="Explicit continuation.")
            self.assertEqual(self.journal()["attempts"], before["attempts"])
            self.assertEqual(self.journal()["validations"], before["validations"])
            self.assertEqual(self.journal()["tasks"]["T01"]["no_progress"],
                             before["tasks"]["T01"]["no_progress"])
            self.finish()
            self.review(accepted=False)
            with self.assertRaisesRegex(gate.GateError, "effort bound"):
                self.prepare()
        self.assertEqual(len(self.journal()["attempts"]), 2)
        self.assertEqual(self.journal()["attempts"][0], before["attempts"][0])

    def test_usage_deduplicates_followups_and_never_invents_missing_cost(self):
        self.start()
        sid, _ = self.finish()
        self.review(accepted=False)
        prepared = self.prepare(session_id=sid)
        self.stop(sid, prepared)
        self.execute("finish")
        usage = self.execute("usage")
        self.assertEqual(len(usage["sessions"]), 2)
        self.assertIsNone(usage["total_cost"])
        self.sessions[sid]["cost"] = 0.1
        self.sessions["ses_primary"]["cost"] = 0.2
        self.assertAlmostEqual(self.execute("usage")["total_cost"], 0.3)

    def test_new_supervisor_can_archive_without_changing_journal(self):
        with self.run_true():
            self.complete()
        gate.record_phase("example", "apply", {"decision": "COMPLETED", "unresolved_issues": []})
        self.session("ses_archiver")
        before = gate.evidence_path(self.path, "execution.json").read_bytes()
        with patch.dict(os.environ, {"OPENCODE_SESSION_ID": "ses_archiver"}):
            gate.check_archive("example")
        self.assertEqual(before, gate.evidence_path(self.path, "execution.json").read_bytes())

    def test_stale_source_and_tampered_final_log_block_archive(self):
        with self.run_true():
            self.complete()
        gate.record_phase("example", "apply", {"decision": "COMPLETED", "unresolved_issues": []})
        before = dict(self.snapshot)
        self.snapshot["docs/guide.md"] = "changed after check"
        with self.assertRaisesRegex(gate.GateError, "stale execution"):
            gate.check_archive("example")
        self.snapshot = before
        check = self.journal()["validations"][-1]
        gate.evidence_path(self.path, check["log"]).write_text("edited log")
        with self.assertRaisesRegex(gate.GateError, "log changed"):
            gate.check_archive("example")

    def test_missing_json_field_types_are_reporting_failures_not_crashes(self):
        for claim in ({"status": {}, "summary": "x", "remaining": []},
                      {"status": "ready", "summary": "x", "remaining": [12]}):
            message = {"type": "assistant", "content": [{"type": "text", "text": json.dumps(claim)}]}
            self.assertEqual(gate.worker_result([message])["format"], "malformed")

    def test_native_turn_model_and_step_evidence(self):
        self.start()
        prepared = self.prepare()
        sid = self.launch(prepared)
        message = self.messages[sid][0]
        message["model"] = {"providerID": "other", "id": "unapproved"}
        with self.assertRaisesRegex(gate.GateError, "changed model"):
            self.execute("finish")
        message["model"] = self.sessions[sid]["model"]
        self.messages[sid] = [message] * 25 + self.messages[sid][1:]
        with self.assertRaisesRegex(gate.GateError, "step allowance"):
            self.execute("finish")

    def test_worker_output_is_portable_and_original_response_identifiable(self):
        raw = str(self.root / "internal/demo/demo.go") + " finished"
        result = gate.worker_result([{"type": "assistant", "content": [{"type": "text", "text": raw}]}])
        self.assertNotIn(str(self.root), result["text"])
        self.assertIn("./internal/demo/demo.go", result["text"])
        self.assertEqual(len(result["response_hash"]), 64)

    def test_strict_plan_validation_is_not_a_mocked_success_claim(self):
        contracts, _ = gate.task_contracts(TASKS)
        self.assertEqual(contracts["T01"]["environment"], "host")
        # Restore the actual verifier for this fixture only.
        actual = self.api
        def api(args):
            if args[:2] == ["openspec", "status"]:
                return {"schemaName": "spec-driven", "changeRoot": str(self.path),
                        "root": {"path": str(self.root)}, "isPlanningComplete": True}
            return actual(args)
        with patch.object(gate, "command_json", side_effect=api), \
                patch.object(gate.subprocess, "run", side_effect=subprocess.CalledProcessError(1, "openspec")):
            with self.assertRaisesRegex(gate.GateError, "strict OpenSpec"):
                REAL_VERIFY_PLAN("example")
        (self.path / "tasks.md").write_text(TASKS.replace("Reconcile documentation", "Skip docs"))
        with patch.object(gate, "command_json", side_effect=api):
            with self.assertRaisesRegex(gate.GateError, "last task"):
                REAL_VERIFY_PLAN("example")

    def test_check_source_mutation_and_path_output_are_captured_honestly(self):
        subprocess.run(["git", "init", "-q", str(self.root)], check=True)
        file = self.root / "internal/demo/demo.go"
        file.parent.mkdir(parents=True)
        file.write_text("original")
        (self.root / "link").symlink_to("internal/demo/demo.go")
        with patch.object(gate, "source_snapshot", side_effect=REAL_SNAPSHOT):
            self.start()
            journal = self.journal()
            program = "from pathlib import Path; Path('internal/demo/demo.go').write_text('mutation'); print(Path.cwd())"
            with patch.object(gate, "allowed_check", return_value=[sys.executable, "-c", program]):
                value = gate.run_validation(self.path, journal, "go test ./internal/demo", "host", "fixture")
            self.assertEqual(value["result"], "FAIL")
            self.assertTrue(value["source_mutated"])
            log = gate.evidence_path(self.path, value["log"]).read_text()
            self.assertNotIn(str(self.root), log)
            with self.assertRaisesRegex(gate.GateError, "unaccounted"):
                self.start()

    def test_successful_exit_with_empty_focused_filter_is_not_a_passing_test(self):
        self.start()
        journal = self.journal()
        with patch.object(gate, "allowed_check", return_value=[
                sys.executable, "-c", "print('ok fixture [no tests to run]')"]):
            result = gate.run_validation(self.path, journal, "go test ./internal/demo -run Missing",
                                         "host", "fixture")
        self.assertEqual(result["result"], "FAIL")
        self.assertIn("filter selected no tests", result["detail"])

    def test_private_evidence_path_symlink_and_unsafe_scope_are_rejected(self):
        with self.assertRaisesRegex(gate.GateError, "unsafe evidence"):
            gate.evidence_path(self.path, "../outside")
        with self.assertRaisesRegex(gate.GateError, "private path"):
            gate.atomic_json(gate.evidence_path(self.path, "private.json"),
                             {"path": str(self.root / "secret")})
        with self.assertRaisesRegex(gate.GateError, "unsafe task scope"):
            gate.task_contracts(TASKS.replace("internal/demo/*", "../outside/*"))
        outside = self.root / "outside"
        outside.mkdir()
        (self.path / "reports/linked").symlink_to(outside, target_is_directory=True)
        with self.assertRaisesRegex(gate.GateError, "unsafe evidence path"):
            gate.evidence_path(self.path, "linked/log")


class RealTreeAndInstructionTests(unittest.TestCase):
    def test_actual_git_tree_covers_modes_untracked_and_deletions(self):
        with tempfile.TemporaryDirectory(prefix="workflow space ") as directory:
            root = Path(directory)
            subprocess.run(["git", "init", "-q", directory], check=True)
            file = root / "tracked"
            file.write_text("original")
            subprocess.run(["git", "-C", directory, "add", "tracked"], check=True)
            with patch.object(gate, "ROOT", root):
                first = REAL_SNAPSHOT()
                file.chmod(0o755)
                self.assertNotEqual(first, REAL_SNAPSHOT())
                file.unlink()
                self.assertNotIn("tracked", REAL_SNAPSHOT())
                (root / "new").write_text("untracked")
                self.assertIn("new", REAL_SNAPSHOT())

    def test_worker_bootstrap_is_compact_and_separate_from_supervisor(self):
        worker = (REAL_ROOT / ".opencode/agents/ops-task.md").read_text()
        body = worker.split("---", 2)[2]
        self.assertLess(len(worker.encode()), 7000)
        self.assertLess(len(body.split()), 550)
        self.assertIn("Do NOT", body)
        self.assertIn("not the supervisor", (REAL_ROOT / "AGENTS.md").read_text())
        self.assertIn("steps: 24", worker)
        self.assertIn("model: " + gate.TASK_AGENT[1], worker)
        self.assertNotIn("tree_hash", body)


if __name__ == "__main__":
    unittest.main()
