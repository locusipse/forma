#!/usr/bin/env python3
"""A stand-in for `claude`, which answers the turns of the repair, catch-up and onboarding workflows.

The answers are made by rule from the task. They show that the workflows work,
and say nothing about what a model would propose.
"""
import json
import sys

SESSION = "00000000-0000-4000-8000-000000000001"


def task_of(prompt):
    """The last JSON object of the prompt that names one of these tasks."""
    decoder, found = json.JSONDecoder(), None
    at = prompt.find('{"')
    while at >= 0:
        try:
            value, end = decoder.raw_decode(prompt, at)
        except ValueError:
            end = at + 1
        else:
            if isinstance(value, dict) and value.get("task") in ("onboard", "repair", "catch-up"):
                found = value
        at = prompt.find('{"', end)
    return found


def answer(task):
    if task["task"] == "onboard":
        repositories = [r["repository"] for r in task["facts"]["repositories"]]
        # A project there is takes them.
        there = [p["project"] for p in task["facts"]["existing_projects"] or []]
        name, existing = (there[0], True) if there else ("stock", False)
        repositories = [r for r in repositories if not any(r in p.get("repositories", []) for p in
                                                           task["facts"]["existing_projects"] or [])]
        return {"projects": [{"name": name, "existing": existing, "repositories": repositories, "why": "One thing."}],
                "requires": []}
    if task["task"] == "repair":
        if "gone" in task["old"]["names"]:
            return {"items": [], "why": "Nothing replaces it."}
        return {"items": [task["exposed"][0]["name"]], "why": "It was renamed."}
    return {"edits": [{"node": task["nodes"][0]["id"], "manifest": "{}", "text": "Uses what is promised now.\n"}],
            "why": "The promise changed."}


def main():
    if sys.argv[1:] == ["--version"]:
        print("2.1.339 (Claude Code)")
        return 0
    task = task_of(sys.stdin.read())
    if task is None:
        sys.stderr.write("the stand-in does not know this turn\n")
        return 1
    print(json.dumps({"type": "system", "subtype": "init", "session_id": SESSION, "tools": [], "model": "stand-in"}))
    print(json.dumps({
        "type": "result", "subtype": "success", "is_error": False, "stop_reason": "end_turn", "session_id": SESSION,
        "num_turns": 1, "duration_ms": 1, "total_cost_usd": 0.001,
        "usage": {"input_tokens": 1, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0, "output_tokens": 1},
        "modelUsage": {"stand-in": {"inputTokens": 1}}, "permission_denials": [], "result": "",
        "structured_output": {"answer": answer(task), "tool_calls": None}}, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
