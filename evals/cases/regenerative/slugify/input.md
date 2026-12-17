Source specification of `slugify(title)`, the function that makes page
addresses in a static site generator.

1. The result contains only lowercase ASCII letters, digits and hyphens.
2. An accented Latin letter is replaced by its unaccented ASCII letter: e with
   an acute accent becomes e.
3. Any run of other characters becomes one hyphen.
4. The result never starts or ends with a hyphen.
5. A title that leaves nothing gives `untitled`.
6. The result has at most 60 characters and is cut without leaving a trailing
   hyphen.
7. The function is pure: it reads and changes no state.
8. Page addresses depend on it, so its result for a title must never change.
