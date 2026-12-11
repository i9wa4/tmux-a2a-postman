#!/usr/bin/env python3
"""Real-tmux deterministic recursive team workflow, separate from model evals."""

import argparse
import concurrent.futures
import hashlib
import json
import os
import pathlib
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import time
import uuid
from datetime import datetime, timezone

from mail_fixture import read_archive, workspace_files
from recursive_team.configuration import compile_config

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--postman", required=True)
parser.add_argument("--postman-md", type=pathlib.Path,
                    help="read an optional consumer policy into the private fixture")
parser.add_argument("--launch", choices=["env-a", "env-b"], help="start a seven-role builtin preset using private fixed-client stubs")
parser.add_argument("--builtin", action="store_true", help="exercise the absent-user-config standard root team")
parser.add_argument("--skill-root", type=pathlib.Path, action="append", default=[],
                    help="explicit metadata source for optional consumer skills")
parser.add_argument(
    "--case",
    choices=["all", "root", "chain", "branch", "declined", "missing"],
    default="all",
)
parser.add_argument("--depth", type=int, default=6)
parser.add_argument(
    "--timeout", type=int, default=360, help="whole-case progress deadline"
)
parser.add_argument("--output", type=pathlib.Path)
args = parser.parse_args()
if not 4 <= args.depth <= 12:
    parser.error(
        "--depth must be between 4 and 12; this bounds fixture cost, not production trees"
    )
if args.launch and not args.builtin:
    parser.error("--launch requires --builtin")
if args.builtin and (args.case != "root" or args.postman_md or args.skill_root):
    parser.error("--builtin requires --case root and no consumer policy/skills")
repo = pathlib.Path(__file__).resolve().parents[2]
terminal = repo / "scripts/validation/recursive_team/terminal.py"
template = (args.postman_md or repo / "testdata/config/recursive.md").resolve()
roles = ["messenger", "coordinator", "builder", "approver", "review-lead", "review-peer"]
if args.launch:
    roles += ["builder-alt"]
postman = str(pathlib.Path(args.postman).resolve())
skill_roots = [path.resolve() for path in args.skill_root] + [repo / "skills"]


def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True).encode()).hexdigest()


def case_tree(case):
    if case in {"root", "declined"}:
        return {"team-root": None}
    if case == "missing":
        return {"team-root": None, "team-missing": "team-root"}
    depth = 4 if case == "chain" else args.depth
    parents = {"team-root": None}
    parent = "team-root"
    for level in range(1, depth):
        name = "team-a" + str(level)
        parents[name] = parent
        parent = name
    if case == "branch":
        parents.update({"team-b1": "team-root", "team-b2": "team-b1"})
    return parents


