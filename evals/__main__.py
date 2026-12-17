"""python3 -m evals <command>

    cases [--skill S]      list the cases
    grade <trial>...       grade trial folders, print the checks; exit 1 if any fails
    live ...               run trials on a host (see evals/live.py; needs --live)
"""
import argparse
import sys

from . import cases, grade, live


def main(argv=None):
    parser = argparse.ArgumentParser(prog="python3 -m evals", description=__doc__,
                                     formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = parser.add_subparsers(dest="command", required=True)
    p = sub.add_parser("cases")
    p.add_argument("--skill", choices=cases.SKILLS)
    p = sub.add_parser("grade")
    p.add_argument("trial", nargs="+")
    live.add_arguments(sub.add_parser("live"))
    args = parser.parse_args(argv)
    if args.command == "cases":
        for c in cases.all_cases(args.skill):
            print("%-12s %s" % (c.skill, c.name))
        return 0
    if args.command == "grade":
        failed = 0
        for trial in args.trial:
            checks = grade.grade(trial)
            print(trial)
            for c in checks:
                print("  %-4s %s%s" % ("PASS" if c["ok"] else "FAIL", c["name"], ("  " + c["detail"]) if c["detail"] else ""))
            failed += not grade.passed(checks)
        return 1 if failed else 0
    return live.main(args)


if __name__ == "__main__":
    sys.exit(main())
