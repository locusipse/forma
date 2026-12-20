"""Generate an isolated Lending Desk diagram example in a new directory."""
import json
from pathlib import Path
from shutil import copytree
import sys

source = Path(__file__).resolve().parents[1] / "graph" / "lending-desk"
target = Path(sys.argv[1])
copytree(source / "graph", target / "graph")
feature = "FEAT-01a27f54-f150-72c8-a144-90fa4b9d1a14"
loans = "SVC-01a27f54-f150-72c7-b4e4-686007be85e8"
search = "LIB-01a27f54-e1bd-7800-a951-b0111119df74"


def update(node, **fields):
    path = target / "graph" / node / "node.json"
    data = json.loads(path.read_text())
    data.update(fields)
    path.write_text(json.dumps(data, indent=2) + "\n")


def scenario(key, title, result, outcome):
    return dict(id=key, title=title, messages=[
        {"id": "borrow", "kind": "call", "from": feature, "to": loans, "operation": "lend"},
        {"id": "lookup", "kind": "call", "from": loans, "to": search, "operation": "find-book"},
        {"id": "books", "kind": "reply", "from": search, "to": loans, "replyTo": "lookup", "label": result},
        {"id": "outcome", "kind": "reply", "from": loans, "to": feature, "replyTo": "borrow", "label": outcome},
    ])


update(feature, sequences=[
    scenario("success", "Borrow an available book", "Matching books", "Loan and due date"),
    scenario("unavailable", "Book unavailable", "No matches", "Show availability notice"),
], activity=dict(initial="lookup", steps=[
    dict(id="lookup", kind="decision", title="Look up title", next=[
        dict(to="lend", event="Search complete", guard="Copy available"),
        dict(to="notify", event="Search complete", guard="No copy available")]),
    dict(id="lend", kind="action", title="Issue loan", next=[dict(to="done", event="Issued")]),
    dict(id="notify", kind="action", title="Notify member", next=[dict(to="done", event="Notified")]),
    dict(id="done", kind="final", title="Finished"),
]))
update(loans, stateMachine=dict(initial="available", steps=[
    dict(id="available", kind="state", title="Available", next=[dict(to="lent", event="lend")]),
    dict(id="lent", kind="state", title="On loan", next=[dict(to="available", event="return-copy")]),
]), deployments=[dict(environment="demo", host="library.local", artifact="loans-service")])
