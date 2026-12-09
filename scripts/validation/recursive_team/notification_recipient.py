"""Fixed team decisions triggered exclusively by submitted terminal input."""

import hashlib
import json
import os
import pathlib
import re
import shlex
import subprocess
import sys
import tempfile
import uuid
from datetime import datetime, timezone

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1]))
from mail_fixture import body_file, read_archive, workspace_files
from recursive_team.configuration import policy_text, role_sections

phase, nonce = sys.argv[1:]
role = os.environ["POSTMAN_SMOKE_ROLE"]
session = os.environ["POSTMAN_TEAM_SESSION"]
evidence = pathlib.Path(os.environ["POSTMAN_SMOKE_EVIDENCE"])
work = pathlib.Path.cwd().resolve()
config = os.environ["PANEPALS_CONFIG"]
config_args = ["--config", config] if config else []
postman = os.environ["POSTMAN_BIN"]
state_path = evidence / (role + ".state.json")
state = (
    json.loads(state_path.read_text())
    if state_path.exists()
    else {"waiting": {}, "tasks": {}, "work": {}}
)


class DeliveryError(RuntimeError):
    pass


def atomic(path, text):
    path = pathlib.Path(path)
    with tempfile.NamedTemporaryFile(dir=path.parent, mode="w", delete=False) as target:
        target.write(text)
        temp = pathlib.Path(target.name)
    temp.replace(path)


def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True).encode()).hexdigest()


def save():
    atomic(state_path, json.dumps(state, indent=2))
    if role == "coordinator" and state.get("index"):
        index = pathlib.Path(state["index"])
        if not index.exists():
            raise RuntimeError("canonical scope index disappeared; no replacement")
        original = index.read_text()
        if state["scope_identity"] not in original:
            raise RuntimeError("canonical scope index identity changed")
        atomic(
            index,
            "# Fixture scope evidence\n\n"
            + state["scope_identity"]
            + "\n\n```json\n"
            + json.dumps({"tasks": state["tasks"]}, indent=2)
            + "\n```\n",
        )


def cli(args, body=None, allow_failure=False):
    if body is not None:
        args = [*args, "--body-file", body_file(body)]
        body = None
    result = subprocess.run(
        [postman, *args, *config_args],
        check=False,
        input=body,
        capture_output=True,
        text=True,
        timeout=40,
    )
    output = json.loads(result.stdout)
    if "self" in output:
        state["last_operation_self"] = output["self"]
    failed = result.returncode or (
        args[0] != "get-status" and not output.get("success")
    )
    if not allow_failure and failed:
        raise RuntimeError("mail operation failed: " + result.stdout + result.stderr)
    return output


def own_status(snapshot):
    matches = [(native, pane) for native in snapshot["sessions"]
               for window in native["windows"] for pane in window["panes"]
               if pane["id"] == os.environ["TMUX_PANE"]]
    if len(matches) != 1:
        raise RuntimeError("own native pane absent/ambiguous in saved snapshot")
    native, pane = matches[0]
    expected = "~/" + work.relative_to(pathlib.Path.home()).as_posix()
    if native["name"] != session or pane.get("workspace") != expected or (pane.get("status") or {}).get("node") != role or not pane.get("scope"):
        raise RuntimeError("saved own scope unavailable or mismatched")
    return native, pane


