Choice: component storage is archetype based. The entities that have
the same set of components keep them in one contiguous block, and an
entity changes archetype when it gains or loses a component.

Reason: the hot path of a step is a pass over one kind of component
for every entity that has it. A contiguous block turns that pass into
a sequential read with the fewest cache misses; a table for each
component kind, or a box for each component, chases a pointer for
every entity.

Budget: it is meant to meet the edge budget of the ECS, iterating
10,000 transforms in 1ms, and its own, 0.5ms for the same pass on
read-component. The accept line of the storage node checks the 0.5ms.
