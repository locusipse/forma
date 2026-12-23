"""python3 -m evals <command>

    cases [--skill S]      list the cases
    grade <trial>...       grade trial folders, print the checks; exit 1 if any fails
    queue <result.json>... grade results of the queue loop against the key of a
                           case (--case, default backlog)
    intake <reply.json>... grade replies of the intake loop's model turn against
                           a case (--case NAME; --answered when the author has
                           answered its question)
    live ...               run trials on a host (see evals/live.py; needs --live)
"""
import argparse
import sys

from . import backlog, cases, grade, intake, live


def report(graded):
    """Print each (name, checks, notes); 1 when a check of any failed."""
    failed = 0
    for name, checks, notes in graded:
        print(name)
        for c in checks:
            print("  %-4s %s%s" % ("PASS" if c["ok"] else "FAIL", c["name"], ("  " + c["detail"]) if c["detail"] else ""))
        for note in notes:
            print("  INFO " + note)
        failed += not grade.passed(checks)
    return 1 if failed else 0


def main(argv=None):
    parser = argparse.ArgumentParser(prog="python3 -m evals", description=__doc__,
                                     formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    p = sub.add_parser("cases")
    p.add_argument("--skill", choices=cases.SKILLS + cases.LOOP_SKILLS)
    p = sub.add_parser("grade")
    p.add_argument("trial", nargs="+")
    p = sub.add_parser("queue")
    p.add_argument("result", nargs="+")
    p.add_argument("--case", default="backlog")
    p = sub.add_parser("intake")
    p.add_argument("reply", nargs="+")
    p.add_argument("--case", required=True)
    p.add_argument("--answered", action="store_true")
    live.add_arguments(sub.add_parser("live"))
    args = parser.parse_args(argv)
    if args.command == "cases":
        skills = [args.skill] if args.skill else cases.SKILLS + cases.LOOP_SKILLS
        for c in (c for s in skills for c in cases.all_cases(s)):
            print("%-12s %s" % (c.skill, c.name))
        return 0
    if args.command == "grade":
        return report((trial, grade.grade(trial), ()) for trial in args.trial)
    if args.command == "queue":
        case = cases.load("queue", args.case)
        return report((path, *backlog.grade_file(path, case)) for path in args.result)
    if args.command == "intake":
        case = cases.load("intake", args.case)
        return report((path, *intake.grade_file(path, case, args.answered)) for path in args.reply)
    return live.main(args)


if __name__ == "__main__":
    sys.exit(main())