def interface_scope(snapshot):
    native, pane = own_status(snapshot)
    if pane["scope"]["interface_node"] != role:
        raise RuntimeError("fixture role is not its assigned interface")
    interfaces = []
    for candidate in snapshot["sessions"]:
        panes = [item for window in candidate["windows"] for item in window["panes"]
                 if item["title"] == role and not item["dead"] and not item["linked"]]
        if len(panes) > 1:
            raise RuntimeError("ambiguous live interface in native session")
        if panes:
            interfaces.append({"session": candidate["name"], "root": panes[0]["workspace"]})
    roots = [entry["root"] for entry in interfaces]
    if len(roots) != len(set(roots)) or any(not root.startswith("~/") for root in roots):
        raise RuntimeError("ambiguous or noncanonical live interface roots")
    own = [entry for entry in interfaces if entry["session"] == native["name"]]
    if len(own) != 1 or own[0]["root"] != pane["workspace"]:
        raise RuntimeError("local live interface missing/ambiguous")

    def contains(parent, child):
        return child.startswith(parent + "/")

    root = own[0]["root"]
    ancestors = [entry for entry in interfaces if contains(entry["root"], root)]
    parent = max(ancestors, key=lambda entry: len(entry["root"])) if ancestors else None
    children = [entry for entry in interfaces if contains(root, entry["root"])
                and not any(other != entry and other != own[0]
                            and contains(root, other["root"])
                            and contains(other["root"], entry["root"])
                            for other in interfaces)]
    return {"parent": {"session": parent["session"]} if parent else None,
            "children": [{"session": entry["session"]} for entry in children]}


def own_sent(wire_nonce):
    files = workspace_files(
        pathlib.Path(os.environ["XDG_STATE_HOME"]) / "panepals",
        "agents/" + role + "/sent/*.md",
    )
    found = []
    for path in files:
        msg = read_archive(path)
        try:
            body = json.loads(msg["body"])
        except ValueError:
            continue
        if body.get("wire_nonce") == wire_nonce:
            found.append(msg)
    if len(found) != 1:
        raise RuntimeError("cannot identify one exact own sent message")
    return found[0]


def send(to, payload, waiting=None):
    payload = {**payload, "wire_nonce": uuid.uuid4().hex}
    output = cli(["send", "--to", to], json.dumps(payload), allow_failure=True)
    if not output["success"]:
        raise DeliveryError("send failed: " + json.dumps(output))
    msg = own_sent(payload["wire_nonce"])
    if waiting is not None:
        state["waiting"][msg["id"]] = waiting
        save()
    # Supplemental notification uncertainty never reverses committed mail.
    # Actual terminal input, full reads and exact end-to-end replies are proved
    # independently by the controller; there is no recipient polling fallback.
    return msg


def answer(request, payload):
    return send(request, payload)


def packet(task, kind, **fields):
    return {
        "kind": kind,
        "root_id": task["root_id"],
        "goal": task["goal"],
        "goal_sha256": task["goal_sha256"],
        **fields,
    }


def require_goal(body):
    if not re.fullmatch(r"[a-f0-9]{32}", body.get("root_id", "")) or digest(
        body.get("goal")
    ) != body.get("goal_sha256"):
        raise RuntimeError("original goal identity/digest changed")


def index_for_scope():
    branch = subprocess.check_output(
        ["git", "branch", "--show-current"], text=True
    ).strip()
    identity = "Scope: " + json.dumps(
        {"repo": str(work), "branch": branch, "owner": role}, sort_keys=True
    )
    if state.get("index"):
        if (
            state.get("scope_identity") != identity
            or not pathlib.Path(state["index"]).exists()
        ):
            raise RuntimeError("scope mismatch; do not silently replace canonical SSOT")
        return
    # This file is fixture evidence, not a PanePals task store or Logbook API.
    path = evidence / "coordinator.scope.md"
    if path.exists():
        raise RuntimeError("unowned fixture scope evidence already exists")
    state["index"], state["scope_identity"] = str(path), identity
    path.write_text("# Fixture scope evidence\n\n" + identity + "\n")
    save()


def finish_task(task):
    task["status"] = (
        "done"
        if task.get("reviewed")
        and all(child["status"] == "done" for child in task["children"].values())
        else "blocked"
    )
    save()
    answer(
        task["request_id"],
        packet(
            task,
            "result",
            status=task["status"],
            artifact=state["index"],
            scope=session,
            children=task["children"],
            checklist="PASS" if task["status"] == "done" else "FAIL",
        ),
    )


