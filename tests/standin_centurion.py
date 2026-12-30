"""A stand-in for Centurion, for the tests of forma extract: a `centurion`
program that lists and installs, and a daemon that keeps to the run contract
and the engine's daemon protocol. It runs no workflow: a test says what the run
does. No Centurion is needed and no model is called."""
import json
import os
from pathlib import Path
import socket
import struct
import threading

OPS = ["run.start_bundle", "run.list", "run.follow", "run.cancel", "bundle.list", "bundle.get", "daemon.hold", "daemon.release",
       "centurion.run.get", "centurion.gate.answer"]

# The centurion command: what it lists is in listing.json beside it, what it is asked is kept in commands.
CENTURION = r'''#!/usr/bin/env python3
import json, os, sys
here = os.path.dirname(os.path.abspath(__file__))
args = sys.argv[1:]
assert args[0] == "--database" and args[2] == "--json", args
with open(os.path.join(here, "commands"), "a") as f:
    f.write(json.dumps(args[3:]) + "\n")
if args[3:5] == ["workflow", "list"]:
    if not os.path.exists(os.path.join(here, "listing.json")):
        sys.stderr.write("error: unknown command: workflow\n")
        sys.exit(2)
    print(open(os.path.join(here, "listing.json")).read())
elif args[3:5] == ["workflow", "convert"]:
    # A Centurion that does not know the command answers with the help of `workflow`, and succeeds.
    old = os.path.exists(os.path.join(here, "old"))
    print("Usage: centurion workflow [OPTIONS] <command>" if old else "Usage: centurion workflow convert [OPTIONS] <folder>")
elif args[3:5] == ["grant", "list"]:
    # One without the list of folders and programs does not know the command.
    if any(os.path.exists(os.path.join(here, f)) for f in ("old", "no-list")):
        sys.stderr.write("error: unknown command: grant\n")
        sys.exit(2)
    print("Usage: centurion grant list [OPTIONS]")
elif args[3:5] == ["workflow", "install"]:
    print("[]")
else:
    sys.exit(2)
'''

# A daemon that does not start.
BROKEN_DAEMON = '#!/bin/sh\necho "error: the store is damaged" >&2\nexit 1\n'


def programs(folder, listed=None, old=False, no_list=False):
    """Write the stand-in programs into folder. `listed` is the workflow folder it lists; None is a Centurion without folders.
    An `old` one lists the folder and takes no manifest of the form the workflows are in. One with `no_list` takes them and
    has no list of folders and programs a run may be granted."""
    folder.mkdir(parents=True, exist_ok=True)
    (folder / "old").unlink(missing_ok=True)
    (folder / "no-list").unlink(missing_ok=True)
    if no_list:
        (folder / "no-list").write_text("")
    if old:
        (folder / "old").write_text("")
    for name, text in (("centurion", CENTURION), ("centuriond", BROKEN_DAEMON)):
        (folder / name).write_text(text)
        (folder / name).chmod(0o755)
    listing = folder / "listing.json"
    listing.unlink(missing_ok=True)
    if listed is not None:
        listing.write_text(json.dumps({"format": "centurion.workflows.v1", "workflows": [],
                                       "folders": [{"entry": "forma", "path": listed, "prefix": None, "problems": []}]}))
    return folder / "centurion"