def run_case(case):
    started = time.monotonic()
    fault_root = os.environ.get("POSTMAN_SMOKE_TEST_TRUNCATED_ACTION")
    if fault_root:
        root = pathlib.Path(fault_root).resolve()
        root.mkdir(mode=0o700)
    else:
        root = pathlib.Path(tempfile.mkdtemp(prefix="pm-team-", dir="/tmp")).resolve()
    home, evidence = root / "home", root / "evidence"
    home.mkdir(mode=0o700)
    evidence.mkdir(mode=0o700)
    if fault_root:
        # Negative control: a killed actor can leave a partial append behind.
        fault = evidence / "fault-trace"
        fault.mkdir(mode=0o700)
        (fault / "recipient.actions.jsonl").write_text(
            json.dumps({
                "hint": "m-20261123T000000.000000000Z-control",
                "completed_at": datetime.now(timezone.utc).isoformat(),
            }) + '\n{"hint":'
        )
    # Copy only explicitly selected source metadata into this owned HOME.
    # The default policy and skills are entirely PanePals-owned.
    catalog = home / ".codex/skills"
    if not args.builtin:
        catalog.mkdir(parents=True, mode=0o700)
    selected = [] if args.builtin else re.findall(
        r"^\s+- ([a-z0-9][a-z0-9-]*)$",
        template.read_text().split("\n---\n", 1)[0], re.MULTILINE
    )
    for name in selected:
        sources = [path / name / "SKILL.md" for path in skill_roots]
        source = next((path for path in sources if path.is_file()), None)
        if source is None:
            raise RuntimeError("configured fixture skill metadata is missing: " + name)
        destination = catalog / name
        destination.mkdir(mode=0o700)
        (destination / "SKILL.md").write_bytes(source.read_bytes())
    socket = str(root / "s")
    parents = case_tree(case)
    active = [name for name in parents if name != "team-missing"]
    config, tree_file = root / "panepals.md", root / "tree.json"
    tree_file.write_text(
        json.dumps(
            {
                "sessions": [
                    {"name": name, "parent": parent} for name, parent in parents.items()
                ]
            }
        )
    )
    env = {
        **os.environ,
        "HOME": str(home),
        "ZDOTDIR": str(home),
        "XDG_CONFIG_HOME": str(home / "config"),
        "XDG_DATA_HOME": str(home / "data"),
        "XDG_CACHE_HOME": str(home / "cache"),
        "XDG_STATE_HOME": str(root / "state"),
        "BASH_ENV": "",
        "ENV": "",
        "HISTFILE": str(home / "history"),
        "INPUTRC": str(home / "inputrc"),
        "SHELL": shutil.which("bash"),
        "GIT_CONFIG_GLOBAL": os.devnull,
        "GIT_CONFIG_NOSYSTEM": "1",
        "POSTMAN_BIN": postman,
        "PANEPALS_CONFIG": "" if args.builtin else str(config),
        "POSTMAN_BUILTIN_POLICY": "",
        "POSTMAN_SMOKE_CASE": "recursive-team",
        "POSTMAN_TEAM_DIRECTORY": "1" if len(active) > 1 else "0",
        "POSTMAN_TEAM_APPROVAL": "rejected" if case == "declined" else "approved",
    }
    env.pop("TMUX", None)
    env.pop("TMUX_PANE", None)
    config_args = [] if args.builtin else ["--config", str(config)]
    if args.builtin:
        resources = subprocess.check_output([postman, "resources"], env=env, text=True, timeout=10).strip()
        env["POSTMAN_BUILTIN_POLICY"] = str(pathlib.Path(resources) / "config/panepals.md")
    panes, commands, nonces, roots = {}, {}, {}, {}
    report = {
        "case": case,
        "result": "failed",
        "root": str(root),
        "parents": parents,
        "actors": "fixed deterministic decisions in real terminal editors",
        "human_trial": False,
        "configuration": "builtin" if args.builtin else "explicit",
        "entry": "launch-" + args.launch if args.launch else "existing-consoles",
        "role_policy_execution": "fixed actors prove terminal/mail mechanics; not autonomous compliance",
        "milestones": [],
    }

    def mark(label):
        report["milestones"].append({
            "event": label,
            "elapsed_seconds": round(time.monotonic() - started, 3),
            "at": datetime.now(timezone.utc).isoformat(),
        })

    def tmux(*values):
        return subprocess.check_output(
            ["tmux", "-S", socket, *values], env=env, text=True, timeout=5
        ).strip()

    deadline_started = time.monotonic()
    deadline = deadline_started + args.timeout

    def scope_progress():
        # Terminal notices submitted and completed (the same counts that
        # actors_finished compares) and archived claims, per scope.
        rows = []
        for session in active:
            submitted = completed = 0
            for path in sorted((evidence / session).glob("*.input.jsonl")):
                actions = path.with_name(
                    path.name.replace(".input.jsonl", ".actions.jsonl")
                )
                submitted += sum(
                    json.loads(line)["text"].count(
                        "You've got mail. Run `panepals pop`"
                    )
                    for line in path.read_text().splitlines()
                )
                if actions.exists():
                    completed += len(actions.read_text().splitlines())
            claims = len(list((evidence / session).glob("*.claim.*.json")))
            rows.append(
                f"{session} pending {max(submitted - completed, 0)} "
                f"(submitted {submitted}, completed {completed}), claims {claims}"
            )
        return "; ".join(rows)

    def stall_detail(missing):
        # Explain where a timed-out case stood. Every part that reads evidence
        # files is best effort: a half-written evidence file must never replace
        # the timeout itself.
        parts = [
            f"elapsed {time.monotonic() - deadline_started:.1f} s "
            f"of the {args.timeout} s case deadline"
        ]
        if missing is not None:
            try:
                ids = missing()
                parts.append("missing root ids: " + (", ".join(ids) or "none"))
            except Exception as error:  # noqa: BLE001
                parts.append("missing root ids unavailable: " + type(error).__name__)
        recent = report["milestones"][-3:]
        parts.append(
            "last milestones: "
            + (", ".join(f"{m['event']}={m['elapsed_seconds']}" for m in recent) or "none")
        )
        try:
            parts.append("scopes: " + scope_progress())
        except Exception as error:  # noqa: BLE001
            parts.append("scopes unavailable: " + type(error).__name__)
        return " (" + "; ".join(parts) + ")"

    def wait_for(label, condition, missing=None):
        while not condition():
            errors = list(evidence.glob("*/*.error.txt"))
            if errors:
                raise RuntimeError(errors[0].read_text())
            if time.monotonic() >= deadline:
                raise RuntimeError("timed out: " + label + stall_detail(missing))
            time.sleep(0.05)

    def caller_env(session, role):
        return {**env, "TMUX": socket + ",0,0", "TMUX_PANE": panes[(session, role)]}

    def send_initial(root_id, goal):
        body = {
            "kind": "task",
            "root_id": root_id,
            "goal": goal,
            "goal_sha256": digest(goal),
        }
        result = subprocess.run(
            [postman, "send-heredoc", *config_args, "--to", "coordinator"],
            check=False,
            input=json.dumps(body),
            text=True,
            capture_output=True,
            env=caller_env("team-root", "messenger"),
            cwd=roots["team-root"],
            timeout=20,
        )
        output = json.loads(result.stdout)
        if result.returncode or not output["success"]:
            raise RuntimeError(
                "root initial send failed: " + result.stdout + result.stderr
            )
        matches = []
        for path in workspace_files(
            root / "state" / "panepals", "agents/messenger/sent/*.md"
        ):
            msg = read_archive(path)
            try:
                value = json.loads(msg["body"])
            except ValueError:
                continue
            if value == body:
                matches.append(msg)
        if len(matches) != 1:
            raise RuntimeError("initial request lost its exact identity")
        return matches[0]

    def outcomes():
        path = evidence / "team-root/messenger.state.json"
        return json.loads(path.read_text()).get("outcomes", {}) if path.exists() else {}

    def scope_indexes():
        result = {}
        for session in active:
            path = evidence / session / "coordinator.state.json"
            if path.exists():
                item = json.loads(path.read_text())
                if item.get("index"):
                    result[session] = item["index"]
        return result

    def actors_finished():
        for path in evidence.glob("*/*.input.jsonl"):
            actions = path.with_name(
                path.name.replace(".input.jsonl", ".actions.jsonl")
            )
            progress = path.with_name(
                path.name.replace(".input.jsonl", ".terminal-progress.json")
            )
            if not actions.exists() or not progress.exists():
                return False
            try:
                inputs = [json.loads(line) for line in path.read_text().splitlines()]
                submitted = sum(item["text"].count("You've got mail. Run `panepals pop`") for item in inputs)
                completed = len(actions.read_text().splitlines())
                current = json.loads(progress.read_text())
            except json.JSONDecodeError:
                return False
            # Several complete hints can share one submitted terminal buffer.
            # Require every submitted notice action and actual helper-process exit.
            if submitted != completed or current["submitted"] != current["completed"]:
                return False
        return True

    def verify_flow(root_id, goal, request):
        outcome = outcomes()[root_id]
        body, msg = outcome["body"], outcome["message"]
        expected = "blocked" if case == "declined" else "done"
        if (
            body["status"] != expected
            or body["goal"] != goal
            or body["goal_sha256"] != digest(goal)
        ):
            raise RuntimeError("false completion or original goal changed")
        if not any(
            ref["message_id"] == request["id"] for ref in msg.get("replies", [])
        ):
            raise RuntimeError("root result answered another parallel request")
        for session, index in scope_indexes().items():
            data = pathlib.Path(index).read_text()
            task = json.loads(data.split("```json\n", 1)[1].split("\n```", 1)[0])[
                "tasks"
            ][root_id]
            if (
                task["goal"] != goal
                or task["goal_sha256"] != digest(goal)
                or task["status"] != expected
            ):
                raise RuntimeError(
                    "child scope lost its original task or returned false DONE: "
                    + session
                )
        markers = list((home / "scopes").rglob("executed-" + root_id))
        if expected == "done" and (
            not markers or any(path.read_text() != "once" for path in markers)
        ):
            raise RuntimeError("leaf work did not execute exactly once")
        if expected == "blocked" and markers:
            raise RuntimeError("a refused/missing task executed")
        return {
            "root_id": root_id,
            "request_id": request["id"],
            "result_id": msg["id"],
            "status": body["status"],
            "goal_sha256": digest(goal),
            "markers": len(markers),
        }

    try:
        if not args.builtin:
            config.write_text(compile_config(template.read_text(), json.loads(tree_file.read_text())))
        # A native session-ID gap must remain visible in the read-only overview.
        tmux(
            "-f",
            "/dev/null",
            "new-session",
            "-d",
            "-s",
            "numbering-gap",
            "-c",
            str(home),
            "exec sleep 3600",
        )
        for session in active:
            parent = parents[session]
            work = roots[parent] / session if parent is not None else home / "scopes" / session
            work.mkdir(parents=True)
            roots[session] = work
            subprocess.run(
                ["git", "init", "-q", "-b", "fixture"], cwd=work, env=env, check=True
            )
            subprocess.run(
                [
                    "git",
                    "-c",
                    "core.hooksPath=/dev/null",
                    "-c",
                    "user.name=fixture",
                    "-c",
                    "user.email=fixture@example.invalid",
                    "-c",
                    "commit.gpgsign=false",
                    "commit",
                    "-q",
                    "--allow-empty",
                    "-m",
                    "fixture",
                ],
                cwd=work,
                env=env,
                check=True,
            )
            role_evidence = evidence / session
            role_evidence.mkdir()
            if args.launch:
                # Stub only model decisions/client execution. Production launch
                # owns native panes/titles/env; submitted terminal input still
                # drives every POP/read/reply through the shared actor.
                fixture_bin = root / "launcher-bin"
                fixture_bin.mkdir(mode=0o700)
                role_setup = {
                    "POSTMAN_TEAM_SESSION": session,
                    "POSTMAN_SMOKE_EVIDENCE": str(role_evidence),
                }
                stub = fixture_bin / "codex"
                stub.write_text(
                    "#!" + sys.executable + "\n"
                    + "import os, subprocess, uuid\n"
                    + "os.environ.update(" + repr(role_setup) + ")\n"
                    + "role = subprocess.check_output(["
                    + repr(shutil.which("tmux"))
                    + ", '-S', " + repr(socket)
                    + ", 'display-message', '-p', '-t', os.environ['TMUX_PANE'], '#{pane_title}'], text=True).strip()\n"
                    + "os.environ['POSTMAN_SMOKE_ROLE'] = role\n"
                    + "os.environ['POSTMAN_SMOKE_CONVERSATION'] = uuid.uuid4().hex\n"
                    + "os.execv(" + repr(sys.executable) + ", ["
                    + repr(sys.executable) + ", " + repr(str(terminal))
                    + ", uuid.uuid4().hex, 'plain'])\n"
                )
                stub.chmod(0o700)
                (fixture_bin / "claude").symlink_to(stub.name)
                # Avoid host login files resetting PATH to real installed AIs.
                shell = fixture_bin / "bash"
                shell.write_text("#!/bin/sh\ncase \"$1\" in -lic) shift; set -- -ic \"$@\" ;; -il) shift; set -- -i \"$@\" ;; esac\nexport PATH="
                                 + shlex.quote(str(fixture_bin) + os.pathsep + env["PATH"])
                                 + "\nexec " + shlex.quote(env["SHELL"])
                                 + " --noprofile --norc \"$@\"\n")
                shell.chmod(0o700)
                tmux("set-option", "-g", "default-shell", str(shell))
                tmux("set-environment", "-g", "PANEPALS_CONFIG", "/stale/server/panepals.md")
                tmux("set-environment", "-g", "XDG_CONFIG_HOME", "/stale/server/xdg")
                launched = subprocess.run(
                    [postman, "launch-agents", args.launch, "--socket", socket,
                     "--cwd", str(work), "--session", session], env=env,
                    text=True, capture_output=True, timeout=40,
                )
                launch_output = json.loads(launched.stdout)
                if launched.returncode or not launch_output["success"]:
                    raise RuntimeError("builtin preset launch failed: " + launched.stdout + launched.stderr)
                report["launch"] = launch_output["launch"]
                for item in launch_output["launch"]["panes"]:
                    role, pane = item["role"], item["pane"]
                    panes[(session, role)] = pane
                    tmux("resize-window", "-t", pane, "-x", "240", "-y", "60")
                    wait_for("preset console startup " + role,
                             lambda p=role_evidence / (role + ".ready.json"): p.exists())
                continue
            for index, role in enumerate(roles):
                nonce = uuid.uuid4().hex
                nonces[(session, role)] = nonce
                extra = {
                    "POSTMAN_TEAM_SESSION": session,
                    "POSTMAN_SMOKE_ROLE": role,
                    "POSTMAN_SMOKE_EVIDENCE": str(role_evidence),
                    "POSTMAN_SMOKE_CONVERSATION": uuid.uuid4().hex,
                }
                cmd = [
                    "env",
                    *(key + "=" + value for key, value in extra.items()),
                    sys.executable,
                    str(terminal),
                    nonce,
                    "plain" if case == "root" else "bracketed",
                ]
                command = "exec " + shlex.join(cmd)
                commands[(session, role)] = command
                if index == 0:
                    pane = tmux(
                        "-f",
                        "/dev/null",
                        "new-session",
                        "-d",
                        "-s",
                        session,
                        "-c",
                        str(work),
                        "-P",
                        "-F",
                        "#{pane_id}",
                        command,
                    )
                    tmux("set-option", "-t", session, "default-shell", env["SHELL"])
                else:
                    pane = tmux(
                        "new-window",
                        "-d",
                        "-t",
                        session,
                        "-c",
                        str(work),
                        "-P",
                        "-F",
                        "#{pane_id}",
                        command,
                    )
                tmux("select-pane", "-t", pane, "-T", role)
                panes[(session, role)] = pane
                tmux("resize-window", "-t", pane, "-x", "240", "-y", "60")
                wait_for(
                    "direct console startup " + session + "/" + role,
                    lambda p=role_evidence / (role + ".ready.json"): p.exists(),
                )

        tmux("kill-session", "-t", "numbering-gap")
        native = tmux("display-message", "-p", "-t", "team-root:", "#{session_id}")
        label = "[" + native[1:] + "]"
        state = pathlib.Path(env["XDG_STATE_HOME"]) / "panepals"
        existed = state.exists()
        status_env = {**env, "TMUX": socket + ",0,0"}
        cold = subprocess.run([postman, "get-status-oneline"], env=status_env,
                              text=True, capture_output=True, timeout=5)
        if not existed and (cold.returncode == 0 or cold.stdout != "?\n" or state.exists()):
            raise RuntimeError("cold cached reader hid unavailable state or initialized storage")
        # Collection is explicit: operator reads never manufacture a refresh.
        native_format = "#{session_id}\t#{window_id}\t#{window_index}\t#{window_name}\t#{window_layout}\t#{pane_id}\t#{pane_pid}\t#{pane_title}\t#{pane_current_path}\t#{pane_dead}\t#{window_linked}\t#{pane_top}\t#{pane_left}"
        report["operator_native_before"] = tmux("list-panes", "-a", "-F", native_format).splitlines()
        refreshed = subprocess.run([postman, "refresh-status"], env=status_env,
                                   text=True, capture_output=True, timeout=5)
        report["operator_native_after"] = tmux("list-panes", "-a", "-F", native_format).splitlines()
        outcome = json.loads(refreshed.stdout)
        if outcome["status"] not in {"updated", "partial"}:
            raise RuntimeError("initial explicit refresh failed: " + refreshed.stderr)
        overview = subprocess.run(
            [postman, "get-status-oneline", *config_args],
            env=status_env, text=True, capture_output=True, check=True, timeout=5,
        )
        if label == "[0]" or not overview.stdout.startswith(label):
            raise RuntimeError("PanePals overview lost its native session ID")
        if not existed and (
            any(char not in "[]0123456789?: \n" for char in overview.stdout)
            or any(path.name != "%status" for path in state.iterdir())
        ):
            raise RuntimeError("operator collection invented healthy mail or agent registration")
        report["operator_session_label"] = label
        if args.builtin and (config.exists() or catalog.exists()):
            raise RuntimeError("builtin fixture unexpectedly installed config or Skills")

        # Initial negative sends exercise the actual parser/route admission.
        # The controller never supplies a recipient POP, read, reply or decision.
        probes = [("team-root", "builder", "review-peer")]
        if case == "missing":
            probes += [("team-root", "messenger", "team-missing:messenger")]
        if len(active) > 2:
            probes += [("team-root", "messenger", active[2] + ":messenger")]
        if "team-b1" in active:
            probes += [("team-a1", "messenger", "team-b1:messenger")]
        report["route_probes"] = []
        for session, role, target in probes:
            result = subprocess.run(
                [postman, "send-heredoc", *config_args, "--to", target],
                check=False,
                input="must be denied",
                env=caller_env(session, role),
                cwd=roots[session],
                capture_output=True,
                text=True,
                timeout=20,
            )
            output = json.loads(result.stdout)
            if result.returncode == 0 or output["success"]:
                raise RuntimeError("unauthorized local/non-adjacent route was accepted")
            report["route_probes"].append(
                {
                    "session": session,
                    "role": role,
                    "to": target,
                    "reason": output.get("reason"),
                }
            )

        count = 2 if case == "branch" else 1
        goals = {
            uuid.uuid4().hex: {
                "objective": "Preserve this original goal through each owned team scope",
                "case": case,
                "constraints": [
                    "no production writes",
                    "no model APIs",
                    "exact request/reply correlation",
                ],
                "acceptance": [
                    "leaf command decided by local approver",
                    "review-lead/review-peer route",
                    "child evidence retained",
                ],
            }
            for _ in range(count)
        }
        with concurrent.futures.ThreadPoolExecutor(max_workers=count) as pool:
            requests = dict(
                zip(goals, pool.map(lambda item: send_initial(*item), goals.items()))
            )
        mark("initial_requests_sent")
        wait_for(
            "root outcomes",
            lambda: all(root_id in outcomes() for root_id in goals),
            missing=lambda: [root_id for root_id in goals if root_id not in outcomes()],
        )
        mark("first_root_results")
        report["flows"] = [
            verify_flow(root_id, goal, requests[root_id])
            for root_id, goal in goals.items()
        ]
        indexes_before = scope_indexes()

        if case == "chain":
            # Respawn a completed child scope with the same durable mail/index.
            wait_for("terminal tools complete before planned restart", actors_finished)
            mark("restart_started")
            leaf = active[-1]
            for role in ["messenger", "coordinator", "builder"]:
                ready = evidence / leaf / (role + ".ready.json")
                ready.unlink()
                tmux(
                    "respawn-pane",
                    "-k",
                    "-t",
                    panes[(leaf, role)],
                    "-c",
                    str(roots[leaf]),
                    commands[(leaf, role)],
                )
                wait_for("restarted role", lambda p=ready: p.exists())
            mark("restart_roles_ready")
            root_id = uuid.uuid4().hex
            goal = {
                "objective": "Fresh work after restart must ignore an old exact reply",
                "inject_late": True,
                "constraints": ["reuse the fixture scope evidence", "no command replay"],
            }
            request = send_initial(root_id, goal)
            mark("fresh_request_sent")
            wait_for(
                "fresh post-restart outcome",
                lambda: root_id in outcomes(),
                missing=lambda: [] if root_id in outcomes() else [root_id],
            )
            mark("fresh_root_result")
            report["flows"].append(verify_flow(root_id, goal, request))
            if scope_indexes() != indexes_before:
                raise RuntimeError("restart replaced a canonical index")
            worker_state = json.loads(
                (evidence / leaf / "builder.state.json").read_text()
            )
            if not worker_state.get("late_replies"):
                raise RuntimeError("late-response control was not exercised")
            report["restart_reused_fixture_artifacts"] = True

        policies = {}
        claims = []
        wait_for("all submitted terminal actions completed", actors_finished)
        for path in evidence.glob("*/*.claim.*.json"):
            value = json.loads(path.read_text())
            policies.setdefault(value["role"], set()).add(value["policy_sha256"])
        if any(len(values) != 1 for values in policies.values()):
            raise RuntimeError("archived recipient policy changed with depth")
        for path in evidence.glob("*/*.claim.*.json"):
            proof = json.loads(path.read_text())
            if (
                hashlib.sha256(pathlib.Path(proof["archive"]).read_bytes()).hexdigest()
                != proof["sha256"]
            ):
                raise RuntimeError("full archived body was not retained")
            claims.append(
                {
                    "session": proof["session"],
                    "role": proof["role"],
                    "id": proof["message"]["id"],
                    "sha256": proof["sha256"],
                }
            )
        report.update(
            result="pass",
            claimed_full_archives=claims,
            scope_indexes=indexes_before,
            max_depth=max(sum(1 for _ in ancestors(name, parents)) for name in parents),
            role_policy_equal_across_depth=True,
            false_completions=0,
        )
    except Exception as error:  # noqa: BLE001 - retain failure evidence before private-server teardown
        report["error"] = str(error)
        mark("failure")
    finally:
        if report["result"] != "pass":
            report["hop_events"] = []
            report["hop_trace_errors"] = []
            for path in sorted(evidence.glob("*/*.actions.jsonl")):
                try:
                    lines = path.read_text().splitlines()
                except (OSError, UnicodeError) as error:
                    report["hop_trace_errors"].append({
                        "path": str(path.relative_to(evidence)), "error": str(error),
                    })
                    continue
                for number, line in enumerate(lines, 1):
                    try:
                        item = json.loads(line)
                        message_id = item["hint"]
                        if not isinstance(message_id, str):
                            raise ValueError("hint must be a message ID string")
                        match = re.fullmatch(r"m-(\d{8}T\d{6}\.\d+Z)-[A-Za-z0-9]+", message_id)
                        report["hop_events"].append({
                            "session": path.parent.name,
                            "role": path.name.removesuffix(".actions.jsonl"),
                            "message_id": message_id,
                            "message_created_at": match.group(1) if match else None,
                            "terminal_action_completed_at": item.get("completed_at"),
                        })
                    except (ValueError, KeyError, TypeError) as error:
                        report["hop_trace_errors"].append({
                            "path": str(path.relative_to(evidence)),
                            "line": number,
                            "error": str(error),
                        })
            report["errors"] = {
                str(p.relative_to(evidence)): p.read_text()
                for p in evidence.glob("*/*.error.txt")
            }
            report["screens"] = {}
            for key, pane in panes.items():
                try:
                    report["screens"]["/".join(key)] = tmux(
                        "capture-pane", "-p", "-t", pane
                    )[-2500:]
                except subprocess.SubprocessError:
                    pass
        subprocess.run(
            ["tmux", "-S", socket, "kill-server"],
            check=False,
            env=env,
            capture_output=True,
            timeout=5,
        )
        (root / "report.json").write_text(json.dumps(report, indent=2))
    if report["result"] != "pass":
        # Nix discards failed derivation outputs, so retain the report in its
        # --print-build-logs stream as well as the isolated private directory.
        print(json.dumps({"failure_report": report}), flush=True)
    print(
        json.dumps(
            {
                "case": case,
                "result": report["result"],
                "error": report.get("error"),
                # Timing is logged for passing cases too, so a case that nears
                # the deadline is visible before it becomes a timeout.
                "elapsed_seconds": round(time.monotonic() - started, 1),
                "deadline_seconds": args.timeout,
                "milestones": {
                    item["event"]: item["elapsed_seconds"]
                    for item in report["milestones"]
                },
                "report": str(root / "report.json"),
            }
        ),
        flush=True,
    )
    return report


def ancestors(name, parents):
    while name is not None:
        yield name
        name = parents[name]


cases = (
    ["root", "chain", "branch", "declined", "missing"]
    if args.case == "all"
    else [args.case]
)
reports = []
for case in cases:
    reports.append(run_case(case))
    if reports[-1]["result"] != "pass":
        break
result = {
    "result": "pass" if all(r["result"] == "pass" for r in reports) else "failed",
    "cases": reports,
}
if args.output:
    args.output.write_text(json.dumps(result, indent=2))
raise SystemExit(0 if result["result"] == "pass" else 1)
