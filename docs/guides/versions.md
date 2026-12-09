# Reviewing a changed specification

Name the source version and say whether the behavior, the shape, or both
should change. An amendment should identify exactly which requirements
and checks change. When only the shape changes, trace each source
requirement and its negative cases into the destination. Follow any design
or task IDs that appear only in the source back to the original files.

The [shopping-list example](../../examples/shopping-list/README.md) shows a
test fixture changing while its requirement retains its meaning and ID.

For an acceptance-check amendment, compare the same plausible faults against
both versions and rerun the intended behavior as a control. The
[shopping-list replay](../../examples/shopping-list/README.md#which-wrong-outputs-do-the-checks-catch)
shows exactly which check starts rejecting a sorted export after the input
changes.
