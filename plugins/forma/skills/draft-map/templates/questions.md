# Questions to draft the map of <system>

Ask each area in order. Offer a likely answer; write the map's part for an
area before moving on.

## 1. Purpose and actors

- What is the system for, in one sentence, with no platform in it?
- Who or what uses it: people, timers, other systems? Where does each come in?

## 2. Terms

- What are the things the system talks about? For each: what does it mean,
  in one sentence everyone would agree with?

## 3. Domains and levels

- Which parts own separate decisions or state? Name each and what it owns.
- Which parts are lower (others build on them) and which higher? A lower
  part never uses a higher one.
- Which part may use which?

## 4. Operations

- What does each domain let others ask of it? For each operation: what it
  takes and what it gives, in terms from area 2.

## 5. Features

- What must the system do? For each: which one domain owns it, what it needs
  done first, which operations it calls and which operations of its own
  domain it implements.
- How would you know it works? One plain sentence per rule, including what
  is rejected and why.

## 6. Rules across domains

- What holds for a domain's state at all times (invariants)?
- What holds for several domains or all of them (policies)?
- What has a measurable limit (quality: a measure and a limit)?

## 7. Not now

- What is wanted later but not built now? Each becomes a parked feature.
