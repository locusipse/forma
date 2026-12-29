package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/project"
)

// placedIn reports what the places of a graph's placement name: in a project
// folder the project and the names of its repositories, and for a graph beside
// its code nothing.
func placedIn(g *arch.Graph) (project.Project, *arch.Repositories, error) {
	dir, err := filepath.Abs(g.Dir)
	if err != nil {
		return project.Project{}, nil, err
	}
	if filepath.Base(dir) != project.GraphDir {
		return project.Project{}, nil, nil
	}
	p, ok, err := project.FolderAt(filepath.Dir(dir))
	if err != nil || !ok {
		return p, nil, err
	}
	repos := &arch.Repositories{}
	for _, r := range p.Repositories {
		repos.Names = append(repos.Names, r.Name)
	}
	return p, repos, nil
}

// A checkedRepository says whether the places of one repository were checked.
type checkedRepository struct {
	Name    string `json:"name"`
	Checked bool   `json:"checked"`
	Places  int    `json:"places"`
	Files   int    `json:"files"`
	Reason  string `json:"reason,omitempty"` // why it was not checked
}

// checkRepositories is the structure check of a project folder: each
// repository that has places is checked by itself, so an import from one
// repository into another is not resolved. One that is not on this machine is
// reported, and the check does not pass.
func checkRepositories(g *arch.Graph, pl *arch.Placement, p project.Project, asJSON bool, out, errw io.Writer) int {
	findings := []structureItem{}
	var checked []checkedRepository
	var missing []string
	files := 0
	for _, r := range p.Repositories {
		in := pl.In(r.Name)
		if len(in.Places) == 0 {
			continue
		}
		c := checkedRepository{Name: r.Name, Places: len(in.Places)}
		if r.Path == "" {
			c.Reason = fmt.Sprintf("the repository is not on this machine: forma project add --as %s %s <dir>", project.ShellWord(r.Name), project.ShellWord(p.Name))
			checked, missing = append(checked, c), append(missing, r.Name)
			if !asJSON {
				fmt.Fprintf(out, "%s: not checked: %s\n", r.Name, c.Reason)
			}
			continue
		}
		tree, err := code.ScanWithin(r.Path, r.Path, in.Langs()...)
		if err != nil {
			return fail(errw, err)
		}
		for _, l := range in.Langs() {
			if l == code.Go && tree.Module() == "" {
				fmt.Fprintf(errw, "forma: warning: %s: no go.mod at the root of %s, so no Go import is resolved\n", r.Name, r.Path)
				break
			}
		}
		held := false
		for _, f := range tree.Files {
			held = held || in.Owner(f) != nil
		}
		if len(tree.Files) > 0 && !held {
			fmt.Fprintf(errw, "forma: warning: %s: no file of %s belongs to a node of %s; are its paths right?\n", r.Name, r.Path, arch.PlacementFile)
		}
		found := arch.CheckStructure(g, in, tree, "")
		for i := range found {
			rel, err := filepath.Rel(r.Path, filepath.FromSlash(found[i].Loc.File))
			if err != nil {
				return fail(errw, err)
			}
			found[i].Loc.File = filepath.ToSlash(rel)
			if !asJSON {
				fmt.Fprintf(out, "%s: %s\n", r.Name, found[i])
			}
		}
		findings = append(findings, findingItems(r.Name, found)...)
		c.Checked, c.Files = true, len(tree.Files)
		files += len(tree.Files)
		checked = append(checked, c)
	}
	if asJSON {
		if err := writeStructureJSON(out, nil, findings, checked); err != nil {
			return fail(errw, err)
		}
	} else {
		summary := fmt.Sprintf("%d %s in %d %s", len(findings), plural(len(findings), "finding", "findings"), files, plural(files, "file", "files"))
		if len(missing) > 0 {
			summary += "; not checked: " + strings.Join(missing, ", ")
		}
		fmt.Fprintln(out, summary)
	}
	if len(findings) > 0 || len(missing) > 0 {
		return ExitProblems
	}
	return ExitOK
}

// isProjectFolder is project.IsFolder where a variable hides the package.
func isProjectFolder(dir string) bool { return project.IsFolder(dir) }
