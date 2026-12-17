"""Evals of the forma plugin's skills.

Python standard library only. The graders never call a model. The graders of
the six graph skills (author, gap-check, steer, architect, capture and
shape-check) run the `forma` program on the
folders a trial left and read the skill's report. The graders of the six
shapes (baseline, checks-first, interview, lightweight, regenerative and
spec-kit) run no program: they read the documents a trial wrote against the
shape's templates. See README.md.
"""
