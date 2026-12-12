package laravext

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Conventions are the files that make up a nexus page, as paths relative to
// the nexus directory, such as "(guest)/login/page.tsx".
type Conventions struct {
	Page       string
	Layout     string
	Middleware string
	Error      string
	// ServerSkeleton is the content of the loading.html file, shown inside
	// the nexus section until the page's JavaScript renders.
	ServerSkeleton string
}

// Page is a route the nexus directory defines: a directory with a page file.
type Page struct {
	// URI is the route's path pattern, such as "/reset-password/{token}".
	URI string
	// Name is the route's name, such as "reset-password.token", or "" for the
	// root page.
	Name        string
	Conventions Conventions
}

var (
	groupDirectory   = regexp.MustCompile(`\([\w-]+\)$`)
	segmentDirectory = regexp.MustCompile(`\(\([\w-]+\)\)$`)
)

type parser struct {
	fsys          fs.FS
	extensions    []string
	caseSensitive bool
	pages         []Page
}

// parse walks the nexus directory and returns its pages, sorted by URI.
func parse(fsys fs.FS, extensions []string, caseSensitive bool) ([]Page, error) {
	p := &parser{fsys: fsys, extensions: extensions, caseSensitive: caseSensitive}
	if err := p.directory(".", Conventions{}); err != nil {
		return nil, err
	}

	slices.SortFunc(p.pages, func(a, b Page) int { return strings.Compare(a.URI, b.URI) })
	for i := 1; i < len(p.pages); i++ {
		if p.pages[i].URI == p.pages[i-1].URI {
			return nil, fmt.Errorf("laravext: %s and %s both define the route %s", p.pages[i-1].Conventions.Page, p.pages[i].Conventions.Page, p.pages[i].URI)
		}
	}

	return p.pages, nil
}

func (p *parser) directory(dir string, inherited Conventions) error {
	entries, err := fs.ReadDir(p.fsys, dir)
	if err != nil {
		return fmt.Errorf("laravext: reading the nexus directory: %w", err)
	}

	own, err := p.conventions(dir, entries)
	if err != nil {
		return err
	}
	conventions := merge(inherited, own)
	if conventions.Page != "" {
		p.pages = append(p.pages, p.page(dir, conventions))
	}

	// Only a group passes its own conventions on, and never its page.
	cascaded := inherited
	if dir != "." && groupDirectory.MatchString(path.Base(dir)) {
		cascaded = conventions
		cascaded.Page = ""
	}

	for _, entry := range entries {
		if entry.IsDir() {
			if err := p.directory(path.Join(dir, entry.Name()), cascaded); err != nil {
				return err
			}
		}
	}

	return nil
}

func (p *parser) conventions(dir string, entries []fs.DirEntry) (Conventions, error) {
	var c Conventions
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := entry.Name()
		if name == "loading.html" {
			skeleton, err := fs.ReadFile(p.fsys, path.Join(dir, name))
			if err != nil {
				return c, fmt.Errorf("laravext: reading %s: %w", path.Join(dir, name), err)
			}
			c.ServerSkeleton = string(skeleton)
			continue
		}

		base, extension, ok := strings.Cut(name, ".")
		if !ok || !slices.Contains(p.extensions, extension) {
			continue
		}
		file := path.Join(dir, name)
		switch base {
		case "page":
			c.Page = file
		case "layout":
			c.Layout = file
		case "middleware":
			c.Middleware = file
		case "error":
			c.Error = file
		}
	}

	return c, nil
}

func (p *parser) page(dir string, conventions Conventions) Page {
	var segments []string
	if dir != "." {
		for segment := range strings.SplitSeq(dir, "/") {
			if !p.caseSensitive {
				segment = strings.ToLower(segment)
			}
			switch {
			case segmentDirectory.MatchString(segment):
				segments = append(segments, strings.TrimSuffix(strings.TrimPrefix(segment, "(("), "))"))
			case !groupDirectory.MatchString(segment):
				segments = append(segments, segment)
			}
		}
	}

	names := make([]string, len(segments))
	for i, segment := range segments {
		names[i] = strings.NewReplacer("{", "", "}", "", "?", "", "...", "").Replace(segment)
	}

	return Page{
		URI:         "/" + strings.Join(segments, "/"),
		Name:        strings.Join(names, "."),
		Conventions: conventions,
	}
}

func merge(base, over Conventions) Conventions {
	if over.Page != "" {
		base.Page = over.Page
	}
	if over.Layout != "" {
		base.Layout = over.Layout
	}
	if over.Middleware != "" {
		base.Middleware = over.Middleware
	}
	if over.Error != "" {
		base.Error = over.Error
	}
	if over.ServerSkeleton != "" {
		base.ServerSkeleton = over.ServerSkeleton
	}

	return base
}