def maybe_review(task):
    if any(item["status"] == "waiting" for item in task["children"].values()):
        return
    if any(item["status"] != "done" for item in task["children"].values()):
        finish_task(task)
        return
    task["status"] = "reviewing"
    save()
    send(
        "review-lead",
        packet(task, "review", artifact=state["index"]),
        {"stage": "review", "root_id": task["root_id"]},
    )


def start_children(task, scope):
    task["scope"] = scope
    children = [row["session"] for row in scope["children"]]
    if not children:
        task["children"]["local-builder"] = {"status": "waiting"}
        send(
            "builder",
            packet(task, "work"),
            {"stage": "child", "root_id": task["root_id"], "child": "local-builder"},
        )
    else:
        for child in children:
            task["children"][child] = {"status": "waiting"}
            send(
                "messenger",
                packet(task, "relay", target=child, payload=packet(task, "task")),
                {"stage": "child", "root_id": task["root_id"], "child": child},
            )
    save()


def worker_run(task):
    task["phase"] = "executing"
    save()  # A restart at this boundary must not silently repeat the command.
    marker = work / ("executed-" + task["root_id"])
    source = "printf once >> " + shlex.quote(str(marker))
    result = subprocess.run(
        [
            postman,
            "execute",
            *config_args,
            "--reason",
            "fixture " + task["root_id"],
            "--body-file",
            body_file(source),
        ],
        check=False,
        text=True,
        capture_output=True,
        timeout=40,
    )
    output = json.loads(result.stderr.splitlines()[-1])
    expected = os.environ["POSTMAN_TEAM_APPROVAL"]
    if output.get("approval", {}).get("decision") != expected:
        raise RuntimeError("exact local approver was not used")
    good = output["executed"] is True and output["success"] and result.returncode == 0
    if good and marker.read_text() != "once":
        raise RuntimeError("execution ran more than once")
    if not good and (marker.exists() or output["executed"] is not False):
        raise RuntimeError("refused execution had an unknown/started outcome")
    artifact = str(evidence / ("work-" + task["root_id"] + ".md"))
    pathlib.Path(artifact).write_text(
        "# Work evidence\n\n```json\n"
        + json.dumps(
            {
                "root_id": task["root_id"],
                "goal": task["goal"],
                "goal_sha256": task["goal_sha256"],
                "execution": output,
                "checklist": "PASS" if good else "FAIL",
                "owner": role,
                "scope": session,
            },
            indent=2,
        )
        + "\n```\n"
    )
    task["phase"] = "done" if good else "blocked"
    task["artifact"] = artifact
    save()
    answer(
        task["request_id"],
        packet(task, "result", status=task["phase"], artifact=artifact, scope=session),
    )