class Daemon:
    """The daemon of one database, in threads of the test."""

    def __init__(self, database, ops=OPS):
        self.path = str(database) + ".sock"
        self.ops = ops
        self.lock = threading.Condition()
        self.runs = {}  # by id: {"input", "status", "gates", "events", "result", "error", "step"}
        self.requests = []  # every request's (op, args)
        self.answers = {}  # by request key: the args
        self.silent = set()  # ops that get no answer
        self.installed = []  # bundles of an earlier install: (name, definition, the folder it grants)
        self.lose_replies = 0  # to this many answers: they are taken and the connection drops
        self.connections = []
        self.server = None
        self.start()

    def start(self):
        Path(self.path).unlink(missing_ok=True)
        self.server = socket.socket(socket.AF_UNIX)
        self.server.bind(self.path)
        self.server.listen(16)
        threading.Thread(target=self.accept, args=(self.server,), daemon=True).start()

    def stop(self):
        """The daemon goes: no socket, and every connection drops."""
        with self.lock:
            Path(self.path).unlink(missing_ok=True)
            for each in [self.server, *self.connections]:
                try:
                    each.shutdown(socket.SHUT_RDWR)
                except OSError:
                    pass
                each.close()
            self.connections = []
            self.lock.notify_all()
        self.server.close()

    def drop(self):
        """Every connection drops; the daemon goes on."""
        with self.lock:
            for each in self.connections:
                try:
                    each.shutdown(socket.SHUT_RDWR)
                except OSError:
                    pass
            self.connections = []
            self.lock.notify_all()

    def accept(self, server):
        while True:
            try:
                conn, _ = server.accept()
            except OSError:
                return
            with self.lock:
                self.connections.append(conn)
            threading.Thread(target=self.serve, args=(conn,), daemon=True).start()

    def serve(self, conn):
        sending = threading.Lock()

        def send(frame):
            body = json.dumps(frame).encode()
            try:
                with sending:
                    conn.sendall(struct.pack(">I", len(body)) + body)
            except OSError:
                pass

        def receive():
            def exactly(n):
                data = b""
                while len(data) < n:
                    more = conn.recv(n - len(data))
                    if not more:
                        raise EOFError
                    data += more
                return data
            return json.loads(exactly(struct.unpack(">I", exactly(4))[0]))

        try:
            hello = receive()
            assert hello["type"] == "hello" and hello["protocols"] == [1] and hello["scope"] == "local", hello
            send({"type": "welcome", "protocol": 1, "principal": "local", "ops": self.ops})
            while True:
                request = receive()
                op, args, ident = request["op"], request["args"], request["id"]
                with self.lock:
                    self.requests.append((op, args))
                if op in self.silent:
                    continue
                if op == "run.follow":
                    threading.Thread(target=self.follow, args=(conn, send, ident, args), daemon=True).start()
                    continue
                if op == "centurion.gate.answer" and self.lose_replies:
                    with self.lock:
                        self.lose_replies -= 1
                        self.handle(op, args)
                    conn.shutdown(socket.SHUT_RDWR)
                    return
                with self.lock:
                    try:
                        send({"type": "response", "id": ident, "result": self.handle(op, args)})
                    except Refusal as refused:
                        code, reason = refused.args
                        send({"type": "response", "id": ident, "error": {
                            "code": code, "message": "refused: " + reason, "details": {"reason": reason}}})
        except (OSError, EOFError):
            pass
        finally:
            conn.close()

    def follow(self, conn, send, ident, args):
        after = args["after_sequence"]
        assert args["until_settled"] is False, args
        while True:
            with self.lock:
                if conn not in self.connections:
                    return
                for event in self.runs[args["run_id"]]["events"][after:]:
                    after = event["sequence"]
                    send({"type": "event", "id": ident, "data": event})
                self.lock.wait(0.2)

    def handle(self, op, args):
        if op in ("daemon.hold", "daemon.release"):
            return {"hold_id": "hold-1"}
        if op == "bundle.list":
            return {"bundles": [{"name": "forma/" + n, "version": 1, "definition_id": n + "-definition"}
                                for n in ("extract", "queue", "intake", "repair", "catch-up", "onboard")]
                    + [{"name": name, "version": n, "definition_id": definition}
                       for n, (name, definition, _) in enumerate(self.installed, 2)]}
        if op == "bundle.get":
            for n, (name, _, folder) in enumerate(self.installed, 2):
                if (name, n) == (args["name"], args["version"]):
                    return {"name": name, "version": args["version"], "manifest": {
                        "needs": [{"capability": "process.exec", "limits": {"worktree": folder}}]}}
            raise Refusal("not_found", "")
        if op == "run.list":
            return {"runs": [self.row(i) for i, r in self.runs.items() if r["status"] not in ("completed", "failed", "cancelled")],
                    "next": None}
        if op == "run.start_bundle":
            ident = "run-%d" % (len(self.runs) + 1)
            self.runs[ident] = {"bundle": args["bundle"].split("/")[1], "input": args["input"], "status": "running", "gates": [], "events": [], "result": None,
                                "error": None, "step": None}
            self.event(ident, "workflow.started")
            return {"run": self.row(ident)}
        if op == "run.cancel":
            self.end(args["run_id"], "cancelled")
            return {"run": self.row(args["run_id"]), "replayed": False, "achieved": False}
        if op == "centurion.run.get":
            run = self.runs.get(args["run_id"])
            if run is None:
                raise Refusal("not_found", "")
            ended = run["status"] in ("completed", "failed", "cancelled")
            return {"format": "centurion.run.v1", "run_id": args["run_id"], "status": run["status"], "ended": ended,
                    "last_event_sequence": len(run["events"]), "step": run["step"], "turns": [], "result": run["result"],
                    "error": run["error"], "gates": run["gates"]}
        if op == "centurion.gate.answer":
            key = args["request_key"]
            said = {k: v for k, v in args.items() if k != "request_key"}
            if key in self.answers:
                if self.answers[key] != said:
                    raise Refusal("conflict", "record_conflict")
                return {"outcome": "replayed"}
            for ident, run in self.runs.items():
                for gate in run["gates"]:
                    if gate["interaction_id"] == args["target"]:
                        assert (gate["kind"] == "question") == ("answer" in args), args
                        self.answers[key] = said
                        run["gates"] = [g for g in run["gates"] if g is not gate]
                        run["status"] = "running"
                        self.event(ident, "interaction.answered")
                        return {"outcome": "answered"}
            raise Refusal("conflict", "already_answered")
        raise AssertionError("the daemon was asked for " + op)

    def earlier(self, name, folder, ident):
        """A run that waits, of a bundle of this name that was installed for one folder."""
        with self.lock:
            definition = ident + "-bundle"
            self.installed.append((name, definition, folder))
            self.runs[ident] = {"bundle": name, "definition": definition, "input": {}, "status": "waiting_user",
                                "gates": [], "events": [], "result": None, "error": None, "step": None}

    def row(self, ident):
        return {"id": ident, "definition_id": self.runs[ident].get("definition", self.runs[ident]["bundle"] + "-definition"), "status": self.runs[ident]["status"],
                "input": self.runs[ident]["input"], "created_at": "2026-01-01T00:00:00.000Z"}

    def event(self, ident, kind):
        events = self.runs[ident]["events"]
        events.append({"sequence": len(events) + 1, "type": kind})
        self.lock.notify_all()

    def ask(self, ident, gate, prompt, kind="approval", choices=None):
        with self.lock:
            run = self.runs[ident]
            run["gates"].append({"interaction_id": gate, "run_id": ident, "kind": kind, "prompt": prompt,
                                 "choices": choices or ([] if kind == "question" else ["approve", "reject"]), "may_answer": True})
            run["status"] = "waiting_user"
            self.event(ident, "interaction.requested")

    def settle(self, ident):
        """Somebody else answers what waits."""
        with self.lock:
            self.runs[ident]["gates"] = []
            self.runs[ident]["status"] = "running"
            self.event(ident, "interaction.answered")

    def end(self, ident, status, result=None, error=None):
        with self.lock:
            run = self.runs[ident]
            run.update(status=status, result=result, error=error, gates=[])
            self.event(ident, "workflow." + status)

    def asked(self, op):
        with self.lock:
            return [args for name, args in self.requests if name == op]


class Refusal(Exception):
    pass
