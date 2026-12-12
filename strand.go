package laravext

import (
	"crypto/rand"
	"fmt"
	"html/template"
)

// viewFuncs are the functions every view may call to render strands: React
// or Vue components mounted outside the nexus, from the client's strands
// resolver. Their data is the component's props, given as one value or as
// names and values in pairs:
//
//	{{strand "PrivacyToggle" "initialState" .User.Private}}
//
//	{{startStrand "NavBar" .NavBar}}
//		<nav>Loading...</nav>
//	{{endStrand}}
var viewFuncs = template.FuncMap{
	"strand": func(component string, data ...any) (template.HTML, error) {
		open, err := strandStart(component, data)

		return open + "</section>", err
	},
	"startStrand": func(component string, data ...any) (template.HTML, error) {
		return strandStart(component, data)
	},
	"endStrand": func() template.HTML {
		return "</section>"
	},
}

func strandStart(component string, data []any) (template.HTML, error) {
	props, err := strandProps(data)
	if err != nil {
		return "", fmt.Errorf("laravext: the data of the strand %s: %w", component, err)
	}

	encoded, err := encode(props)
	if err != nil {
		return "", fmt.Errorf("laravext: encoding the data of the strand %s: %w", component, err)
	}

	return template.HTML(`<section id="` + rand.Text() + `" section-type="laravext-strand-section" strand-component="` +
		template.HTMLEscapeString(component) + `" strand-data="` + template.HTMLEscapeString(string(encoded)) + `">`), nil
}

func strandProps(data []any) (any, error) {
	switch {
	case len(data) == 0:
		return map[string]any{}, nil
	case len(data) == 1:
		if data[0] == nil {
			return map[string]any{}, nil
		}
		return data[0], nil
	case len(data)%2 != 0:
		return nil, fmt.Errorf("give one value, or names and values in pairs, not %d arguments", len(data))
	}

	props := make(map[string]any, len(data)/2)
	for i := 0; i < len(data); i += 2 {
		name, ok := data[i].(string)
		if !ok {
			return nil, fmt.Errorf("the name of a prop must be a string, not %T", data[i])
		}
		props[name] = data[i+1]
	}

	return props, nil
}
