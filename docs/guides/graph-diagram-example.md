# A diagram of the lending system

This file is a rendered example of `forma diagram`, kept so that a person can
open it on GitHub and check that the Mermaid draws. It is the diagram of the
`lending` system of `examples/graph/lending-desk`, written by

```sh
forma diagram examples/graph/lending-desk lending
```

The box is the system and holds its two components. The rounded boxes with a
dashed outline are on the rim: what the system requires, and the component it
reaches in another system. Each arrow carries the names the consumer uses of
what it requires.

```mermaid
flowchart LR
    subgraph n_lending["lending<br/>system"]
        n_lending_loans["loans<br/>service"]
        n_lending_desk["desk<br/>command-line"]
    end
    n_catalog(["catalog<br/>system"])
    n_mailer(["mailer<br/>outside"])
    n_catalog_search(["catalog.search<br/>library"])
    n_lending -->|"find-book"| n_catalog
    n_lending -->|"send-mail"| n_mailer
    n_lending_loans -->|"find-book"| n_catalog_search
    n_lending_desk -->|"lend, return-copy"| n_lending_loans
    classDef stub stroke-dasharray: 4 3
    class n_catalog,n_mailer,n_catalog_search stub
```

A test compares the block with what `forma diagram` writes, so a change to the
drawing that is not copied here fails `make test`.