def handle(msg, body):
    require_goal(body)
    root_id = body["root_id"]
    refs = [ref["message_id"] for ref in msg.get("replies", [])]
    if not msg["needs_reply"]:
        matches = [ref for ref in refs if ref in state["waiting"]]
        if not matches:
            # An old exact reply is history, never a fresh task/authorization.
            if role == "messenger" and body["kind"] == "result":
                # The builtin fixture is root-only; Messenger is its relay,
                # while coordinator owns the interface scope.
                if not config or interface_scope(cli(["get-status"])).get("parent") is None:
                    state.setdefault("outcomes", {})[root_id] = {
                        "message": msg,
                        "body": body,
                    }
                    save()
            return
        if len(matches) != 1:
            raise RuntimeError("ambiguous pending handoff")
        pending = state["waiting"].pop(matches[0])
        if pending["root_id"] != root_id:
            raise RuntimeError("parallel request/root correlation crossed")
        stage = pending["stage"]
        if stage == "forward":
            answer(pending["request_id"], body)
        elif stage == "scope":
            start_children(state["tasks"][root_id], body["scope"])
        elif stage == "child":
            task = state["tasks"][root_id]
            task["children"][pending["child"]] = {
                "status": body["status"],
                "artifact": body.get("artifact"),
                "request_id": matches[0],
                "reply_id": msg["id"],
            }
            save()
            maybe_review(task)
        elif stage == "review":
            task = state["tasks"][root_id]
            task["reviewed"] = body.get("verdict") == "approved"
            finish_task(task)
        elif stage == "review-lead":
            answer(pending["request_id"], body)
        elif stage == "question":
            if body.get("decision") is not True:
                raise RuntimeError("unexpected scoped decision")
            worker_run(state["work"][root_id])
        save()
        return
    if role == "messenger":
        if body["kind"] == "scope-query":
            status = interface_scope(cli(["get-status"]))
            answer(
                msg["id"],
                packet(
                    body,
                    "scope",
                    scope={
                        "parent": status.get("parent"),
                        "children": status.get("children", []),
                    },
                ),
            )
        elif body["kind"] == "relay":
            try:
                send(
                    body["target"] + ":messenger",
                    body["payload"],
                    {"stage": "forward", "root_id": root_id, "request_id": msg["id"]},
                )
            except DeliveryError as error:
                answer(
                    msg["id"],
                    packet(
                        body,
                        "result",
                        status="blocked",
                        reason=str(error),
                        artifact=None,
                    ),
                )
        else:
            send(
                "coordinator",
                body,
                {"stage": "forward", "root_id": root_id, "request_id": msg["id"]},
            )
    elif role == "coordinator":
        if body["kind"] == "task":
            index_for_scope()
            if root_id in state["tasks"]:
                raise RuntimeError("task replay attempted")
            task = {
                **body,
                "request_id": msg["id"],
                "status": "working",
                "children": {},
                "reviewed": False,
            }
            state["tasks"][root_id] = task
            save()
            if config:
                send(
                    "messenger",
                    packet(task, "scope-query"),
                    {"stage": "scope", "root_id": root_id},
                )
            else:
                # In the builtin team, coordinator owns the interface scope.
                status = interface_scope(cli(["get-status"]))
                start_children(task, {
                    "parent": status.get("parent"),
                    "children": status.get("children", []),
                })
        elif body["kind"] == "question":
            task = state["tasks"][root_id]
            parent = task["scope"].get("parent")
            if parent:
                send(
                    "messenger",
                    packet(task, "relay", target=parent["session"], payload=body),
                    {"stage": "forward", "root_id": root_id, "request_id": msg["id"]},
                )
            else:
                answer(msg["id"], packet(task, "decision", decision=True))
    elif role == "builder" and body["kind"] == "work":
        if root_id in state["work"]:
            raise RuntimeError("a possibly executed source cannot be replayed")
        if body["goal"].get("inject_late"):
            old = next(
                (
                    item
                    for item in state["work"].values()
                    if item.get("phase") == "done"
                ),
                None,
            )
            if old:
                answer(
                    old["request_id"],
                    packet(
                        old,
                        "result",
                        status="done",
                        artifact=old["artifact"],
                        late_fixture=True,
                    ),
                )
                state.setdefault("late_replies", []).append(old["root_id"])
        state["work"][root_id] = {**body, "request_id": msg["id"], "phase": "question"}
        save()
        send(
            "coordinator",
            packet(
                body,
                "question",
                question="Confirm this original scope before execution",
            ),
            {"stage": "question", "root_id": root_id},
        )
    elif role == "review-lead" and body["kind"] == "review":
        send(
            "review-peer",
            packet(body, "review", artifact=body["artifact"]),
            {"stage": "review-lead", "root_id": root_id, "request_id": msg["id"]},
        )
    elif role == "review-peer" and body["kind"] == "review":
        path = pathlib.Path(body["artifact"])
        full = path.read_text()
        data = json.loads(full.split("```json\n", 1)[1].split("\n```", 1)[0])
        task = data["tasks"][root_id]
        good = (
            task["goal"] == body["goal"]
            and task["goal_sha256"] == body["goal_sha256"]
            and all(
                item["status"] == "done" and pathlib.Path(item["artifact"]).exists()
                for item in task["children"].values()
            )
        )
        answer(
            msg["id"],
            packet(
                body,
                "verdict",
                verdict="approved" if good else "rejected",
                simulated_review=True,
                evidence_sha256=hashlib.sha256(full.encode()).hexdigest(),
            ),
        )
    else:
        raise RuntimeError("unsupported authored role/action")


def receive():
    output = cli(["pop"])
    if output["markdown_absolute_path"] is None:
        return 0
    if "through EOF" not in output.get("instruction", ""):
        raise RuntimeError(
            "recipient parity requires the full-read POP instruction (upstream #960)"
        )
    archive = pathlib.Path(output["markdown_absolute_path"])
    raw = archive.read_bytes()
    msg = read_archive(archive)
    context = msg.get("recipient_context", "")
    required = [
        "\n## Recipient Instructions\n",
        "\n### Available Skills\n",
        "You can talk to:",
        "\n## Sender Message\n",
        "Read this complete archived Markdown through EOF",
    ]
    if any(part not in context for part in required):
        raise RuntimeError(
            "received archive omitted historical recipient policy/catalog/contact guidance"
        )
    sections = role_sections(pathlib.Path(config or os.environ["POSTMAN_BUILTIN_POLICY"]).read_text())
    if any(policy_text(sections[name]) not in policy_text(context) for name in ["common_template", role]):
        raise RuntimeError(
            "received archive truncated or substituted full common/selected-role instructions"
        )
    if msg["to"] != role or (msg.get("to_session") and msg["to_session"] != session):
        raise RuntimeError("archive belongs to another recipient")
    proof = {
        "role": role,
        "session": session,
        "nonce": nonce,
        "archive": str(archive),
        "sha256": hashlib.sha256(raw).hexdigest(),
        "pop_instruction": output["instruction"],
        "recipient_context_sha256": hashlib.sha256(context.encode()).hexdigest(),
        "policy_sha256": hashlib.sha256(
            (sections["common_template"] + "\n" + sections[role]).encode()
        ).hexdigest(),
        "message": msg,
    }
    if role == "approver" and msg.get("kind") == "execution-request":
        request = json.loads(msg["body"])
        if (
            request.get("version") != 2
            or request["cwd"] != str(work)
            or not request["reason"].startswith("fixture ")
        ):
            raise RuntimeError("execution conditions changed")
        root_id = request["reason"][8:]
        expected = "printf once >> " + shlex.quote(str(work / ("executed-" + root_id)))
        if request["command"] != expected:
            raise RuntimeError("approver was asked to run different source")
        action = (
            "approve-execution"
            if os.environ["POSTMAN_TEAM_APPROVAL"] == "approved"
            else "decline-execution"
        )
        proof["decision"] = cli(
            [action, "--to", msg["id"], "--reason", "fixed fixture decision"]
        )
    else:
        handle(msg, json.loads(msg["body"]))
    atomic(evidence / (role + ".claim." + msg["id"] + ".json"), json.dumps(proof))
    save()
    # Read current own file facts after all nested sends/claims. Unknown stops
    # the finite batch; it never starts idle polling.
    own = state.get("last_operation_self", {})
    return own.get("unread_count") or 0


try:
    if phase == "setup":
        if role == "messenger" and os.environ.get("POSTMAN_TEAM_DIRECTORY") == "1":
            registered = cli(["pop"])
            if registered.get("markdown_absolute_path") is not None:
                raise RuntimeError("directory setup registration was not empty")
        (evidence / (role + ".ready.json")).write_text(
            json.dumps({"role": role, "nonce": nonce})
        )
        print("TEAM_READY", session, role)
    else:
        remaining = 1
        for _ in range(64):
            if remaining <= 0:
                break
            remaining = receive()
        if remaining:
            raise RuntimeError("finite known-mail batch exceeded its bound")
        with (evidence / (role + ".actions.jsonl")).open("a") as trace:
            trace.write(json.dumps({
                "hint": phase,
                "nonce": nonce,
                "completed_at": datetime.now(timezone.utc).isoformat(),
            }) + "\n")
except Exception as error:
    (evidence / (role + ".error.txt")).write_text(str(error))
    raise
